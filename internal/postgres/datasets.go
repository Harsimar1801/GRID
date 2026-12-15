package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"grid.local/grid/internal/ingest"
)

func (s Store) Create(ctx context.Context, d *ingest.Dataset) error {
	return s.Pool.QueryRow(ctx, `INSERT INTO datasets(id,name,format,state) VALUES($1,$2,$3,'staging') RETURNING created_at`,
		d.ID, d.Name, d.Format).Scan(&d.CreatedAt)
}

func (s Store) Reserve(ctx context.Context, id string, f ingest.File, quota int64) error {
	return pgx.BeginTxFunc(ctx, s.Pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		// The lock and total are separate statements so the total sees earlier commits.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(40721322)`); err != nil {
			return err
		}
		var active bool
		if err := tx.QueryRow(ctx, "SELECT state='staging' FROM datasets WHERE id=$1 FOR UPDATE", id).Scan(&active); err != nil {
			return err
		}
		if !active {
			return ingest.ErrMissing
		}
		var fits bool
		if err := tx.QueryRow(ctx, `SELECT coalesce(sum(size_bytes),0) <= $1::bigint FROM dataset_files`, quota-f.Size).Scan(&fits); err != nil {
			return err
		}
		if !fits {
			return ingest.ErrQuota
		}
		_, err := tx.Exec(ctx, `INSERT INTO dataset_files(id,dataset_id,name,size_bytes,sha256) VALUES($1,$2,$3,$4,$5)`, f.ID, id, f.Name, f.Size, f.Hash)
		return err
	})
}

func (s Store) Publish(ctx context.Context, id string) error {
	tag, err := s.Pool.Exec(ctx, `UPDATE datasets SET state='ready' WHERE id=$1 AND state='staging'`, id)
	if err == nil && tag.RowsAffected() != 1 {
		return ingest.ErrMissing
	}
	return err
}

func (s Store) List(ctx context.Context, after string, limit int) ([]ingest.Dataset, error) {
	rows, err := s.Pool.Query(ctx, `SELECT d.id,d.name,d.format,d.created_at,
 (SELECT coalesce(sum(size_bytes),0)::bigint FROM dataset_files WHERE dataset_id=d.id)
 FROM datasets d WHERE d.state='ready' AND d.id>$1 ORDER BY d.id LIMIT $2`, after, limit)
	if err != nil {
		return nil, err
	}
	return pgx.AppendRows(make([]ingest.Dataset, 0), rows, func(row pgx.CollectableRow) (d ingest.Dataset, err error) {
		err = row.Scan(&d.ID, &d.Name, &d.Format, &d.CreatedAt, &d.Size)
		return
	})
}

func (s Store) Get(ctx context.Context, id string) (d ingest.Dataset, err error) {
	err = pgx.BeginTxFunc(ctx, s.Pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT id,name,format,created_at FROM datasets WHERE id=$1 AND state='ready'`, id).
			Scan(&d.ID, &d.Name, &d.Format, &d.CreatedAt)
		if errors.Is(err, pgx.ErrNoRows) {
			return ingest.ErrMissing
		}
		if err != nil {
			return err
		}
		d.Files, err = datasetFiles(ctx, tx, id)
		for _, f := range d.Files {
			d.Size += f.Size
		}
		return err
	})
	return
}

func (s Store) File(ctx context.Context, id, file string) (f ingest.File, err error) {
	err = s.Pool.QueryRow(ctx, `SELECT f.id,f.name,f.size_bytes,f.sha256 FROM dataset_files f
 JOIN datasets d ON d.id=f.dataset_id WHERE d.id=$1 AND f.id=$2 AND d.state='ready'`, id, file).
		Scan(&f.ID, &f.Name, &f.Size, &f.Hash)
	if errors.Is(err, pgx.ErrNoRows) {
		err = ingest.ErrMissing
	}
	return
}

func datasetFiles(ctx context.Context, tx pgx.Tx, id string) ([]ingest.File, error) {
	rows, err := tx.Query(ctx, `SELECT id,name,size_bytes,sha256 FROM dataset_files WHERE dataset_id=$1 ORDER BY name`, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[ingest.File])
}

func (s Store) BeginDelete(ctx context.Context, id string, staging bool) (files []ingest.File, err error) {
	from := "ready"
	if staging {
		from = "staging"
	}
	err = pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE datasets SET state='deleting' WHERE id=$1 AND state IN ($2,'deleting')`, id, from)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ingest.ErrMissing
		}
		var inUse bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM jobs WHERE dataset_id=$1 AND state IN ('queued','running'))`, id).Scan(&inUse); err != nil {
			return err
		}
		if inUse {
			return ingest.ErrInUse
		}
		files, err = datasetFiles(ctx, tx, id)
		return err
	})
	return
}

func (s Store) FinishDelete(ctx context.Context, id string) error {
	_, err := s.Pool.Exec(ctx, `DELETE FROM datasets WHERE id=$1 AND state='deleting'`, id)
	return err
}

// Claim abandoned uploads atomically with respect to publication. No
// transaction spans an S3 request. Retry interrupted deletes after backoff.
func (s Store) ClaimCleanup(ctx context.Context) (string, error) {
	var id string
	err := s.Pool.QueryRow(ctx, `WITH candidate AS (
 SELECT id FROM datasets WHERE state IN ('staging','deleting')
 AND created_at < statement_timestamp()-make_interval(secs=>$1)
 AND (reconcile_after IS NULL OR reconcile_after<=statement_timestamp())
 ORDER BY created_at,id LIMIT 1 FOR UPDATE SKIP LOCKED)
 UPDATE datasets d SET state='deleting',reconcile_after=clock_timestamp()+interval '5 minutes'
 FROM candidate c WHERE d.id=c.id RETURNING d.id`, 2*ingest.TransferTimeout.Seconds()).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return id, err
}

func (s Store) ReservedBytes(ctx context.Context) (int64, error) {
	var n int64
	err := s.Pool.QueryRow(ctx, `SELECT coalesce(sum(f.size_bytes),0) FROM dataset_files f JOIN datasets d ON d.id=f.dataset_id WHERE d.state<>'ready'`).Scan(&n)
	return n, err
}
