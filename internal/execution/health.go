package execution

import "time"

type HealthPolicy struct {
	Interval     time.Duration
	SuspectAfter int
	OfflineAfter int
}

func DefaultHealth() HealthPolicy { return HealthPolicy{10 * time.Second, 3, 6} }

func (p HealthPolicy) Valid() bool {
	return p.Interval >= time.Second && p.Interval <= time.Minute && p.Interval%time.Second == 0 &&
		p.SuspectAfter >= 2 && p.OfflineAfter > p.SuspectAfter && p.OfflineAfter <= 60
}

type Health string

const (
	Online    Health = "ONLINE"
	Busy      Health = "BUSY"
	Degraded  Health = "DEGRADED"
	Draining  Health = "DRAINING"
	Suspected Health = "SUSPECTED"
	Offline   Health = "OFFLINE"
)
