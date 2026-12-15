package postgres

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"grid.local/grid/internal/execution"
)

// Reserve before inserting any job rows. The deferred foreign key makes the
// reservation and job inseparable. A competing INSERT waits for the winner,
// then READ COMMITTED supplies a new snapshot for the receipt lookup.
func reserveSubmission(ctx context.Context, tx pgx.Tx, policy execution.Policy, request any) (id string, replay bool, err error) {
	id = uuid.NewString()
	if policy.IdempotencyKey == "" {
		return id, false, nil
	}
	key := sha256.Sum256([]byte(policy.IdempotencyKey))
	if policy.MaxAttempts == 0 {
		policy.MaxAttempts = 3
	}
	if policy.RetrySeconds == 0 {
		policy.RetrySeconds = 1
	}
	// Preserve the pre-017 digest for default requirements.
	if policy.MinCPU == 10 {
		policy.MinCPU = 0
	}
	if policy.MinRAM == 64 {
		policy.MinRAM = 0
	}
	body, err := json.Marshal(struct {
		Policy  execution.Policy
		Request any
	}{policy, request})
	if err != nil {
		return "", false, err
	}
	digest := sha256.Sum256(body)
	tag, err := tx.Exec(ctx, `INSERT INTO job_submissions(key_hash,request_digest,job_id)
 VALUES($1,$2,$3) ON CONFLICT(key_hash) DO NOTHING`, key[:], digest[:], id)
	if err != nil {
		return "", false, err
	}
	if tag.RowsAffected() == 1 {
		return id, false, nil
	}
	var previous []byte
	if err = tx.QueryRow(ctx, "SELECT job_id,request_digest FROM job_submissions WHERE key_hash=$1", key[:]).Scan(&id, &previous); err != nil {
		return "", false, err
	}
	if !bytes.Equal(digest[:], previous) {
		return "", false, execution.ErrIdempotency
	}
	return id, true, nil
}
