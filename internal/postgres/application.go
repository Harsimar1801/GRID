package postgres

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
	"grid.local/grid/internal/application"
	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/partition"
	"grid.local/grid/internal/workload"
	"grid.local/grid/internal/workload/nativejob"
	"grid.local/grid/internal/workload/paralleljob"
	"grid.local/grid/internal/workload/predefined"
	"grid.local/grid/internal/workload/renderjob"
	"grid.local/grid/internal/workload/sciencejob"
	"grid.local/grid/internal/workload/videojob"
)

// Only controller-compiled definitions may turn a catalog manifest into work.
func (s Store) SubmitApplication(ctx context.Context, m partition.Manifest, request application.Request, policy execution.Policy) (string, error) {
	d, err := request.Resolve()
	if err != nil || m.Format != "csv" || !m.Options.Header || m.Records < 1 {
		return "", workload.ErrInvalid
	}
	attempts := policy.MaxAttempts
	if attempts == 0 {
		attempts = 3
	}
	plan := d.Decompose(len(m.Parts), attempts)
	if err := plan.Validate(len(m.Parts), attempts); err != nil {
		return "", err
	}
	cfg, err := json.Marshal(d.Operation())
	if err != nil {
		return "", err
	}
	return s.submitGraph(ctx, plan.Extend(m), cfg, policy, predefined.Name, "", &plan)
}

// Called under the parent lock after elastic routing selects the final task.
// Every retry reconstructs exactly the same input or fails closed.
func joinManifest(ctx context.Context, tx pgx.Tx, job, task, kind string) ([]byte, error) {
	var key string
	var deps []int32
	var previous []byte
	err := tx.QueryRow(ctx, `SELECT input_key,dag_parents,CASE WHEN attempts>0 THEN input_manifest END
 FROM tasks WHERE id=$1 AND job_id=$2`, task, job).Scan(&key, &deps, &previous)
	if err != nil {
		return nil, err
	}
	if deps == nil {
		return nil, workload.ErrInvalid
	}
	if len(deps) == 0 {
		return nil, nil
	}
	rows, err := tx.Query(ctx, `SELECT a.structured_result,r.digest FROM tasks t
 JOIN task_attempts a ON a.id=t.attempt_id AND a.task_id=t.id AND a.outcome='success'
 JOIN result_receipts r ON r.attempt_id=a.id
 WHERE t.job_id=$1 AND t.state='completed' AND t.input_ordinal=ANY($2::int[])
 ORDER BY t.input_ordinal`, job, deps)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var receipts [][]byte
	for rows.Next() {
		var body, digest []byte
		if err := rows.Scan(&body, &digest); err != nil {
			return nil, err
		}
		if !verified(body, digest) {
			return nil, workload.ErrInvalid
		}
		receipts = append(receipts, body)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(receipts) != len(deps) {
		return nil, workload.ErrInvalid
	}
	d, err := (application.Request{Kind: kind}).Resolve()
	if err != nil {
		return nil, err
	}
	input, err := d.Join(receipts)
	if err != nil {
		return nil, err
	}
	if previous != nil {
		var old application.Input
		if json.Unmarshal(previous, &old) != nil || !old.Valid(key) || !bytes.Equal(old.Content, input.Content) || old.Expected != input.Expected {
			return nil, workload.ErrInvalid
		}
		return nil, nil
	}
	return input.Seal(key)
}

// Read the graph and parent state at one statement snapshot. Expose no
// credential, input, lease or uncommitted output to the operator.
func (s Store) Application(ctx context.Context, job string) (json.RawMessage, error) {
	var body, raw, digest []byte
	var state execution.State
	var kind string
	var intact bool
	err := s.Pool.QueryRow(ctx, `SELECT j.state,j.application_kind,jsonb_build_object('job_id',j.id,'kind',j.application_kind,'state',j.state,
 'total',cardinality(m.partitions),'completed',count(*) FILTER(WHERE t.state='completed'),
 'tasks',jsonb_agg(jsonb_build_object('ordinal',t.input_ordinal,'task_id',t.id,'state',t.state,
 'parents',t.dag_parents,'attempts',t.attempts,'max_attempts',t.node_attempts,
 'name',CASE WHEN j.application_kind='grid.project-parallel.v1' THEN convert_from(j.operation_config,'UTF8')::jsonb->'parallel'->'tasks'->t.input_ordinal->>'id' END,
 'waiting_for_dependencies',t.state='pending' AND NOT grid_ready(t.job_id,t.dag_parents),
 'sha256',encode(r.digest,'hex')) ORDER BY t.input_ordinal)),
 CASE WHEN j.state='succeeded' THEN a.structured_result END,r2.digest,
 count(*)=cardinality(m.partitions) AND bool_and(t.state='completed' AND r.digest IS NOT NULL
 AND r.digest=sha256(committed.structured_result) AND t.input_key=m.partitions[t.input_ordinal+1])
 FROM jobs j JOIN result_manifests m ON m.job_id=j.id JOIN tasks t ON t.job_id=j.id
 LEFT JOIN task_attempts committed ON committed.id=t.attempt_id
 LEFT JOIN result_receipts r ON r.attempt_id=t.attempt_id
 JOIN tasks sink ON sink.job_id=j.id AND sink.input_ordinal=cardinality(m.partitions)-1
 LEFT JOIN task_attempts a ON a.id=sink.attempt_id AND a.outcome='success'
 LEFT JOIN result_receipts r2 ON r2.attempt_id=a.id
 WHERE j.id=$1 AND j.application_kind<>'' GROUP BY j.id,m.partitions,a.id,r2.digest`, job).Scan(&state, &kind, &body, &raw, &digest, &intact)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, execution.ErrMissing
	}
	if err != nil || state != execution.Succeeded {
		return body, err
	}
	if !intact || !verified(raw, digest) {
		return nil, workload.ErrInvalid
	}
	if kind == videojob.GraphKind {
		_, e := videojob.ParseResult(raw)
		if e != nil {
			return nil, e
		}
		var view map[string]json.RawMessage
		if e = json.Unmarshal(body, &view); e != nil {
			return nil, e
		}
		view["video"] = raw
		return json.Marshal(view)
	}
	if runtimeGraph(kind) {
		var detail any
		if kind == sciencejob.GraphKind {
			r, err := sciencejob.ParseResult(raw)
			if err != nil {
				return nil, err
			}
			detail = r
		} else if kind == paralleljob.GraphKind {
			r, ok := paralleljob.ParseResult(raw)
			if !ok {
				return nil, workload.ErrInvalid
			}
			detail = r
		} else if kind == nativejob.GraphKind {
			r, err := nativejob.ParseResult(raw)
			if err != nil {
				return nil, err
			}
			detail = map[string]any{"compile_exit": r.Compile.Exit, "executable_sha256": r.Executable.SHA256}
		} else {
			r, err := renderjob.ParseResult(raw)
			if err != nil {
				return nil, err
			}
			detail = map[string]any{"first_frame": r.First, "frame_end_exclusive": r.End, "sha256": r.SHA256}
		}
		var view map[string]json.RawMessage
		if err := json.Unmarshal(body, &view); err != nil {
			return nil, err
		}
		view["result"], err = json.Marshal(detail)
		if err != nil {
			return nil, err
		}
		return json.Marshal(view)
	}
	total, err := application.Total(raw)
	if err != nil {
		return nil, err
	}
	var view map[string]json.RawMessage
	if err = json.Unmarshal(body, &view); err != nil {
		return nil, err
	}
	view["sum"], err = json.Marshal(total)
	if err != nil {
		return nil, err
	}
	return json.Marshal(view)
}
