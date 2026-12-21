// Package application plans bounded, controller-defined application graphs.
// Clients never supply edges, worker instructions, or artifact locations.
package application

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"

	"grid.local/grid/internal/partition"
	"grid.local/grid/internal/workload"
	"grid.local/grid/internal/workload/predefined"
)

type Request struct {
	Kind         string `json:"kind"`
	FanIn        int    `json:"fan_in"`
	JoinAttempts int32  `json:"join_attempts"`
}

func (r Request) Resolve() (Decomposer, error) {
	if r.Kind != SumKind {
		return nil, workload.ErrUnsupported
	}
	if r.FanIn == 0 {
		r.FanIn = 2
	}
	if r.FanIn < 2 || r.FanIn > 16 || r.JoinAttempts < 0 || r.JoinAttempts > 10 {
		return nil, workload.ErrInvalid
	}
	return Sum{FanIn: r.FanIn, JoinAttempts: r.JoinAttempts}, nil
}

type Node struct {
	Parents  []int32 `json:"parents"`
	Attempts int32   `json:"attempts"`
}
type Plan struct {
	Kind    string
	Nodes   []Node
	Profile string `json:"profile,omitempty"`
}

// Decomposer implementations are compiled in. Join receives verified
// predecessor receipts in the order declared by Decompose.
type Decomposer interface {
	Decompose(sources int, attempts int32) Plan
	Operation() predefined.Config
	Join(receipts [][]byte) (Input, error)
}

// Validate requires topological order, a nonempty source prefix and one
// reachable sink. Earlier-only edges exclude cycles without recursion.
func (p Plan) Validate(sources int, budget int32) error {
	if p.Kind == "" || sources < 1 || sources > len(p.Nodes) || len(p.Nodes) > predefined.MaxPartitions || budget > 10 {
		return workload.ErrInvalid
	}
	used := make([]bool, len(p.Nodes))
	for i, n := range p.Nodes {
		if (i < sources) != (len(n.Parents) == 0) || n.Parents == nil || len(n.Parents) > 16 || n.Attempts < 1 || n.Attempts > budget {
			return workload.ErrInvalid
		}
		for k, d := range n.Parents {
			if d < 0 || int(d) >= i || (k > 0 && d <= n.Parents[k-1]) {
				return workload.ErrInvalid
			}
			used[d] = true
		}
	}
	for _, seen := range used[:len(used)-1] {
		if !seen {
			return workload.ErrInvalid
		}
	}
	return nil
}

// Extend assigns stable, job-local keys to joins. Exact sizes and hashes
// become known when every dependency has committed.
func (p Plan) Extend(m partition.Manifest) partition.Manifest {
	parts := append([]partition.Part(nil), m.Parts...)
	for i := len(parts); i < len(p.Nodes); i++ {
		key := sha256.Sum256([]byte(fmt.Sprintf("%s/%s/%d", p.Kind, m.DatasetID, i)))
		parts = append(parts, partition.Part{ID: fmt.Sprintf("%x", key), Records: int64(len(p.Nodes[i].Parents))})
	}
	m.Parts = parts
	return m
}

type Input struct {
	partition.Part
	Content  []byte `json:"content"`
	Expected string `json:"expected"`
}

func (in Input) Seal(id string) ([]byte, error) {
	in.ID = id
	in.Size = int64(len(in.Content))
	in.SHA256 = fmt.Sprintf("%x", sha256.Sum256(in.Content))
	return json.Marshal(in)
}

func (in Input) Valid(key string) bool {
	return in.ID == key && len(in.Content) > 0 && len(in.Content) <= 2048 && int64(len(in.Content)) == in.Size &&
		fmt.Sprintf("%x", sha256.Sum256(in.Content)) == in.SHA256
}
