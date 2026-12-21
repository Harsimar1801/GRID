package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/partition"
	"grid.local/grid/internal/transport"
)

// ActiveInput derives the key from durable ownership. Never accept a key from
// the worker. Release the credential lock before reading object storage.
func (s Store) ActiveInput(ctx context.Context, task, lease, attempt string, fence uint32) (partition.Input, error) {
	owner, ok := transport.Worker(ctx)
	if !ok {
		return partition.Input{}, execution.ErrCredential
	}
	var input partition.Input
	err := s.workerTx(ctx, false, func(tx pgx.Tx) error {
		// Take the registration lock first. A wait here may outlive a lease
		// or overlap a cancellation. Authorize in a fresh statement snapshot.
		var session string
		err := tx.QueryRow(ctx, `SELECT session_id FROM workers WHERE id=$1 AND unregistered_at IS NULL FOR SHARE`, owner.ID).Scan(&session)
		if errors.Is(err, pgx.ErrNoRows) {
			return execution.ErrStale
		}
		if err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `SELECT j.id,j.application_kind,coalesce(cardinality(t.dag_parents)>0,false),j.adapter,j.project_sha256,CASE WHEN j.application_kind='grid.video-segments.v1' THEN convert_from(j.operation_config,'UTF8')::jsonb->>'input_sha256' ELSE t.input_key END,coalesce(j.dataset_id::text,''),t.input_manifest FROM tasks t JOIN jobs j ON j.id=t.job_id JOIN task_attempts a ON a.id=t.attempt_id AND a.task_id=t.id
 WHERE t.id=$1 AND t.lease_id=$2 AND t.worker_id=$3 AND t.attempt_id=$4 AND t.attempts=$5
 AND t.state='running' AND t.expires_at>clock_timestamp() AND a.ended_at IS NULL AND a.started_at IS NOT NULL
 AND a.ordinal=t.attempts AND a.lease_id=t.lease_id AND a.worker_id=t.worker_id AND a.expires_at=t.expires_at
 AND j.state='running' AND a.owner_session=$6`, task, lease, owner.ID, attempt, fence, session).Scan(&input.Job, &input.Application, &input.Join, &input.Adapter, &input.Approval, &input.Key, &input.DatasetID, &input.Manifest)
		if errors.Is(err, pgx.ErrNoRows) {
			return execution.ErrStale
		}
		return err
	})
	return input, err
}
