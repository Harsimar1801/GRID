package postgres

import (
	"context"
	"math"

	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/workload"
	"grid.local/grid/internal/workload/sciencejob"
	"grid.local/grid/internal/workload/videojob"
)

// SubmitAdaptiveScience only compares equivalent plans. A sweep cannot be
// collapsed to one integral. Exact approval history includes the device,
// image and problem size. Claim remains the sole placement authority.
func (s Store) SubmitAdaptiveScience(ctx context.Context, a *sciencejob.Approval, policy execution.Policy) (string, error) {
	if !a.Valid() || a.Shards() == 0 || !policy.Valid() || policy.MaxAttempts > 1 && !policy.SideEffectFree {
		return "", workload.ErrInvalid
	}
	n := a.Shards()
	if a.Operation.Integrate == nil {
		peers, err := s.MediaWorkers(ctx, a.ID(), a.CPU, a.RAM)
		if err != nil {
			return "", err
		}
		var whole, shard, join float64
		err = s.Pool.QueryRow(ctx, `WITH recent AS (
   SELECT j.application_kind kind,cardinality(t.dag_parents) deps,
    extract(epoch FROM a.ended_at-a.leased_at) seconds
   FROM workers w CROSS JOIN LATERAL (
    SELECT task_id,ended_at,leased_at FROM task_attempts WHERE worker_id=w.id AND outcome='success'
    ORDER BY ended_at DESC,id LIMIT 32
   ) a JOIN tasks t ON t.id=a.task_id JOIN jobs j ON j.id=t.job_id
   WHERE w.id=ANY($1::text[]) AND j.project_sha256=$2
  ) SELECT coalesce(avg(seconds) FILTER(WHERE kind=''),0)::float8,
   coalesce(avg(seconds) FILTER(WHERE deps=0),0)::float8,
   coalesce(avg(seconds) FILTER(WHERE deps>0),0)::float8 FROM recent`,
			append([]string{a.Worker}, a.Placement.AdditionalWorkers...), a.ID()).Scan(&whole, &shard, &join)
		if err != nil {
			return "", err
		}
		if !splitWorthwhile(a, peers, whole, shard, join) {
			n = 1
		}
	}
	if policy.MaxAttempts == 0 {
		policy.MaxAttempts = 1
	}
	policy.MinCPU, policy.MinRAM = a.CPU, a.RAM
	return s.submitRuntimeGraph(ctx, sciencejob.GraphKind, sciencejob.Name, a.ID(), a.ID(), a.Bytes(), n, policy, "auto")
}

func splitWorthwhile(a *sciencejob.Approval, peers []videojob.Worker, whole, shard, join float64) bool {
	// The small CPU fixtures were slower split. Require evidence before
	// adding containers. Explicit parallel remains available for calibration.
	if whole <= 0 || shard <= 0 || join <= 0 {
		return false
	}
	n := a.Shards()
	ready := 0
	worst := 0.0
	for _, w := range peers {
		if w.CPU < float64(a.CPU)/100 || w.Memory < a.RAM || w.Network <= 0 {
			continue
		}
		ready++
		worst = max(worst, w.RTT+float64(sciencejob.MaxResult)/w.Network)
	}
	if ready < 2 {
		return false
	}
	// Separate fetches for the join, charged at least the current network floor.
	split := float64((n+ready-1)/ready)*shard + math.Max(join, float64(n)*worst)
	return whole-split > math.Max(.25, .15*whole)
}
