package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"grid.local/grid/internal/application"
	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/partition"
	"grid.local/grid/internal/workload"
	"grid.local/grid/internal/workload/paralleljob"
	"grid.local/grid/internal/workload/sciencejob"
)

func (s Store) SubmitScienceGraph(ctx context.Context, a *sciencejob.Approval, policy execution.Policy) (string, error) {
	if !a.Valid() || a.Shards() == 0 {
		return "", workload.ErrInvalid
	}
	policy.MinCPU, policy.MinRAM = a.CPU, a.RAM
	return s.submitRuntimeGraph(ctx, sciencejob.GraphKind, sciencejob.Name, a.ID(), a.ID(), a.Bytes(), a.Shards(), policy, "")
}

func (s Store) SubmitParallelProject(ctx context.Context, adapter string, raw []byte, policy execution.Policy) (string, error) {
	a, err := paralleljob.Parse(adapter, raw)
	if err != nil {
		return "", workload.ErrInvalid
	}
	policy.MinCPU, policy.MinRAM = a.CPU, a.RAM
	if policy.MaxAttempts == 0 {
		policy.MaxAttempts = 1
		for _, task := range a.Plan.Tasks {
			policy.MaxAttempts = max(policy.MaxAttempts, task.Attempts)
		}
	}
	// The caller must explicitly opt into retrying its declared side-effect-free workload.
	if policy.MaxAttempts > 1 && !policy.SideEffectFree {
		return "", workload.ErrInvalid
	}
	plan := application.Plan{Kind: paralleljob.GraphKind}
	m := partition.Manifest{Version: 1}
	sources := 0
	for i := range len(a.Plan.Tasks) + 1 {
		parents := []int32{}
		for _, index := range a.Plan.Predecessors(i) {
			parents = append(parents, int32(index))
		}
		attempts := policy.MaxAttempts
		if i < len(a.Plan.Tasks) {
			attempts = min(attempts, a.Plan.Tasks[i].Attempts)
		}
		if len(parents) == 0 {
			sources++
		}
		plan.Nodes = append(plan.Nodes, application.Node{Parents: parents, Attempts: attempts})
		id := a.Package
		if i > 0 {
			id = fmt.Sprintf("%s-%d", a.Package, i)
		}
		m.Parts = append(m.Parts, partition.Part{ID: id})
	}
	if err = plan.Validate(sources, policy.MaxAttempts); err != nil {
		return "", err
	}
	return s.submitGraph(ctx, m, raw, policy, adapter, a.ID, &plan)
}

// A nil approval denotes the aggregate node, which never owns a simulation cursor.
func scienceNodeApproval(ctx context.Context, tx pgx.Tx, job, task, kind string, raw []byte) (*sciencejob.Approval, error) {
	a, err := sciencejob.Parse(raw)
	if err != nil || kind != sciencejob.GraphKind {
		return a, err
	}
	p, err := runtimeNode(ctx, tx, job, task)
	if err != nil || p.Ordinal == p.Sources {
		return nil, err
	}
	return a.Shard(p.Ordinal)
}
