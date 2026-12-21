package sciencejob

import (
	"encoding/json"
	"fmt"
)

const GraphKind = "grid.science-shards.v1"

// Parallel partitions a computation into bounded, deterministic tasks.
type Parallel struct {
	Rows        int       `json:"row_blocks,omitempty"`
	Columns     int       `json:"column_blocks,omitempty"`
	Replicas    int       `json:"replicas,omitempty"`
	UpperBounds []float64 `json:"upper_bounds,omitempty"`
}

func (a *Approval) Shards() int {
	if a == nil || a.Parallel == nil {
		return 0
	}
	p := a.Parallel
	switch a.Operation.Kind() {
	case "multiply":
		m := a.Operation.Multiply
		if p.Rows > 0 && p.Rows <= len(m.Left) && p.Columns > 0 && p.Columns <= len(m.Right[0]) &&
			p.Rows*p.Columns >= 2 && p.Rows*p.Columns <= 16 && p.Replicas == 0 && len(p.UpperBounds) == 0 {
			return p.Rows * p.Columns
		}
	case "monte_carlo":
		if p.Replicas >= 2 && p.Replicas <= 16 && p.Replicas <= a.Operation.MonteCarlo.Samples &&
			p.Rows == 0 && p.Columns == 0 && len(p.UpperBounds) == 0 {
			return p.Replicas
		}
	case "integrate":
		if len(p.UpperBounds) < 2 || len(p.UpperBounds) > 16 || p.Rows != 0 || p.Columns != 0 || p.Replicas != 0 {
			return 0
		}
		seen := map[float64]bool{}
		for _, hi := range p.UpperBounds {
			if !interval([]float64{a.Operation.Integrate.Bounds[0], hi}) || seen[hi] {
				return 0
			}
			seen[hi] = true
		}
		return len(p.UpperBounds)
	}
	return 0
}

func (a *Approval) block(index int) (r0, r1, c0, c1 int) {
	p, m := a.Parallel, a.Operation.Multiply
	i, j := index/p.Columns, index%p.Columns
	return i * len(m.Left) / p.Rows, (i + 1) * len(m.Left) / p.Rows,
		j * len(m.Right[0]) / p.Columns, (j + 1) * len(m.Right[0]) / p.Columns
}

func (a *Approval) Shard(index int) (*Approval, error) {
	count := a.Shards()
	if !a.Valid() || index < 0 || index >= count {
		return nil, ErrInvalid
	}
	b := *a
	b.Parallel = nil
	switch a.Operation.Kind() {
	case "multiply":
		r0, r1, c0, c1 := a.block(index)
		m := a.Operation.Multiply
		right := make([][]float64, len(m.Right))
		for i, row := range m.Right {
			right[i] = row[c0:c1]
		}
		b.Operation = Operation{Multiply: &Multiply{Left: m.Left[r0:r1], Right: right}}
	case "monte_carlo":
		m := a.Operation.MonteCarlo
		start, end := index*m.Samples/count, (index+1)*m.Samples/count
		b.offset = uint64(start)
		b.Operation = Operation{MonteCarlo: &MonteCarlo{Samples: end - start, Seed: m.Seed}}
	case "integrate":
		b.Operation = Operation{Integrate: &Integrate{Function: a.Operation.Integrate.Function,
			Bounds: []float64{a.Operation.Integrate.Bounds[0], a.Parallel.UpperBounds[index]}}}
	}
	return &b, nil
}

func (a *Approval) Offset() uint64 { return a.offset }

func (a *Approval) Aggregate(read func(int) ([]byte, error)) ([]byte, error) {
	count := a.Shards()
	if !a.Valid() || count == 0 {
		return nil, ErrInvalid
	}
	var values []float64
	var hits float64
	if m := a.Operation.Multiply; m != nil {
		values = make([]float64, len(m.Left)*len(m.Right[0]))
	}
	for i := range count {
		child, err := a.Shard(i)
		if err != nil {
			return nil, err
		}
		raw, err := read(i)
		if err != nil {
			return nil, err
		}
		result, err := child.Verify(raw)
		if err != nil {
			return nil, err
		}
		switch a.Operation.Kind() {
		case "multiply":
			r0, r1, c0, c1 := a.block(i)
			cols := len(a.Operation.Multiply.Right[0])
			for row := r0; row < r1; row++ {
				start := (row - r0) * (c1 - c0)
				copy(values[row*cols+c0:row*cols+c1], result.Values[start:start+c1-c0])
			}
		case "monte_carlo":
			hits += result.Values[1]
		case "integrate":
			values = append(values, result.Values[0])
		}
	}
	if m := a.Operation.MonteCarlo; m != nil {
		values = []float64{4 * hits / float64(m.Samples), hits}
	}
	return json.Marshal(Result{Adapter: Name, Approval: a.ID(), Operation: a.Operation.Kind(), Values: values})
}

func (a *Approval) offsetIdentity() string {
	if a.offset == 0 {
		return ""
	}
	return fmt.Sprintf("\x00offset=%d", a.offset)
}
