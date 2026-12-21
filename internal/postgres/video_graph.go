package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"grid.local/grid/internal/application"
	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/partition"
	"grid.local/grid/internal/runtimeprofile"
	"grid.local/grid/internal/workload"
	"grid.local/grid/internal/workload/videojob"
)

func (s Store) SubmitVideoGraph(ctx context.Context, p *videojob.Approval, policy execution.Policy, size int64, count int, profile string) (string, error) {
	if !p.Valid() || !p.Distributed || size < 1 || size > videojob.MaxInput || count < 1 || count > videojob.MaxSegments || !policy.Valid() ||
		profile != "auto" && profile != "parallel" || profile == "parallel" && count > 2 {
		return "", workload.ErrInvalid
	}
	policy.MinCPU, policy.MinRAM = p.CPU, p.RAM
	policy.SideEffectFree = true
	if policy.MaxAttempts == 0 {
		policy.MaxAttempts = 3
	}
	plan := application.Plan{Kind: videojob.GraphKind, Profile: profile}
	manifest := partition.Manifest{Version: 1}
	var predecessors []int32
	for i := range count {
		plan.Nodes = append(plan.Nodes, application.Node{Parents: []int32{}, Attempts: policy.MaxAttempts})
		predecessors = append(predecessors, int32(i))
		manifest.Parts = append(manifest.Parts, partition.Part{ID: fmt.Sprintf("%s-%d", p.Input, i), Size: size})
	}
	if count > 1 {
		plan.Nodes = append(plan.Nodes, application.Node{Parents: predecessors, Attempts: policy.MaxAttempts})
		manifest.Parts = append(manifest.Parts, partition.Part{ID: p.Input + "-assembly", Size: size})
	}
	if err := plan.Validate(count, policy.MaxAttempts); err != nil {
		return "", err
	}
	return s.submitGraph(ctx, manifest, p.Bytes(), policy, videojob.Name, p.ID(), &plan)
}

// Fleet estimates only. Claim repeats all eligibility and ownership checks.
func (s Store) MediaWorkers(ctx context.Context, approval string, cpu, ram int) ([]videojob.Worker, error) {
	rows, err := s.Pool.Query(ctx, `SELECT
 least(w.cpu_slots::float8,coalesce((w.hardware_profile->>'logical_cores')::float8,w.cpu_slots)*
 (1-coalesce((w.hardware_profile->>'cpu_utilization_percent')::float8,0)/100)),
 least(w.memory_mib,coalesce((w.hardware_profile->>'ram_available_bytes')::float8/1048576,w.memory_mib))::int,
 coalesce((SELECT avg(bytes/greatest(seconds,0.01)) FROM
 (SELECT transfer_bytes AS bytes, transfer_seconds AS seconds FROM task_attempts
 WHERE worker_id=w.id AND transfer_bytes>=65536 AND ended_at IS NOT NULL ORDER BY ended_at DESC LIMIT 16) samples),4194304)::float8,
 coalesce(w.rpc_rtt_seconds,0.03)
 FROM workers w JOIN worker_health h ON h.id=w.id JOIN worker_pressure p ON p.id=w.id
 WHERE h.health='ONLINE' AND NOT p.overloaded AND w.predefined_operations AND w.dataset_execution
 AND w.cpu_slots >= $2/100.0 AND w.memory_mib >= $3
 AND ($1='' OR w.project_sha256=$1 AND w.runtime_observed_at>clock_timestamp()-make_interval(secs=>$4))
 AND w.last_poll_at>clock_timestamp()-interval '8 seconds' ORDER BY w.id LIMIT 64`, approval, cpu, ram, runtimeprofile.FreshFor.Seconds())
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[videojob.Worker])
}

func videoInput(raw []byte) (string, error) {
	approval, err := videojob.Parse(raw)
	if err != nil {
		return "", err
	}
	return approval.Input, nil
}

func videoShard(ctx context.Context, tx pgx.Tx, job, task string) (*videojob.Shard, error) {
	var index, n int
	err := tx.QueryRow(ctx, `SELECT t.input_ordinal,cardinality(m.partitions) FROM tasks t
 JOIN result_manifests m ON m.job_id=t.job_id WHERE t.id=$1 AND t.job_id=$2`, task, job).Scan(&index, &n)
	if err != nil || n == 1 {
		return nil, err
	}
	shard := &videojob.Shard{Index: index, Count: n - 1}
	if !shard.Valid() {
		return nil, workload.ErrInvalid
	}
	return shard, nil
}

func verifyVideoSegments(ctx context.Context, tx pgx.Tx, job string, shard videojob.Shard, final *videojob.Result) error {
	rows, err := tx.Query(ctx, `SELECT t.input_ordinal,a.structured_result,r.digest
 FROM tasks t JOIN task_attempts a ON a.id=t.attempt_id AND a.outcome='success'
 JOIN result_receipts r ON r.attempt_id=a.id
 WHERE t.job_id=$1 AND t.input_ordinal<$2 AND t.state='completed' ORDER BY t.input_ordinal`, job, shard.Count)
	if err != nil {
		return err
	}
	defer rows.Close()
	results := make([]videojob.Result, 0, shard.Count)
	for rows.Next() {
		var ordinal int
		var body, digest []byte
		if err := rows.Scan(&ordinal, &body, &digest); err != nil {
			return err
		}
		if ordinal != len(results) || !verified(body, digest) {
			return workload.ErrInvalid
		}
		r, e := videojob.ParseResult(body)
		if e != nil {
			return workload.ErrInvalid
		}
		results = append(results, r)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if !videojob.ValidSegments(results, shard.Count, final) {
		return workload.ErrInvalid
	}
	return nil
}

// This lookup is used only after authenticating the running assembly attempt.
// It can resolve only a completed predecessor of that task in the same job.
func (s Store) VideoDependency(ctx context.Context, job, child string, ordinal int) (string, videojob.Result, error) {
	var id string
	var raw, digest []byte
	err := s.Pool.QueryRow(ctx, `SELECT parent.id,a.structured_result,r.digest FROM tasks t
 JOIN jobs j ON j.id=t.job_id
 JOIN tasks parent ON parent.job_id=t.job_id AND parent.input_ordinal=$3 AND $3=ANY(t.dag_parents) AND parent.state='completed'
 JOIN task_attempts a ON a.id=parent.attempt_id AND a.outcome='success'
 JOIN result_receipts r ON r.attempt_id=a.id
 WHERE t.id=$1 AND t.job_id=$2 AND t.state='running' AND j.application_kind='grid.video-segments.v1'`, child, job, ordinal).Scan(&id, &raw, &digest)
	if err == pgx.ErrNoRows {
		return "", videojob.Result{}, execution.ErrStale
	}
	if err != nil {
		return "", videojob.Result{}, err
	}
	if !verified(raw, digest) {
		return "", videojob.Result{}, workload.ErrInvalid
	}
	result, err := videojob.ParseResult(raw)
	if err != nil || result.Segment == nil || result.Segment.Assembly() || result.Segment.Index != ordinal {
		return "", videojob.Result{}, workload.ErrInvalid
	}
	return id, result, nil
}
