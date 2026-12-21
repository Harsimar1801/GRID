package projectbundle

import (
	"reflect"
	"regexp"
)

const MaxParallelTasks = 16
const MaxTaskValue = 1_000_000_000_000

var taskName = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,23}$`)
var scalarFile = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,23}\.txt$`)

// Parallel binds task parameters, edges and the final aggregate to the approved ZIP.
type Parallel struct {
	Tasks       []Task `json:"tasks"`
	Aggregation string `json:"aggregation"`
}

type Task struct {
	ID        string   `json:"id"`
	Parameter int64    `json:"parameter"`
	Needs     []string `json:"needs,omitempty"`
	Attempts  int32    `json:"max_attempts"`
	Output    string   `json:"output,omitempty"`
}

func (p *Parallel) Valid() bool {
	if p == nil || len(p.Tasks) < 2 || len(p.Tasks) > MaxParallelTasks ||
		(p.Aggregation != "sum" && p.Aggregation != "collect") {
		return false
	}
	pos := make(map[string]int, len(p.Tasks))
	sources := 0
	for i, t := range p.Tasks {
		if _, exists := pos[t.ID]; exists || !taskName.MatchString(t.ID) || t.Parameter < -MaxTaskValue ||
			t.Parameter > MaxTaskValue || t.Attempts < 1 || t.Attempts > 3 ||
			(t.Output != "" && t.Output != "stdout" && !scalarFile.MatchString(t.Output)) {
			return false
		}
		if len(t.Needs) == 0 {
			if i != sources {
				return false
			}
			sources++
		}
		last := -1
		for _, n := range t.Needs {
			j, exists := pos[n]
			if !exists || j <= last {
				return false
			}
			last = j
		}
		pos[t.ID] = i
	}
	return sources >= 2
}

func (p *Parallel) Matches(other *Parallel) bool { return reflect.DeepEqual(p, other) }

// Predecessors returns the ordinals in manifest order. The implicit last
// task collects precisely the terminal tasks of the declared graph.
func (p *Parallel) Predecessors(index int) []int {
	ordinals := make(map[string]int, len(p.Tasks))
	for i, t := range p.Tasks {
		ordinals[t.ID] = i
	}
	parents := []int{}
	if index < len(p.Tasks) {
		for _, id := range p.Tasks[index].Needs {
			parents = append(parents, ordinals[id])
		}
		return parents
	}
	used := make([]bool, len(p.Tasks))
	for _, t := range p.Tasks {
		for _, id := range t.Needs {
			used[ordinals[id]] = true
		}
	}
	for i, hasChild := range used {
		if !hasChild {
			parents = append(parents, i)
		}
	}
	return parents
}
