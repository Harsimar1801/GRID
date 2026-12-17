package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/transport"
)

// Approve is an offline administrative operation. Replacing an active
// credential requires explicit revocation first.
func (s Store) Approve(ctx context.Context, id string, fp []byte) error {
	tag, err := s.Pool.Exec(ctx, `INSERT INTO worker_credentials(worker_id,fingerprint,enroll_before)
 VALUES($1,$2,clock_timestamp()+interval '10 minutes')
 ON CONFLICT(worker_id) DO UPDATE SET fingerprint=excluded.fingerprint,
 enroll_before=excluded.enroll_before,enrolled_at=NULL,revoked_at=NULL
 WHERE worker_credentials.revoked_at IS NOT NULL
 AND worker_credentials.fingerprint<>excluded.fingerprint`, id, fp)
	if err == nil && tag.RowsAffected() == 0 {
		return errors.New("credential already issued")
	}
	return err
}

func (s Store) Revoke(ctx context.Context, id string) error {
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE worker_credentials SET revoked_at=coalesce(revoked_at,clock_timestamp()) WHERE worker_id=$1`, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return execution.ErrCredential
		}
		if _, err = tx.Exec(ctx, `UPDATE workload_reviews SET status='revoked',revoked=clock_timestamp(),payload=NULL WHERE worker_id=$1 AND status IN ('approved','pending')`, id); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE workers SET unregistered_at=coalesce(unregistered_at,clock_timestamp()) WHERE id=$1`, id)
		return err
	})
}

// Worker RPCs carry a principal from the TLS interceptor. Internal store
// callers (including migration fixtures) use the trusted database boundary.
// Lock the credential through commit so revocation serializes with every write.
func (s Store) workerTx(ctx context.Context, enroll bool, fn func(pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if principal, ok := transport.Worker(ctx); ok {
			query := `SELECT 1 FROM worker_credentials WHERE worker_id=$1 AND fingerprint=$2
    AND revoked_at IS NULL AND enrolled_at IS NOT NULL AND clock_timestamp()<$3 FOR SHARE`
			if enroll {
				query = `UPDATE worker_credentials SET enrolled_at=coalesce(enrolled_at,clock_timestamp())
     WHERE worker_id=$1 AND fingerprint=$2 AND revoked_at IS NULL AND clock_timestamp()<$3
     AND (enrolled_at IS NOT NULL OR enroll_before>clock_timestamp()) RETURNING 1`
			}
			var allowed int
			err := tx.QueryRow(ctx, query, principal.ID, principal.Fingerprint[:], principal.Expires).Scan(&allowed)
			if errors.Is(err, pgx.ErrNoRows) {
				return execution.ErrCredential
			}
			if err != nil {
				return err
			}
			if err := fn(tx); err != nil {
				return err
			}
			// Certificate validity can change during a lock wait.
			var valid bool
			if err := tx.QueryRow(ctx, "SELECT clock_timestamp()<$1", principal.Expires).Scan(&valid); err != nil {
				return err
			}
			if !valid {
				return execution.ErrCredential
			}
			return nil
		}
		return fn(tx)
	})
}
