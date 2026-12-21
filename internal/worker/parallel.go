package worker

import (
	"context"
	"io"

	pb "grid.local/grid/gen/grid/v1"
	"grid.local/grid/internal/projectbundle"
	"grid.local/grid/internal/sandbox"
	"grid.local/grid/internal/workload"
	"grid.local/grid/internal/workload/javajob"
	"grid.local/grid/internal/workload/nativejob"
	"grid.local/grid/internal/workload/paralleljob"
	"grid.local/grid/internal/workload/pythonjob"
)

func (a *Agent) parallelPlan(adapter string) *projectbundle.Parallel {
	switch {
	case adapter == pythonjob.Name && a.Python != nil:
		return a.Python.Approval.Parallel
	case adapter == javajob.Name && a.Java != nil:
		return a.Java.Approval.Parallel
	case nativejob.Supports(adapter) && a.Native != nil:
		return a.Native.Approval.Parallel
	}
	return nil
}

func (a *Agent) executeParallel(ctx context.Context, client pb.GridServiceClient, task *pb.Assignment, plan *projectbundle.Parallel) ([]byte, error) {
	index := int(task.ApplicationNode.Ordinal)
	reader := a.graphReader(client, task)
	read := func(i int) ([]byte, error) { return reader(ctx, i) }
	values, err := paralleljob.GatherScalars(plan, index, read)
	if err != nil {
		return nil, err
	}
	if index == len(plan.Tasks) {
		return paralleljob.Reduce(plan, values)
	}
	ctx = sandbox.WithParallelTask(ctx, plan.Tasks[index], values)
	var raw []byte
	switch task.Adapter {
	case pythonjob.Name:
		raw, err = a.Python.Execute(ctx, func(io.Writer) error { return nil })
	case javajob.Name:
		raw, err = a.Java.Execute(ctx)
	default:
		raw, err = a.Native.Execute(ctx)
	}
	if err != nil {
		return nil, err
	}
	if _, err = paralleljob.Value(task.Adapter, raw, plan.Tasks[index].Output); err != nil {
		return nil, workload.ErrInvalid
	}
	return raw, nil
}
