package postgres

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5"
	"grid.local/grid/internal/execution"
)

// One statement snapshot. Only explicitly selected metadata leaves PostgreSQL.
const overviewSQL = `WITH recent AS (
 SELECT id FROM jobs ORDER BY created_at DESC,id LIMIT 50
), selected AS (
 SELECT id FROM recent UNION SELECT id FROM jobs WHERE state IN ('queued','running')
 UNION SELECT nullif($1,'')::uuid
), summaries AS (
 SELECT j.id,j.state,j.priority,j.created_at,j.updated_at,j.min_cpu,j.min_ram_mib,j.batch_checkpoints,
 coalesce(convert_from(j.operation_config,'UTF8')::json->>'kind',j.adapter) AS kind,d.name,
 count(*) AS partitions,count(t.result) AS completed,coalesce(sum(t.result),0) AS lines
 FROM selected s JOIN jobs j ON j.id=s.id JOIN tasks t ON t.job_id=j.id LEFT JOIN datasets d ON d.id=j.dataset_id
 GROUP BY j.id,d.name
), fleet AS (
 SELECT w.id,w.cpu_slots,w.memory_mib,w.registered_at,w.heartbeat_at,w.last_seen,w.unregistered_at,
 w.telemetry_received_at,w.draining,h.health,h.reason AS health_reason,h.expired AS telemetry_expired,
 p.overloaded,w.dataset_execution,w.predefined_operations,w.checkpoint_version,
 CASE WHEN NOT h.expired THEN w.hardware_profile END AS hardware_profile,
 t.id AS task_id,t.job_id,t.state AS task_state,t.attempts,
 (SELECT jsonb_agg(e) FROM (SELECT event,observed_at FROM console_events
 WHERE worker_id=w.id AND job_id IS NULL ORDER BY id DESC LIMIT 20) e) AS history
 FROM workers w JOIN worker_health h ON w.id=h.id JOIN worker_pressure p ON p.id=w.id
 LEFT JOIN tasks t ON t.worker_id=w.id AND t.state IN ('leased','running')
)
SELECT jsonb_build_object('id',(SELECT id FROM cluster WHERE singleton),'at',statement_timestamp(),
 'jobs',coalesce((SELECT jsonb_agg(s ORDER BY s.created_at DESC,s.id) FROM summaries s),'[]'),
 'workers',coalesce((SELECT jsonb_agg(f ORDER BY f.id) FROM fleet f),'[]'),
 'throughput',(SELECT count(*) FROM task_attempts WHERE outcome='success' AND ended_at>statement_timestamp()-interval '1 minute'),
 'queue',coalesce((SELECT jsonb_object_agg(state,n) FROM (SELECT state,count(*) n FROM tasks WHERE state IN ('pending','leased','running','retrying','checkpointed') GROUP BY state) q),'{}'),
 'moves',coalesce((SELECT jsonb_agg(m) FROM (
  SELECT r.id,r.job_id,r.task_id,r.worker_id,r.observed_at,prev.worker_id AS source FROM recovery_events r
  JOIN task_attempts prev ON prev.task_id=r.task_id AND prev.ordinal=r.ordinal-1
  WHERE r.event='reassigned' ORDER BY r.id DESC LIMIT 20) m),'[]'))`

const activitySQL = `SELECT jsonb_build_object(
 'attempts',coalesce((SELECT jsonb_agg(x) FROM (SELECT a.task_id,a.worker_id,a.ordinal,a.leased_at,a.started_at,a.ended_at,a.outcome,
 a.failure_class,a.restored_batches FROM tasks t JOIN task_attempts a ON t.id=a.task_id
 WHERE t.job_id=$1 ORDER BY a.leased_at DESC LIMIT 256) x),'[]'),
 'checkpoints',coalesce((SELECT jsonb_agg(c) FROM (SELECT observed_at,worker_id,task_id,ordinal,event,records,batches
 FROM console_events WHERE job_id=$1 ORDER BY id DESC LIMIT 256) c),'[]'),
 'recovery',coalesce((SELECT jsonb_agg(r) FROM (SELECT observed_at,worker_id,task_id,ordinal,event,reason
 FROM recovery_events WHERE job_id=$1 ORDER BY id DESC LIMIT 256) r),'[]'))
 FROM jobs WHERE id=$1`

const decisionsSQL = `SELECT coalesce(jsonb_agg(d),'[]') FROM (
 SELECT t.job_id,a.task_id,a.ordinal,a.leased_at,a.scheduling_decision AS decision
 FROM task_attempts a JOIN tasks t ON t.id=a.task_id
 WHERE a.scheduling_decision IS NOT NULL ORDER BY a.leased_at DESC LIMIT 100
) d`

// Compare only the same managed data, normalized operation and partition plan.
// Execution ETA excludes the on-demand aggregation estimate.
const benchmarksSQL = `WITH runs AS (
 SELECT j.id,j.dataset_id,j.operation_config,j.created_at,j.updated_at,j.priority,j.max_attempts,j.retry_seconds,j.min_cpu,j.min_ram_mib
 FROM jobs j WHERE j.state='succeeded' AND j.operation_config IS NOT NULL
 ORDER BY j.updated_at DESC LIMIT 100
), edges AS (
 -- Half-open execution intervals. A worker can own only one live task.
 SELECT t.job_id,e.at_time,sum(e.delta) AS delta
 FROM runs j JOIN tasks t ON t.job_id=j.id JOIN task_attempts a ON a.id=t.attempt_id
 CROSS JOIN LATERAL (VALUES (a.started_at,1),(a.ended_at,-1)) e(at_time,delta)
 WHERE a.outcome='success' AND a.started_at<a.ended_at GROUP BY t.job_id,e.at_time
), concurrency AS (
 SELECT job_id,sum(delta) OVER(PARTITION BY job_id ORDER BY at_time) AS active FROM edges
) SELECT coalesce(jsonb_agg(x ORDER BY x.updated_at DESC),'[]') FROM (
 SELECT j.id,j.updated_at,d.name,convert_from(j.operation_config,'UTF8')::json->>'kind' AS kind,
 encode(sha256(convert_to(jsonb_build_array(j.dataset_id,encode(j.operation_config,'hex'),j.priority,j.max_attempts,j.retry_seconds,j.min_cpu,j.min_ram_mib,
  jsonb_agg(t.input_manifest ORDER BY t.input_ordinal))::text,'UTF8')),'hex') AS signature,
 (SELECT count(DISTINCT a.worker_id) FROM tasks p JOIN task_attempts a ON p.id=a.task_id
  WHERE p.job_id=j.id AND (a.started_at IS NOT NULL OR a.outcome='success')) AS workers,
 (SELECT max(active) FROM concurrency WHERE job_id=j.id) AS peak_workers,
 sum(t.attempts-1) AS retries,
 count(*) AS partitions,sum(t.input_bytes) AS bytes,
 extract(epoch FROM j.updated_at-j.created_at) AS seconds,
 (SELECT avg(extract(epoch FROM r.observed_at-q.observed_at)) FROM recovery_events r JOIN recovery_events q
 ON q.task_id=r.task_id AND q.ordinal=r.ordinal-1 AND q.event='retry_queued' WHERE r.job_id=j.id AND r.event='reassigned') AS recovery,
 (SELECT avg(abs((sample->>'execution_seconds')::float8-extract(epoch FROM j.updated_at-(sample->>'observed_at')::timestamptz)))
 FROM eta_history WHERE job_id=j.id AND sample->>'state'='running' AND sample->>'execution_seconds' IS NOT NULL) AS eta_error
 FROM runs j JOIN tasks t ON t.job_id=j.id JOIN task_attempts a ON a.id=t.attempt_id AND a.outcome='success'
 LEFT JOIN datasets d ON d.id=j.dataset_id
 GROUP BY j.id,j.updated_at,j.created_at,j.operation_config,j.dataset_id,d.name,j.priority,j.max_attempts,j.retry_seconds,j.min_cpu,j.min_ram_mib
) x`

func (s Store) Console(ctx context.Context, section, id string) (json.RawMessage, error) {
	query := overviewSQL
	args := []any{id}
	switch section {
	case "activity":
		query = activitySQL
	case "decisions":
		query, args = decisionsSQL, nil
	case "benchmarks":
		query, args = benchmarksSQL, nil
	case "overview":
	default:
		return nil, execution.ErrMissing
	}
	var data json.RawMessage
	err := s.Pool.QueryRow(ctx, query, args...).Scan(&data)
	if err == pgx.ErrNoRows {
		return nil, execution.ErrMissing
	}
	return data, err
}

// One dedicated connection per controller. An outage only delays refreshes.
func (s Store) ListenConsole(ctx context.Context, cluster string, wake func()) {
	for ctx.Err() == nil {
		conn, err := pgx.ConnectConfig(ctx, s.Pool.Config().ConnConfig)
		if err == nil {
			_, err = conn.Exec(ctx, "LISTEN grid_console")
			for err == nil {
				n, e := conn.WaitForNotification(ctx)
				if e != nil {
					break
				}
				if n.Payload == cluster {
					wake()
				}
			}
			conn.Close(context.Background())
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(3 * time.Second):
		}
	}
}
