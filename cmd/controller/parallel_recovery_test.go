package main

import (
	"context"
	"testing"
)

func verifyPhase66ProjectRecovery(t *testing.T, ctx context.Context, b benchCluster, job string, nodes []*graphWorkerFixture) {
	t.Helper()
	tasks, err := b.db.Tasks(ctx, job)
	if err != nil || len(tasks) != 4 {
		t.Fatal("unexpected graph", err)
	}
	target := tasks[2].ID
	for _, n := range nodes {
		n.targetTask.Store(&target)
		n.gate.Store(true)
	}
	var interrupted int
	select {
	case <-nodes[0].hit:
		interrupted = 0
	case <-nodes[1].hit:
		interrupted = 1
	case <-ctx.Done():
		t.Fatal("dependent task never entered its runtime stage")
	}
	nodes[interrupted].cancel()
	<-nodes[interrupted].done
	survivor := nodes[1-interrupted]
	close(survivor.release)
	tasks = waitMediaJob(t, ctx, b.live, job, 4)
	phase65Reassigned(t, ctx, b, target, survivor.name)
	if tasks[0].Attempts != 1 || tasks[1].Attempts != 1 {
		t.Fatal("repeated committed predecessor")
	}
	verifyPhase66Project(t, ctx, b, job, tasks[3].ID)
}
