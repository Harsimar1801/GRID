package eta

import (
	"cmp"
	"container/heap"
	"math"
	"slices"
)

// One heap per capability class, ordered by the database queue rank.
type queue []int

func (q queue) Len() int           { return len(q) }
func (q queue) Less(i, j int) bool { return q[i] < q[j] }
func (q queue) Swap(i, j int)      { q[i], q[j] = q[j], q[i] }
func (q *queue) Push(x any)        { *q = append(*q, x.(int)) }
func (q *queue) Pop() any          { a := *q; v := a[len(a)-1]; *q = a[:len(a)-1]; return v }

type slot struct {
	worker    int
	free      float64
	uncertain bool
}
type work struct {
	job   int
	task  Task
	class int
}

type requirements struct {
	class, cpu, ram int
	project         string
}

func (w Worker) accepts(r requirements) bool {
	class := r.class
	return (r.project == "" || r.project == w.ProjectSHA256) && !w.Unavailable && !w.Stale && !w.Overloaded && w.CPU >= max(.1, float64(r.cpu)/100) && w.RAM >= r.ram && (class == 0 || w.Managed) && (class < 2 || w.Batches)
}

// Predict runs a discrete-event simulation. Existing work occupies its
// owner's slots before queued and delayed work compete for free capacity.
func (s Snapshot) Predict() []Estimate {
	owners := map[string]int{}
	var slots []slot
	first := make([]int, len(s.Workers))
	for i, w := range s.Workers {
		owners[w.ID] = i
		first[i] = len(slots)
		for range w.Slots {
			slots = append(slots, slot{worker: i})
		}
	}
	fs := make([]forecast, len(s.Jobs))
	var tasks []work
	var classes []requirements
	for i, j := range s.Jobs {
		f := &fs[i]
		end := s.Now
		if j.State != "running" && j.State != "queued" {
			end = j.Updated
		}
		f.Estimate = Estimate{JobID: j.ID, At: s.Now, State: j.State, Elapsed: max(0, end.Sub(j.Created).Seconds())}
		class := 0
		if j.Managed {
			class = 1
		}
		if j.Batched {
			class = 2
		}
		r := requirements{class, j.MinCPU, j.MinRAM, j.ProjectSHA256}
		class = slices.Index(classes, r)
		if class < 0 {
			class = len(classes)
			classes = append(classes, r)
		}
		for _, w := range s.Workers {
			if w.accepts(r) {
				f.EligibleSlots += w.Slots
			}
		}
		for _, t := range j.Tasks {
			if t.Sealed {
				f.tail = max(f.tail, 1)
				continue
			}
			f.RemainingBytes += int64(max(0, t.Bytes-t.Offset))
			f.CheckpointBytes += int64(t.Offset)
			if t.Owner != "" {
				f.Active++
				wi, ok := owners[t.Owner]
				if ok && !s.Workers[wi].Unavailable && t.Lease > 0 {
					w := s.Workers[wi]
					c := s.service(w, j, t)
					if c.seconds > t.Lease {
						c.uncertain = true
					}
					f.include(c.seconds, c)
					if w.Slots > 0 {
						k := first[wi]
						for n := k + 1; n < first[wi]+w.Slots; n++ {
							if slots[n].free < slots[k].free {
								k = n
							}
						}
						slots[k].free += c.seconds
						slots[k].uncertain = c.uncertain || c.samples < 3
					}
					if t.Retry {
						f.Recovering++
					}
					continue
				}
				if t.Exhausted {
					f.blocked = "retry_budget_at_risk"
					continue
				}
				// A suspected disconnect does not release ownership. Model a
				// reassignment only after expiry, mean sweep wait and policy delay.
				t.Ready = max(0, t.Lease) + 1 + t.Backoff
				t.Owner, t.Elapsed, t.Transferred, t.Retry = "", 0, false, true
			} else {
				f.Pending++
			}
			if t.Retry {
				f.Recovering++
			}
			if f.EligibleSlots == 0 {
				f.blocked = "no_compatible_capacity"
				continue
			}
			tasks = append(tasks, work{i, t, class})
		}
	}
	future := make([]int, len(tasks))
	for i := range tasks {
		future[i] = i
	}
	slices.SortFunc(future, func(a, b int) int { return cmp.Compare(tasks[a].task.Ready, tasks[b].task.Ready) })
	ready := make([]queue, len(classes))
	now := 0.0
	for remaining := len(tasks); remaining > 0; {
		for len(future) > 0 && tasks[future[0]].task.Ready <= now {
			n := future[0]
			future = future[1:]
			heap.Push(&ready[tasks[n].class], n)
		}
		next := math.Inf(1)
		if len(future) > 0 {
			next = tasks[future[0]].task.Ready
		}
		best, chosen := len(tasks), -1
		var duration cost
		for k, v := range slots {
			w := s.Workers[v.worker]
			for class, q := range ready {
				if len(q) == 0 || q[0] > best || !w.accepts(classes[class]) {
					continue
				}
				if v.free > now {
					next = min(next, v.free)
					continue
				}
				task := tasks[q[0]]
				c := s.service(w, s.Jobs[task.job], task.task)
				if q[0] < best || c.seconds < duration.seconds || c.seconds == duration.seconds && w.ID < s.Workers[slots[chosen].worker].ID {
					best, chosen, duration = q[0], k, c
				}
			}
		}
		if chosen < 0 {
			now = next
			continue
		}
		item := tasks[best]
		heap.Pop(&ready[item.class])
		duration.uncertain = duration.uncertain || slots[chosen].uncertain
		slots[chosen].uncertain = duration.uncertain || duration.samples < 3
		slots[chosen].free = now + duration.seconds
		fs[item.job].include(slots[chosen].free, duration)
		remaining--
	}
	out := make([]Estimate, len(fs))
	for i, f := range fs {
		out[i] = f.finish(s.Jobs[i], s)
	}
	return out
}
