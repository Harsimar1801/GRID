package sandbox

import (
	"context"
	"strconv"
	"strings"

	"grid.local/grid/internal/projectbundle"
)

type parallelTaskKey struct{}

// WithParallelTask passes only approved scalar input to the existing run stage.
func WithParallelTask(ctx context.Context, task projectbundle.Task, parents []int64) context.Context {
	values := make([]string, len(parents))
	for i, value := range parents {
		values[i] = strconv.FormatInt(value, 10)
	}
	return context.WithValue(ctx, parallelTaskKey{}, map[string]string{
		"GRID_TASK_ID":        task.ID,
		"GRID_TASK_PARAMETER": strconv.FormatInt(task.Parameter, 10),
		"GRID_TASK_PARENTS":   strings.Join(values, ","),
	})
}

func taskEnvironment(ctx context.Context) map[string]string {
	value, _ := ctx.Value(parallelTaskKey{}).(map[string]string)
	return value
}
