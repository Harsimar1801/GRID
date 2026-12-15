package scheduler

import (
	"testing"
	"time"
)

func TestFairHandoffLeavesOtherHintsAvailable(t *testing.T) {
	now := time.Unix(500, 0)
	a, b, c := sampleWorker("a"), sampleWorker("b"), sampleWorker("c")
	b.WaitingSince = now.Add(-time.Minute)
	fleet := []Worker{a, b, c}
	task := Task{CPU: .1, RAM: 64, Remaining: 3}
	pending := []Pending{{ID: "head", Preferred: "a", Bytes: 1024}, {ID: "second", Preferred: "a", Bytes: 1024}, {ID: "third", Preferred: "c", Bytes: 1024}}
	for who, want := range map[string]string{"a": "second", "b": "head", "c": "third"} {
		d, err := Defaults().Dispatch(now, who, task, pending, fleet)
		if err != nil || d.TaskID != want {
			t.Errorf("poller %s got %q, want %q (%v)", who, d.TaskID, want, err)
		}
	}
}
