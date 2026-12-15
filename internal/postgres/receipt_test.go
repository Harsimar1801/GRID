package postgres

import (
	"bytes"
	"grid.local/grid/internal/checkpoint"
	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/partition"
	"grid.local/grid/internal/workload/predefined"
	"io"
	"strings"
	"testing"
)

func TestValidateBeforeReceipt(t *testing.T) {
	for _, batched := range []bool{false, true} {
		s := database(t)
		ctx := t.Context()
		var id string
		if err := s.Pool.QueryRow(ctx, "INSERT INTO datasets VALUES(gen_random_uuid(),'input','text','ready',now()) RETURNING id").Scan(&id); err != nil {
			t.Fatal(err)
		}
		part := partition.Part{ID: "p", Size: 2, Records: 1, SHA256: strings.Repeat("1", 64)}
		if batched {
			part.Size = 4
			part.Records = 2
			part.BatchEnds = []int64{2, 4}
			part.BatchRecords = 1
		}
		job, err := s.SubmitOperation(ctx, partition.Manifest{DatasetID: id, Parts: []partition.Part{part}}, []byte(`{"kind":"text.lines"}`), execution.Policy{})
		if err != nil {
			t.Fatal(err)
		}
		o := registered(t, s, "validator")
		o.PredefinedOperations = true
		o.CheckpointVersion = checkpoint.Version
		l, err := s.Acquire(ctx, o, 60)
		if err != nil || l == nil {
			t.Fatal(err)
		}
		r := checkpoint.Report{TaskID: l.TaskID, LeaseID: l.ID, AttemptID: l.AttemptID, FencingToken: l.FencingToken, Started: true}
		if err = s.Record(ctx, r); err != nil {
			t.Fatal(err)
		}
		r.Started = false
		valid, err := predefined.Run(ctx, predefined.Config{Kind: "text.lines"}, strings.NewReader("a\n"))
		if err != nil {
			t.Fatal(err)
		}
		invalid := bytes.Replace(valid, []byte(`"data":1`), []byte(`"data":2`), 1)
		if batched {
			r.Batch = &checkpoint.Batch{Version: checkpoint.Version, Ordinal: 1, Output: valid}
			if err = s.Record(ctx, r); err != nil {
				t.Fatal(err)
			}
			r.Batch.Ordinal = 2
			r.Batch.Output = invalid
		} else {
			r.Value = new(int64)
			r.Structured = invalid
		}
		if s.Record(ctx, r) == nil {
			t.Fatal("accepted inconsistent count")
		}
		var state string
		var receipts int
		if err = s.Pool.QueryRow(ctx, "SELECT state,(SELECT count(*) FROM result_receipts) FROM jobs WHERE id=$1", job).Scan(&state, &receipts); err != nil || state != "running" || receipts != 0 {
			t.Fatal(state, receipts, err)
		}
		if batched {
			r.Batch.Output = valid
		} else {
			r.Structured = valid
		}
		for range 2 {
			if err = s.Record(ctx, r); err != nil {
				t.Fatal(err)
			}
		}
		cfg, stream, err := s.OperationResults(ctx, job)
		if err != nil {
			t.Fatal(err)
		}
		if err = predefined.WriteArtifact(ctx, cfg, stream, io.Discard); err != nil {
			t.Fatal(err)
		}
	}
}
