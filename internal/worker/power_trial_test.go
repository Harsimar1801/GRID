package worker

import (
	"os"
	"path/filepath"
	"testing"

	pb "grid.local/grid/gen/grid/v1"
	"grid.local/grid/internal/execution"
)

func TestTrialDrainOnlyAddsRestriction(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "low")
	policy := execution.PowerPolicy{TrialDrainFile: marker}
	if got := trialPower(policy, powerReady); got != powerReady {
		t.Fatal(got)
	}
	if err := os.WriteFile(marker, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if got := trialPower(policy, powerReady); got != powerDrain {
		t.Fatal(got)
	}
	for _, state := range []pb.PowerParticipation{powerStop, powerDrain, powerPaused} {
		if got := trialPower(policy, state); got != state {
			t.Fatal(got)
		}
	}
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}
	if got := trialPower(policy, powerReady); got != powerReady {
		t.Fatal(got)
	}
}
