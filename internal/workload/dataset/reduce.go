package dataset

import (
	"context"
	"math"

	"grid.local/grid/internal/ingest"
	"grid.local/grid/internal/partition"
	"grid.local/grid/internal/workload"
)

var _ workload.Reducer = Lines{}
var _ partition.Operation = Lines{}

func (Lines) PlanDataset(ctx context.Context, src workload.Source, d ingest.Dataset, opts partition.Options) (partition.Manifest, error) {
	if d.Format != "text" {
		return partition.Manifest{}, workload.ErrInvalid
	}
	return (partition.Engine{}).Plan(ctx, src, d, opts)
}

func (Lines) Aggregation() workload.Aggregation { return workload.Global }

// Reduce sums physical line counts. Only text partitions are suitable for
// this operation. CSV records can contain multiple physical lines.
func (Lines) Reduce(ids []string, committed map[string]workload.Result) (workload.Result, error) {
	if len(ids) != len(committed) {
		return workload.Result{}, workload.ErrInvalid
	}
	seen := make(map[string]bool, len(ids))
	var total int64
	for _, id := range ids {
		result, ok := committed[id]
		if id == "" || !ok || seen[id] || result.Value < 0 || result.Value > math.MaxInt64-total {
			return workload.Result{}, workload.ErrInvalid
		}
		seen[id] = true
		total += result.Value
	}
	return workload.Result{Value: total}, nil
}
