package postgres

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"
	"time"

	"grid.local/grid/internal/checkpoint"
	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/partition"
	"grid.local/grid/internal/scheduler"
)

func TestConsoleProjection(t *testing.T) {
	s := database(t)
	ctx := t.Context()
	job := batchJob(t, s)
	l := takeBatch(t, s, "desk", 0)
	read := func(section string) map[string]any {
		t.Helper()
		raw, err := s.Console(ctx, section, job)
		if err != nil {
			t.Fatal(err)
		}
		for _, sensitive := range []string{"lease_id", "owner_session", "session_id", "structured_result", "input_key", "partial_output", l.ID} {
			if bytes.Contains(raw, []byte(sensitive)) {
				t.Fatal("private data exposed")
			}
		}
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	m := read("overview")
	if len(m["jobs"].([]any)) != 1 || m["workers"].([]any)[0].(map[string]any)["task_id"] != l.TaskID {
		t.Fatal("missing assignment")
	}
	for i := 1; i <= 5; i++ {
		if err := s.Record(ctx, batchOutput(t, l, i)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.PruneCheckpoints(ctx, time.Microsecond); err != nil {
		t.Fatal(err)
	}
	history := read("activity")
	if len(history["checkpoints"].([]any)) != 4 || len(history["attempts"].([]any)) != 1 ||
		history["checkpoints"].([]any)[0].(map[string]any)["event"] != "checkpoint" {
		t.Fatal("event history lost")
	}
	if read("overview")["throughput"] != float64(1) {
		t.Fatal("incorrect throughput")
	}
	raw, err := s.Console(ctx, "benchmarks", "")
	var runs []struct {
		Workers   int
		Signature string
		Seconds   float64
	}
	if err != nil || json.Unmarshal(raw, &runs) != nil || len(runs) != 1 || runs[0].Workers != 1 || len(runs[0].Signature) != 64 || runs[0].Seconds <= 0 {
		t.Fatal("invalid benchmark", err)
	}
	if _, err = s.Console(ctx, "decisions", ""); err != nil {
		t.Fatal(err)
	}
}

func TestConsoleResourceFloors(t *testing.T) {
	s := database(t)
	ctx := context.Background()
	var dataset string
	if err := s.Pool.QueryRow(ctx, "INSERT INTO datasets VALUES(gen_random_uuid(),'input','text','ready',now()) RETURNING id").Scan(&dataset); err != nil {
		t.Fatal(err)
	}
	manifest := partition.Manifest{DatasetID: dataset, Parts: []partition.Part{{ID: "p", Records: 1, Size: 2}}}
	job, err := s.SubmitOperation(ctx, manifest, []byte(`{"kind":"text.lines"}`), execution.Policy{MinRAM: 256, MinCPU: 50})
	if err != nil {
		t.Fatal(err)
	}
	q := AdaptiveQueue{s, scheduler.Defaults()}
	o := registered(t, s, "small")
	o.PredefinedOperations = true
	if l, err := q.Acquire(ctx, o, 30); err != nil || l != nil {
		t.Fatal("RAM floor ignored", err)
	}
	o.MemoryMiB = 512
	o.SessionID, _, err = s.Register(ctx, o)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.SaveTelemetry(ctx, o.WorkerID, o.SessionID, []byte(`{"logical_cores":1,"cpu_utilization_percent":70}`)); err != nil {
		t.Fatal(err)
	}
	if l, err := q.Acquire(ctx, o, 30); err != nil || l != nil {
		t.Fatal("CPU floor ignored", err)
	}
	if e, err := s.ETA(ctx, job, time.Minute); err != nil || e.EligibleSlots != 0 {
		t.Fatal(e, err)
	}
	if err = s.SaveTelemetry(ctx, o.WorkerID, o.SessionID, []byte(`{"logical_cores":1,"cpu_utilization_percent":20,"ram_available_bytes":"18446744073709551615"}`)); err != nil {
		t.Fatal(err)
	}
	if l, err := q.Acquire(ctx, o, 30); err != nil || l == nil {
		t.Fatal("eligible worker rejected", err)
	}
}

func TestBenchmarkHandoffIsSerial(t *testing.T) {
	s := database(t)
	ctx := t.Context()
	batchJob(t, s)
	first := takeBatch(t, s, "one", 0)
	if err := s.Record(ctx, checkpoint.Report{TaskID: first.TaskID, AttemptID: first.AttemptID, LeaseID: first.ID, FencingToken: first.FencingToken, Retryable: true, FailureClass: "timeout"}); err != nil {
		t.Fatal(err)
	}
	waitRetry(t, s, first.TaskID)
	second := takeBatch(t, s, "two", 0)
	for i := 1; i <= 5; i++ {
		if err := s.Record(ctx, batchOutput(t, second, i)); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := s.Console(ctx, "benchmarks", "")
	var rows []struct {
		Workers, Retries, Partitions int
		Peak                         int `json:"peak_workers"`
	}
	if err != nil || json.Unmarshal(raw, &rows) != nil || len(rows) != 1 || rows[0].Workers != 2 || rows[0].Peak != 1 || rows[0].Retries != 1 || rows[0].Partitions != 1 {
		t.Fatal(string(raw), err)
	}
}
