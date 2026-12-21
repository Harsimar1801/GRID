package sandbox

import (
	"slices"
	"testing"

	"grid.local/grid/internal/workload/sciencejob"
)

func TestPhase66ScientificGPUSelection(t *testing.T) {
	approval := &sciencejob.Approval{CPU: 100, RAM: 512}
	device := "GPU-01234567-0123-0123-0123-0123456789ab"
	if slices.Contains(scientificArgs("test", approval, device), "--gpus") {
		t.Fatal("default used GPU")
	}
	approval.Device = "cuda"
	if slices.Contains(scientificArgs("test", approval, "all"), "--gpus") {
		t.Fatal("accepted an unscoped device")
	}
	args := scientificArgs("test", approval, device)
	for _, item := range []string{"--gpus", "device=" + device, "--network=none", "--pids-limit=32", "--user=65532:65532", "--memory=512m", "--read-only", "--cap-drop=ALL"} {
		if !slices.Contains(args, item) {
			t.Fatal("missing", item)
		}
	}
}
