package postgres

import (
	"context"
	"encoding/json"

	"github.com/jackc/pgx/v5"
	"grid.local/grid/internal/review"
	"grid.local/grid/internal/runtimeprofile"
	"grid.local/grid/internal/transport"
)

// An owner view is bound to both the enrolled name and certificate, even
// between participation sessions. Keep inactive history free of program data.
func (s Store) Reviews(ctx context.Context, history bool) (out []review.Record, err error) {
	out = []review.Record{}
	err = s.workerTx(ctx, false, func(tx pgx.Tx) error {
		who, owner := transport.Worker(ctx)
		rows, e := tx.Query(ctx, `SELECT id::text,category,worker_id,digest,status,requested,decided,revoked,
  CASE WHEN status IN ('approved','pending') THEN payload END
  FROM workload_reviews WHERE (NOT $1 OR (worker_id=$2 AND fingerprint=$3))
  AND (status='approved' OR $4)
  ORDER BY (status IN ('approved','pending')) DESC,requested DESC LIMIT 56`, owner, who.ID, who.Fingerprint[:], history)
		if e != nil {
			return e
		}
		defer rows.Close()
		for rows.Next() {
			var r review.Record
			var data []byte
			if e = rows.Scan(&r.ID, &r.Category, &r.Worker, &r.Digest, &r.Status, &r.Requested, &r.Decided, &r.Revoked, &data); e != nil {
				return e
			}
			if data != nil {
				var p review.Record
				if json.Unmarshal(data, &p) != nil {
					return review.Invalid
				}
				r.Config, r.Manifest, r.Size = p.Config, p.Manifest, p.Size
			}
			out = append(out, r)
		}
		return rows.Err()
	})
	return
}

func (s Store) ChangeReview(ctx context.Context, r review.Record, action string) error {
	return s.workerTx(ctx, false, func(tx pgx.Tx) error {
		who, owner := transport.Worker(ctx)
		switch action {
		case "request":
			if owner {
				return review.Invalid
			}
			data, e := json.Marshal(r)
			if e != nil {
				return e
			}
			tag, e := tx.Exec(ctx, `INSERT INTO workload_reviews(id,category,worker_id,fingerprint,digest,status,payload)
    SELECT $1,$2,worker_id,fingerprint,$4,'pending',$5 FROM worker_credentials
    WHERE worker_id=$3 AND enrolled_at IS NOT NULL AND revoked_at IS NULL FOR SHARE`, r.ID, r.Category, r.Worker, r.Digest, data)
			if e != nil || tag.RowsAffected() != 1 {
				return review.Invalid
			}
		case "retire":
			if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(40721322)"); err != nil {
				return err
			}
			if owner {
				return review.Invalid
			}
			_, e := tx.Exec(ctx, `INSERT INTO workload_reviews(id,category,worker_id,fingerprint,digest,status,revoked)
    VALUES ($1,$2,$3,''::bytea,$4,'retired',clock_timestamp())`, r.ID, r.Category, r.Worker, r.Digest)
			return e
		case "approved", "rejected", "revoked":
			if !owner && action != "revoked" {
				return review.Invalid
			}
			tag, e := tx.Exec(ctx, `UPDATE workload_reviews SET status=$3,
    decided=CASE WHEN $3='revoked' THEN decided ELSE clock_timestamp() END,
    revoked=CASE WHEN $3='revoked' THEN clock_timestamp() END,
    payload=CASE WHEN $3='approved' THEN payload END
    WHERE id=$1 AND digest=$2 AND (NOT $4 OR (worker_id=$5 AND fingerprint=$6))
    AND (status='pending' OR (status='approved' AND $3='revoked'))`, r.ID, r.Digest, action, owner, who.ID, who.Fingerprint[:])
			if e != nil || tag.RowsAffected() != 1 {
				return review.Invalid
			}
		default:
			return review.Invalid
		}
		return nil
	})
}
func (s Store) Retired(ctx context.Context, ids []string) ([]string, error) {
	rows, e := s.Pool.Query(ctx, "SELECT digest FROM workload_reviews WHERE status='retired' AND digest=ANY($1)", ids)
	if e != nil {
		return nil, e
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

func (s Store) AddProfile(ctx context.Context, p runtimeprofile.Profile) error {
	if _, owner := transport.Worker(ctx); owner || !p.Kind.Valid() || !runtimeprofile.ValidImageID(p.ImageID) {
		return review.Invalid
	}
	_, e := s.Pool.Exec(ctx, "INSERT INTO reviewed_runtime_profiles(kind,image_id) VALUES($1,$2)", p.Kind, p.ImageID)
	return e
}

func (s Store) Profiles(ctx context.Context) ([]runtimeprofile.Profile, error) {
	rows, e := s.Pool.Query(ctx, "SELECT kind,image_id FROM reviewed_runtime_profiles ORDER BY kind")
	if e != nil {
		return nil, e
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[runtimeprofile.Profile])
}

// Check only the specific approval before each bounded download chunk.
func (s Store) CanDownload(ctx context.Context, id, digest string) error {
	who, ok := transport.Worker(ctx)
	if !ok {
		return review.Invalid
	}
	return s.workerTx(ctx, false, func(tx pgx.Tx) error {
		var allowed bool
		return tx.QueryRow(ctx, "SELECT true FROM workload_reviews WHERE id=$1 AND digest=$2 AND worker_id=$3 AND fingerprint=$4 AND status='approved'", id, digest, who.ID, who.Fingerprint[:]).Scan(&allowed)
	})
}
