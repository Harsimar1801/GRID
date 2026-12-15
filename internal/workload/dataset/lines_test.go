package dataset

import (
	"context"
	"errors"
	"strings"
	"testing"

	"grid.local/grid/internal/ingest"
	"grid.local/grid/internal/partition"
	"grid.local/grid/internal/workload"
)

func TestStream(t *testing.T) {
	for input, want := range map[string]int64{"": 0, "\n": 1, "a\r\nb": 2, "a\nb\n": 2, strings.Repeat("a", 70000) + "\n": 1} {
		got, err := count(t.Context(), strings.NewReader(input), int64(len(input)))
		if err != nil || got.Value != want {
			t.Fatal(got, err)
		}
	}
	if _, err := count(t.Context(), strings.NewReader("123"), 2); !errors.Is(err, workload.ErrInvalid) {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := count(ctx, strings.NewReader("a"), 2); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestRejectUntrustedInput(t *testing.T) {
	l := Lines{}
	for _, keys := range [][]string{nil, {"file:///etc/passwd"}, {"datasets/a", "datasets/a"}, {"datasets/a/../b"}, {"datasets/x;exit"}, {"datasets/dir/"}} {
		if _, err := l.Plan(keys); !errors.Is(err, workload.ErrInvalid) {
			t.Fatal(keys)
		}
	}
	if _, err := l.Execute(t.Context(), nil, workload.Partition{Adapter: "shell", Input: "datasets/good"}); !errors.Is(err, workload.ErrInvalid) {
		t.Fatal(err)
	}
}

func TestGlobalReduction(t *testing.T) {
	l := Lines{}
	if _, err := l.PlanDataset(t.Context(), nil, ingest.Dataset{Format: "csv"}, partition.Options{TargetBytes: 1}); !errors.Is(err, workload.ErrInvalid) {
		t.Fatal(err)
	}
	results := map[string]workload.Result{"a": {Value: 2}, "b": {Value: 3}}
	if sum, err := l.Reduce([]string{"b", "a"}, results); err != nil || sum.Value != 5 || l.Aggregation() != workload.Global {
		t.Fatal(sum, err)
	}
	for _, ids := range [][]string{{"a", "a"}, {"a"}, {"a", "c"}} {
		if _, err := l.Reduce(ids, results); err == nil {
			t.Fatal(ids)
		}
	}
}
