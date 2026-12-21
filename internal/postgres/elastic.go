package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/scheduler"
)

func (s Store) ConfigureElastic(ctx context.Context, p scheduler.ElasticPolicy) error {
	if !p.Valid() {
		return errors.New("invalid elastic policy")
	}
	if !p.Enabled {
		_, err := s.Pool.Exec(ctx, "UPDATE cluster SET elastic_enabled=false WHERE singleton")
		return err
	}
	_, err := s.Pool.Exec(ctx, `UPDATE cluster SET elastic_enabled=true,pressure_cpu=$1,pressure_hold=make_interval(secs=>$2) WHERE singleton`, p.CPUPercent, p.Cooldown.Seconds())
	return err
}

// Called with the polling worker and parent job locked. Pending route
// writes, cooldowns, the attempt and decision share the claim transaction.
func balancePending(ctx context.Context, tx pgx.Tx, now time.Time, p scheduler.Policy, job, caller string, l *execution.Lease, task scheduler.Task, fleet []scheduler.Worker) ([]byte, error) {
	// Every caller must see the same cooldown for a potential fair handoff.
	fair, err := p.Choose(now, task, fleet)
	if err != nil {
		return nil, err
	}
	candidate := caller
	if fair.Fairness {
		candidate = fair.Worker
	}
	rows, err := tx.Query(ctx, `SELECT t.id,coalesce(r.worker_id,''),coalesce(t.input_bytes,16777216)::float8,
 coalesce(c.changed_at>$3,false) OR (t.id=$5 AND coalesce(fc.changed_at>$3,false))
 FROM tasks t LEFT JOIN pending_routes r ON r.task_id=t.id
 LEFT JOIN balance_cooldowns c ON c.job_id=t.job_id
 AND c.a=least(r.worker_id COLLATE "C",$2::text) AND c.b=greatest(r.worker_id COLLATE "C",$2::text)
 LEFT JOIN balance_cooldowns fc ON fc.job_id=t.job_id
 AND fc.a=least(r.worker_id COLLATE "C",$6::text) AND fc.b=greatest(r.worker_id COLLATE "C",$6::text)
 WHERE t.job_id=$1 AND t.state='pending' AND (t.dag_parents IS NULL OR grid_ready(t.job_id,t.dag_parents)) ORDER BY t.id LIMIT $4`, job, caller, now.Add(-p.Elastic.Cooldown), scheduler.RouteWindow, l.TaskID, candidate)
	if err != nil {
		return nil, err
	}
	pending, err := pgx.CollectRows(rows, pgx.RowToStructByPos[scheduler.Pending])
	if err != nil {
		return nil, err
	}
	plan, err := p.Dispatch(now, caller, task, pending, fleet)
	if err != nil || plan.TaskID == "" {
		return nil, err
	}
	if len(plan.Routes) > 0 {
		ids, workers := make([]string, len(plan.Routes)), make([]string, len(plan.Routes))
		for i, r := range plan.Routes {
			ids[i], workers[i] = r.TaskID, r.Worker
		}
		if _, err = tx.Exec(ctx, `INSERT INTO pending_routes(task_id,worker_id)
  SELECT * FROM unnest($1::uuid[],$2::text[])`, ids, workers); err != nil {
			return nil, err
		}
	}
	action := plan.Decision.Balance
	if action.Action == "stolen" || action.Action == "fair" {
		_, err = tx.Exec(ctx, `INSERT INTO balance_cooldowns(job_id,a,b) VALUES($1,$2,$3)
  ON CONFLICT(job_id,a,b) DO UPDATE SET changed_at=excluded.changed_at`, job, min(caller, action.From), max(caller, action.From))
		if err != nil {
			return nil, err
		}
	}
	l.Redistributed = action.From != ""
	l.TaskID = plan.TaskID
	return json.Marshal(plan.Decision)
}
