package execution

import (
	"slices"
	"testing"
)

func TestTransitions(t *testing.T) {
	jobs := map[State][]State{Queued: {Running, Cancelled}, Running: {Succeeded, Failed, Cancelled}}
	tasks := map[State][]State{Pending: {Leased, Failed, Cancelled}, Retrying: {Leased, Failed, Cancelled}, Leased: {Running, Retrying, Checkpointed, Completed, Failed, Cancelled}, Running: {Retrying, Checkpointed, Completed, Failed, Cancelled}, Checkpointed: {Completed}}
	states := []State{Pending, Leased, Retrying, Running, Checkpointed, Completed, Failed, Cancelled, Queued, Succeeded}
	for task, edges := range map[bool]map[State][]State{true: tasks, false: jobs} {
		for _, from := range states {
			for _, to := range states {
				if CanTransition(from, to, task) != slices.Contains(edges[from], to) {
					t.Error(task, from, to)
				}
			}
		}
	}
}
