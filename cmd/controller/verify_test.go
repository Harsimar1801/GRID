package main

import (
	"grid.local/grid/internal/checkpoint"
	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/partition"
	"grid.local/grid/internal/postgres"
	"grid.local/grid/internal/scheduler"
	"grid.local/grid/internal/workload/predefined"
	"strings"
	"testing"
)

func TestOfflineArtifactVerification(t *testing.T) {
	c := isolated(t)
	ctx := t.Context()
	s := credentialStore(t, c)
	if err := postgres.Migrate(ctx, s.Pool); err != nil {
		t.Fatal(err)
	}
	var dataset string
	if err := s.Pool.QueryRow(ctx, "INSERT INTO datasets VALUES(gen_random_uuid(),'input','text','ready',now()) RETURNING id").Scan(&dataset); err != nil {
		t.Fatal(err)
	}
	_, err := s.SubmitOperation(ctx, partition.Manifest{DatasetID: dataset, Parts: []partition.Part{{ID: "p", Records: 1, Size: 2}}}, []byte(`{"kind":"text.lines"}`), execution.Policy{})
	if err != nil {
		t.Fatal(err)
	}
	o := scheduler.Offer{WorkerID: "fixture", CPU: 1, MemoryMiB: 128, PredefinedOperations: true}
	o.SessionID, _, err = s.Register(ctx, o)
	if err != nil {
		t.Fatal(err)
	}
	l, err := s.Acquire(ctx, o, 60)
	if err != nil || l == nil {
		t.Fatal(err)
	}
	raw, err := predefined.Run(ctx, predefined.Config{Kind: "text.lines"}, strings.NewReader("x\n"))
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Record(ctx, checkpoint.Report{TaskID: l.TaskID, AttemptID: l.AttemptID, LeaseID: l.ID, FencingToken: l.FencingToken, Value: new(int64), Structured: raw}); err != nil {
		t.Fatal(err)
	}
	if err = verifyResults(ctx, c.Database); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Pool.Exec(ctx, "UPDATE result_receipts SET digest=sha256('corrupt'::bytea)"); err != nil {
		t.Fatal(err)
	}
	if verifyResults(ctx, c.Database) == nil {
		t.Fatal("missed corrupted receipt")
	}
}
