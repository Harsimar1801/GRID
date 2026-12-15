package worker

import (
	"errors"
	"os"

	pb "grid.local/grid/gen/grid/v1"
	"grid.local/grid/internal/execution"
)

var errPowerYield = errors.New("worker power policy stopped execution")

const (
	powerReady  = pb.PowerParticipation_POWER_PARTICIPATION_READY
	powerDrain  = pb.PowerParticipation_POWER_PARTICIPATION_DRAINING
	powerStop   = pb.PowerParticipation_POWER_PARTICIPATION_RESTRICTED
	powerPaused = pb.PowerParticipation_POWER_PARTICIPATION_PAUSED
)

func powerParticipation(policy execution.PowerPolicy, profile *pb.HardwareProfile, previous pb.PowerParticipation) pb.PowerParticipation {
	if !policy.Enabled() {
		return pb.PowerParticipation_POWER_PARTICIPATION_UNSPECIFIED
	}
	if policy.ChargingOnly && !profile.GetCharging() {
		return powerStop
	}
	paused := pauseRequested(policy)
	threshold := max(policy.MinPercent, policy.DrainPercent)
	if profile != nil && profile.BatteryPercent != nil {
		percent := profile.GetBatteryPercent()
		if policy.MinPercent > 0 && percent <= policy.MinPercent {
			return powerStop
		}
		if paused {
			return powerPaused
		}
		if policy.DrainPercent > 0 && percent <= policy.DrainPercent {
			return powerDrain
		}
		// Require a two-point recovery margin when possible.
		if threshold > 0 && (previous == powerDrain || previous == powerStop) && percent < min(100, threshold+2) {
			return powerDrain
		}
	} else if threshold > 0 && (previous == powerDrain || previous == powerStop) {
		return previous
	}
	if paused {
		return powerPaused
	}
	return powerReady
}

func pauseRequested(policy execution.PowerPolicy) bool {
	if policy.Paused {
		return true
	}
	return markerPresent(policy.PauseFile)
}

func markerPresent(path string) bool {
	if path == "" {
		return false
	}
	_, err := os.Stat(path)
	return !errors.Is(err, os.ErrNotExist)
}

// A local trial can add a drain restriction. Physical restrictions and
// user pauses always win. The hardware profile still reports actual values.
func trialPower(policy execution.PowerPolicy, actual pb.PowerParticipation) pb.PowerParticipation {
	if actual == powerReady && markerPresent(policy.TrialDrainFile) {
		return powerDrain
	}
	return actual
}

func (a *Agent) powerState() pb.PowerParticipation { return pb.PowerParticipation(a.power.Load()) }
