package postgres

import (
	"bytes"
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"grid.local/grid/internal/application"
	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/partition"
	"grid.local/grid/internal/workload"
	"grid.local/grid/internal/workload/nativejob"
	"grid.local/grid/internal/workload/paralleljob"
	"grid.local/grid/internal/workload/renderjob"
	"grid.local/grid/internal/workload/sciencejob"
)

func runtimeGraph(kind string) bool {
	return kind == nativejob.GraphKind || kind == renderjob.GraphKind || kind == sciencejob.GraphKind || kind == paralleljob.GraphKind
}

func (s Store) SubmitNativeGraph(ctx context.Context, a *nativejob.Approval, policy execution.Policy) (string, error) {
	if !a.Valid() || len(a.Units) < 2 {
		return "", workload.ErrInvalid
	}
	policy.MinCPU, policy.MinRAM = a.CPU, a.RAM
	return s.submitRuntimeGraph(ctx, nativejob.GraphKind, a.Adapter, a.ID(), a.Package, a.Bytes(), len(a.Units), policy, "")
}

func (s Store) SubmitRender(ctx context.Context, a *renderjob.Approval, policy execution.Policy, parallel bool) (string, error) {
	if !a.Valid() {
		return "", workload.ErrInvalid
	}
	policy.MinCPU, policy.MinRAM = a.CPU, a.RAM
	count := 1
	if parallel {
		count = a.Ranges()
	}
	return s.submitRuntimeGraph(ctx, renderjob.GraphKind, renderjob.Name, a.ID(), a.ID(), a.Bytes(), count, policy, "")
}

func (s Store) submitRuntimeGraph(ctx context.Context, kind, adapter, digest, key string, config []byte, count int, policy execution.Policy, profile string) (string, error) {
	policy.SideEffectFree = true
	if policy.MaxAttempts == 0 {
		policy.MaxAttempts = 3
	}
	plan := application.Plan{Kind: kind, Profile: profile}
	m := partition.Manifest{Version: 1}
	var edges []int32
	for i := range count {
		plan.Nodes = append(plan.Nodes, application.Node{Parents: []int32{}, Attempts: policy.MaxAttempts})
		input := key
		if i > 0 {
			input = fmt.Sprintf("%s-%d", key, i)
		}
		m.Parts = append(m.Parts, partition.Part{ID: input})
		edges = append(edges, int32(i))
	}
	if count > 1 {
		plan.Nodes = append(plan.Nodes, application.Node{Parents: edges, Attempts: policy.MaxAttempts})
		m.Parts = append(m.Parts, partition.Part{ID: key + "-join"})
	}
	if err := plan.Validate(count, policy.MaxAttempts); err != nil {
		return "", err
	}
	return s.submitGraph(ctx, m, config, policy, adapter, digest, &plan)
}

func runtimeNode(ctx context.Context, tx pgx.Tx, job, task string) (*execution.NodePosition, error) {
	var p execution.NodePosition
	err := tx.QueryRow(ctx, `SELECT t.input_ordinal,greatest(1,cardinality(m.partitions)-1) FROM tasks t
 JOIN result_manifests m ON m.job_id=t.job_id WHERE t.id=$1 AND t.job_id=$2`, task, job).Scan(&p.Ordinal, &p.Sources)
	return &p, err
}

func validateRuntimeGraphResult(ctx context.Context, tx pgx.Tx, job, task, kind, adapter string, config, raw []byte) error {
	p, err := runtimeNode(ctx, tx, job, task)
	if err != nil {
		return err
	}
	read := func(i int) ([]byte, error) { return runtimeDependency(ctx, tx, job, task, i) }
	if kind == paralleljob.GraphKind {
		a, err := paralleljob.Parse(adapter, config)
		if err != nil || p.Sources != len(a.Plan.Tasks) {
			return workload.ErrInvalid
		}
		if p.Ordinal < p.Sources {
			if _, err = paralleljob.Value(adapter, raw, a.Plan.Tasks[p.Ordinal].Output); err != nil {
				return workload.ErrInvalid
			}
			_, err = paralleljob.Gather(a.Plan, p.Ordinal, adapter, read)
			return err
		}
		joined, err := paralleljob.Aggregate(a.Plan, adapter, read)
		if err != nil {
			return err
		}
		if !bytes.Equal(joined, raw) {
			return workload.ErrInvalid
		}
		return nil
	}
	if kind == sciencejob.GraphKind {
		a, err := sciencejob.Parse(config)
		if err != nil || p.Sources != a.Shards() {
			return workload.ErrInvalid
		}
		if p.Ordinal == p.Sources {
			joined, err := a.Aggregate(read)
			if err != nil {
				return err
			}
			if !bytes.Equal(joined, raw) {
				return workload.ErrInvalid
			}
			return nil
		}
		shard, err := a.Shard(p.Ordinal)
		if err != nil {
			return workload.ErrInvalid
		}
		if _, err := shard.Verify(raw); err != nil {
			return workload.ErrInvalid
		}
		return nil
	}
	if kind == nativejob.GraphKind {
		a, err := nativejob.Parse(config)
		if err != nil || p.Sources != len(a.Units) {
			return workload.ErrInvalid
		}
		if p.Ordinal < p.Sources {
			_, err = a.VerifyUnit(p.Ordinal, raw)
			if err != nil {
				return workload.ErrInvalid
			}
			return nil
		}
		r, err := nativejob.ParseResult(raw)
		if err != nil || r.Adapter != a.Adapter || *r.Compile.Exit != 0 || r.Executable == nil || a.Run != (r.Run != nil) || r.Run != nil && *r.Run.Exit != 0 {
			return workload.ErrInvalid
		}
		for i := range p.Sources {
			object, err := runtimeDependency(ctx, tx, job, task, i)
			if err != nil {
				return err
			}
			if _, err := a.VerifyUnit(i, object); err != nil {
				return workload.ErrInvalid
			}
		}
		return nil
	}
	a, err := renderjob.Parse(config)
	if err != nil {
		return workload.ErrInvalid
	}
	result, err := a.Verify(p.Ordinal, p.Sources, raw)
	if err != nil {
		return workload.ErrInvalid
	}
	if p.Sources > 1 && p.Ordinal == p.Sources {
		joined, err := a.Join(p.Sources, func(i int) ([]byte, error) { return runtimeDependency(ctx, tx, job, task, i) })
		if err != nil {
			return err
		}
		if joined.SHA256 != result.SHA256 {
			return workload.ErrInvalid
		}
	}
	return nil
}

type dependencyQuery interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func runtimeDependency(ctx context.Context, db dependencyQuery, job, child string, index int) ([]byte, error) {
	var raw, digest []byte
	err := db.QueryRow(ctx, `SELECT a.structured_result,r.digest FROM tasks t JOIN jobs j ON j.id=t.job_id
 JOIN tasks parent ON parent.job_id=t.job_id AND parent.input_ordinal=$3 AND $3=ANY(t.dag_parents) AND parent.state='completed'
 JOIN task_attempts a ON a.id=parent.attempt_id AND a.outcome='success'
 JOIN result_receipts r ON r.attempt_id=a.id
 WHERE t.id=$1 AND t.job_id=$2 AND t.state='running' AND j.application_kind IN ('grid.native-units.v1','grid.render-frames.v1','grid.science-shards.v1','grid.project-parallel.v1')`, child, job, index).Scan(&raw, &digest)
	if err == pgx.ErrNoRows {
		return nil, execution.ErrStale
	}
	if err != nil {
		return nil, err
	}
	if !verified(raw, digest) {
		return nil, workload.ErrInvalid
	}
	return raw, nil
}

func (s Store) RuntimeDependency(ctx context.Context, job, child string, index int) ([]byte, error) {
	return runtimeDependency(ctx, s.Pool, job, child, index)
}
