package execution

// PowerPolicy uses zero to disable a battery threshold. DrainPercent
// allows a supported task to finish and publish its current batch.
type PowerPolicy struct {
	ChargingOnly bool
	MinPercent   uint32
	DrainPercent uint32
	Paused       bool
	PauseFile    string
	// TrialDrainFile simulates the low-battery drain decision without changing real telemetry.
	TrialDrainFile string
}

func (p PowerPolicy) Enabled() bool { return p != (PowerPolicy{}) }
