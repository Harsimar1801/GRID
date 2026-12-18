package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"
	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/scheduler"
)

func (s Store) Cluster(ctx context.Context) (execution.Cluster, error) {
	var c execution.Cluster
	err := s.Pool.QueryRow(ctx, "SELECT id,created_at FROM cluster WHERE singleton").Scan(&c.ID, &c.CreatedAt)
	return c, err
}

// Each explicit registration replaces the previous session in a single write.
// Old attempts lose write access but keep their slot until recovery.
func (s Store) Register(ctx context.Context, o scheduler.Offer) (string, string, error) {
	var session, cluster string
	err := s.workerTx(ctx, true, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `INSERT INTO workers(id,cluster_id,cpu_slots,memory_mib,dataset_execution)
 SELECT $1,id,$2,$3,coalesce($4,true) FROM cluster WHERE singleton
 ON CONFLICT(id) DO UPDATE SET session_id=gen_random_uuid(),
 cpu_slots=excluded.cpu_slots,memory_mib=excluded.memory_mib,
 registered_at=clock_timestamp(),last_seen=clock_timestamp(),unregistered_at=NULL,heartbeat_at=NULL,rpc_rtt_seconds=NULL,
 runtime_capabilities=NULL,runtime_observed_at=NULL,
 project_sha256='',last_poll_at=NULL,waiting_since=NULL,hardware_profile=NULL,telemetry_received_at=NULL,dataset_execution=excluded.dataset_execution
 RETURNING session_id,cluster_id`, o.WorkerID, o.CPU, o.MemoryMiB, o.DatasetExecution).Scan(&session, &cluster)
	})
	return session, cluster, err
}

func (s Store) Unregister(ctx context.Context, id, session string) error {
	return s.updateSession(ctx, `UPDATE workers SET unregistered_at=coalesce(unregistered_at,clock_timestamp())
 WHERE id=$1 AND session_id=$2`, id, session)
}

func (s Store) Workers(ctx context.Context) ([]execution.Worker, error) {
	rows, err := s.Pool.Query(ctx, `SELECT w.id,cpu_slots,memory_mib,registered_at,last_seen,unregistered_at,
 CASE WHEN NOT h.expired THEN hardware_profile END,telemetry_received_at,heartbeat_at,
 h.health,h.reason,h.missed,h.expired,w.draining,p.overloaded FROM workers w JOIN worker_health h ON w.id=h.id JOIN worker_pressure p ON p.id=w.id ORDER BY w.id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[execution.Worker])
}

func (s Store) SaveTelemetry(ctx context.Context, id, session string, profile []byte) error {
	return s.updateSession(ctx, `UPDATE workers SET hardware_profile=$3,telemetry_received_at=clock_timestamp()
  WHERE id=$1 AND session_id=$2 AND unregistered_at IS NULL`, id, session, profile)
}

func (s Store) Heartbeat(ctx context.Context, id, session string) error {
	return s.HeartbeatSample(ctx, id, session, 0)
}

// HeartbeatSample updates one authenticated session. Unmeasured heartbeats
// retain the last observation. Old clients never supply a sample.
func (s Store) HeartbeatSample(ctx context.Context, id, session string, micros uint32) error {
	return s.updateSession(ctx, `UPDATE workers SET heartbeat_at=clock_timestamp(),last_seen=clock_timestamp(),
 rpc_rtt_seconds=CASE WHEN $3::float8 BETWEEN 1 AND 5000000 THEN
 coalesce(0.75*rpc_rtt_seconds+0.25*$3/1e6,$3/1e6) ELSE rpc_rtt_seconds END
 WHERE id=$1 AND session_id=$2 AND unregistered_at IS NULL`, id, session, float64(micros))
}

func (s Store) updateSession(ctx context.Context, query string, args ...any) error {
	return s.workerTx(ctx, false, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, query, args...)
		if err == nil && tag.RowsAffected() == 0 {
			return execution.ErrSession
		}
		return err
	})
}
