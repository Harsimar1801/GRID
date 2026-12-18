package scheduler

import (
	"math"
	"time"
)

const RouteWindow = 32

type ElasticPolicy struct {
	Enabled                bool
	MinGain, Cooldown      time.Duration
	MinPercent, CPUPercent int
}

func (e ElasticPolicy) Valid() bool {
	return e == (ElasticPolicy{}) || (e.MinGain >= time.Millisecond && e.MinGain <= time.Hour && e.Cooldown >= time.Second && e.Cooldown <= time.Hour && e.MinPercent >= 1 && e.MinPercent <= 100 && e.CPUPercent >= 1 && e.CPUPercent <= 100)
}

// Preferences carry no execution rights. Only the caller can receive a
// lease, and only for one ready task in the locked job.
type Pending struct {
	ID, Preferred string
	Bytes         float64
	Cooling       bool
}
type Route struct{ TaskID, Worker string }
type Placement struct {
	TaskID   string
	Decision Decision
	Routes   []Route
}
type Balance struct {
	Action   string  `json:"action"`
	From     string  `json:"from,omitempty"`
	Before   float64 `json:"before_seconds,omitempty"`
	After    float64 `json:"after_seconds,omitempty"`
	Gain     float64 `json:"saved_seconds,omitempty"`
	Transfer float64 `json:"transfer_seconds"`
}

func (w Worker) capable(t Task) bool {
	return w.Compatible && !w.Overloaded && w.Slots > 0 && w.Queued >= 0 && float64(w.CPU) >= t.CPU && w.RAM >= t.RAM && w.FreeCPU >= t.CPU && w.FreeRAM >= t.RAM
}

// Predict service at the measured CPU headroom. A change in preference
// always pays the full transfer because workers stage immutable inputs.
func (w Worker) compute(bytes float64) float64 {
	throughput := rate(w.Throughput, rate(rate(w.Benchmark, 200*MiB)/4, 50*MiB))
	return .25 + bytes/throughput/max(.1, min(1, w.FreeCPU))
}
func (w Worker) transfer(bytes float64) float64 {
	return bytes/rate(w.Network, 32*MiB) + 2*w.latency()
}
func (w Worker) service(bytes float64) (seconds, transfer float64) {
	transfer = w.transfer(bytes)
	return (w.compute(bytes) + transfer) / max(.25, unit(w.Reliability)), transfer
}

// Dispatch considers a bounded window in queue order. The existing policy
// handles unrouted work. An idle poller without local work may shorten a
// peer's queued tail, including the time left on its active assignment.
func (p Policy) Dispatch(now time.Time, caller string, base Task, pending []Pending, fleet []Worker) (Placement, error) {
	var result Placement
	if len(pending) == 0 {
		return result, nil
	}
	capable := map[string]Worker{}
	tail := map[string]float64{}
	idle := 0
	for _, w := range fleet {
		if w.capable(base) {
			capable[w.ID] = w
			tail[w.ID] = w.BusySeconds
			if w.Queued < w.Slots {
				idle++
			}
		}
	}
	me, ok := capable[caller]
	if !ok || me.Queued >= me.Slots {
		return result, nil
	}
	own, open := -1, -1
	for i, r := range pending {
		w, valid := capable[r.Preferred]
		if !valid {
			if open < 0 {
				open = i
			}
			continue
		}
		sec, _ := w.service(r.Bytes)
		tail[w.ID] += sec
		if w.ID == caller && own < 0 {
			own = i
		}
	}
	// A hint has no ownership rights. Give an overdue candidate priority
	// on the queue head. Allow minor model noise only at equal or lower
	// transfer cost, capped at the smaller of 5% and the gain threshold.
	// Cooldown is supplied for the actual candidate by the store.
	base.Bytes = pending[0].Bytes
	fair, err := p.Choose(now, base, fleet)
	if err != nil {
		return result, err
	}
	if fair.Fairness {
		head := pending[0]
		donor, valid := capable[head.Preferred]
		if valid && donor.ID != fair.Worker && !head.Cooling {
			before := tail[donor.ID]
			old, transfer := donor.service(head.Bytes)
			after := max(before-old, fair.Seconds)
			if after <= before || fair.Transfer <= transfer && after-before <= min(.05*old, p.Elastic.MinGain.Seconds()) {
				if caller == fair.Worker {
					fair.Balance = &Balance{Action: "fair", From: donor.ID, Before: before, After: after, Gain: max(0, before-after), Transfer: fair.Transfer}
					return Placement{TaskID: head.ID, Decision: fair}, nil
				}
				// Yield only the head. A different poller may still take
				// its own queued work without stealing the handoff.
				if own == 0 {
					own = -1
					for i := 1; i < len(pending); i++ {
						if pending[i].Preferred == caller {
							own = i
							break
						}
					}
				}
				if own < 0 {
					return result, nil
				}
			}
		}
	}
	pick := own
	action := Balance{Action: "preferred"}
	if pick < 0 && open < 0 {
		// A single steal can only remove the donor's own service time.
		// Compare the two affected queue tails before and after the move.
		for i, r := range pending {
			donor, valid := capable[r.Preferred]
			if !valid || r.Cooling {
				continue
			}
			old, _ := donor.service(r.Bytes)
			cost, transfer := me.service(r.Bytes)
			before := tail[donor.ID]
			after := max(before-old, cost)
			gain := before - after
			if gain > action.Gain && gain >= p.Elastic.MinGain.Seconds() && 100*gain >= float64(p.Elastic.MinPercent)*old {
				pick = i
				action = Balance{Action: "stolen", From: donor.ID, Before: before, After: after, Gain: gain, Transfer: transfer}
			}
		}
	}
	pool := []Worker{me}
	if pick < 0 {
		if open < 0 {
			return result, nil
		}
		pick = open
		pool = fleet
		action.Action = "initial"
		if donor := pending[pick].Preferred; donor != "" {
			action.Action = "released"
			action.From = donor
		}
	}
	task := pending[pick]
	base.Bytes = task.Bytes
	decision, err := p.Choose(now, base, pool)
	if err != nil || decision.Worker != caller {
		return result, err
	}
	decision.Eligible = idle
	decision.Balance = &action
	action.Transfer = decision.Transfer
	result.TaskID, result.Decision = task.ID, decision
	cost, _ := me.service(task.Bytes)
	if action.Action != "preferred" {
		tail[caller] += cost
	}
	if action.Action == "stolen" {
		old, _ := capable[action.From].service(task.Bytes)
		tail[action.From] -= old
	}
	// Only fill empty hints. Never shuffle a preference between polls.
	// Busy workers keep existing hints, but receive no new ones.
	for i, r := range pending {
		if i == pick || r.Preferred != "" {
			continue
		}
		winner := ""
		finish := math.Inf(1)
		for id, w := range capable {
			if w.Queued >= w.Slots {
				continue
			}
			sec, _ := w.service(r.Bytes)
			end := tail[id] + sec
			if end < finish || end == finish && id < winner {
				winner, finish = id, end
			}
		}
		tail[winner] = finish
		result.Routes = append(result.Routes, Route{r.ID, winner})
	}
	return result, nil
}
