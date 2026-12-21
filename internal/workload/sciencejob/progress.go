package sciencejob

import "grid.local/grid/internal/checkpoint"

const (
	ProgressVersion = 1
	Interval        = 1 << 19
)

func (a *Approval) Checkpointable() bool {
	return a.Valid() && a.Operation.MonteCarlo != nil && a.Operation.MonteCarlo.Samples > Interval
}

func (a *Approval) Compatible(p checkpoint.Simulation) bool {
	return a.Checkpointable() && p.Version == ProgressVersion && p.Samples > 0 && p.Samples%Interval == 0 &&
		int(p.Samples) < a.Operation.MonteCarlo.Samples && p.Hits <= p.Samples
}

// Verify exactly one new prefix interval with the scalar equivalent of
// the pinned NumPy counter stream. Never iterate a worker-supplied length.
func (a *Approval) ValidAdvance(prev, next checkpoint.Simulation) bool {
	if !a.Compatible(next) || next.Samples != prev.Samples+Interval {
		return false
	}
	return a.countHits(prev, Interval) == next.Hits
}

func (a *Approval) ValidTail(prev checkpoint.Simulation, hits float64) bool {
	if !a.Compatible(prev) {
		return false
	}
	remaining := a.Operation.MonteCarlo.Samples - int(prev.Samples)
	return remaining <= Interval && float64(a.countHits(prev, remaining)) == hits
}

func (a *Approval) VerifyHits(got float64) bool {
	m := a.Operation.MonteCarlo
	return m == nil || float64(a.countHits(checkpoint.Simulation{}, m.Samples)) == got
}

func (a *Approval) countHits(prev checkpoint.Simulation, n int) uint32 {
	z := uint64(*a.Operation.MonteCarlo.Seed) + (a.offset+uint64(prev.Samples))*2*0x9e3779b97f4a7c15
	square := func() uint64 {
		z += 0x9e3779b97f4a7c15
		v := z
		v = (v ^ (v >> 30)) * 0xbf58476d1ce4e5b9
		v = (v ^ (v >> 27)) * 0x94d049bb133111eb
		x := (v ^ (v >> 31)) >> 33
		return x * x
	}
	hits := prev.Hits
	for range n {
		if square()+square() <= 1<<62 {
			hits++
		}
	}
	return hits
}
