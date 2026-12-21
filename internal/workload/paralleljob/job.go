// Package paralleljob projects bounded scalar data out of approved runtime receipts.
package paralleljob

import (
	"encoding/json"
	"strconv"
	"strings"

	"grid.local/grid/internal/projectbundle"
	"grid.local/grid/internal/workload/javajob"
	"grid.local/grid/internal/workload/nativejob"
	"grid.local/grid/internal/workload/pythonjob"
)

const GraphKind = "grid.project-parallel.v1"

type Invocation struct {
	Plan        *projectbundle.Parallel
	ID, Package string
	CPU, RAM    int
}

func Parse(adapter string, raw []byte) (Invocation, error) {
	switch adapter {
	case pythonjob.Name:
		if a, err := pythonjob.Parse(raw); err == nil && a.Parallel.Valid() {
			return Invocation{a.Parallel, a.ID(), a.Package, a.CPU, a.RAM}, nil
		}
	case javajob.Name:
		if a, err := javajob.Parse(raw); err == nil && a.Parallel.Valid() {
			return Invocation{a.Parallel, a.ID(), a.Package, a.CPU, a.RAM}, nil
		}
	case nativejob.C, nativejob.CPP:
		if a, err := nativejob.Parse(raw); err == nil && a.Adapter == adapter && a.Parallel.Valid() {
			return Invocation{a.Parallel, a.ID(), a.Package, a.CPU, a.RAM}, nil
		}
	}
	return Invocation{}, projectbundle.ErrInvalid
}

func Value(adapter string, raw []byte, output string) (int64, error) {
	stdout := output == "" || output == "stdout"
	var out []byte
	switch adapter {
	case pythonjob.Name:
		if a, err := pythonjob.ParseResult(raw); err == nil && a.Exit == 0 {
			if stdout {
				out = a.Stdout
			} else {
				for _, file := range a.Artifacts {
					if file.Name == output {
						out = file.Data
						break
					}
				}
			}
		}
	case javajob.Name, nativejob.C, nativejob.CPP:
		parse := nativejob.ParseResult
		if adapter == javajob.Name {
			parse = javajob.ParseResult
		}
		if a, err := parse(raw); err == nil && a.Adapter == adapter && a.Run != nil && *a.Run.Exit == 0 {
			if stdout {
				out = a.Run.Stdout
			} else {
				for _, file := range a.Artifacts {
					if file.Name == output {
						out = file.Data
						break
					}
				}
			}
		}
	}
	s := strings.TrimSpace(string(out))
	value, err := strconv.ParseInt(s, 10, 64)
	if len(s) > 14 || err != nil || value < -projectbundle.MaxTaskValue || value > projectbundle.MaxTaskValue {
		return 0, projectbundle.ErrInvalid
	}
	return value, nil
}

type Result struct {
	Aggregation string  `json:"aggregation"`
	Values      []int64 `json:"values,omitempty"`
	Sum         *int64  `json:"sum,omitempty"`
}

// Project verifies a committed receipt and emits a canonical signed decimal.
func Project(p *projectbundle.Parallel, index int, adapter string, raw []byte) ([]byte, error) {
	if !p.Valid() || index < 0 || index >= len(p.Tasks) {
		return nil, projectbundle.ErrInvalid
	}
	v, err := Value(adapter, raw, p.Tasks[index].Output)
	if err != nil {
		return nil, err
	}
	return strconv.AppendInt(nil, v, 10), nil
}

func scalar(raw []byte) (int64, error) {
	if len(raw) > 14 {
		return 0, projectbundle.ErrInvalid
	}
	v, err := strconv.ParseInt(string(raw), 10, 64)
	if err != nil || v < -projectbundle.MaxTaskValue || v > projectbundle.MaxTaskValue || strconv.FormatInt(v, 10) != string(raw) {
		return 0, projectbundle.ErrInvalid
	}
	return v, nil
}

func Gather(p *projectbundle.Parallel, index int, adapter string, read func(int) ([]byte, error)) ([]int64, error) {
	return gather(p, index, read, func(i int, b []byte) (int64, error) { return Value(adapter, b, p.Tasks[i].Output) })
}

func GatherScalars(p *projectbundle.Parallel, index int, read func(int) ([]byte, error)) ([]int64, error) {
	return gather(p, index, read, func(_ int, b []byte) (int64, error) { return scalar(b) })
}

func gather(p *projectbundle.Parallel, index int, read func(int) ([]byte, error), decode func(int, []byte) (int64, error)) ([]int64, error) {
	if !p.Valid() || index < 0 || index > len(p.Tasks) {
		return nil, projectbundle.ErrInvalid
	}
	values := []int64{}
	for _, source := range p.Predecessors(index) {
		raw, err := read(source)
		if err != nil {
			return nil, err
		}
		value, err := decode(source, raw)
		if err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	return values, nil
}

func (r Result) Bytes() []byte { b, _ := json.Marshal(r); return b }

func Aggregate(p *projectbundle.Parallel, adapter string, read func(int) ([]byte, error)) ([]byte, error) {
	values, err := Gather(p, len(p.Tasks), adapter, read)
	if err != nil {
		return nil, err
	}
	return Reduce(p, values)
}

func Reduce(p *projectbundle.Parallel, values []int64) ([]byte, error) {
	if !p.Valid() || len(values) != len(p.Predecessors(len(p.Tasks))) {
		return nil, projectbundle.ErrInvalid
	}
	for _, v := range values {
		if v < -projectbundle.MaxTaskValue || v > projectbundle.MaxTaskValue {
			return nil, projectbundle.ErrInvalid
		}
	}
	result := Result{Aggregation: p.Aggregation}
	if p.Aggregation == "collect" {
		result.Values = values
	} else {
		var sum int64
		for _, v := range values {
			sum += v
		}
		result.Sum = &sum
	}
	return result.Bytes(), nil
}

func ParseResult(raw []byte) (Result, bool) {
	var r Result
	if len(raw) > 512 || !projectbundle.UniqueJSONFields(raw) || json.Unmarshal(raw, &r) != nil || string(raw) != string(r.Bytes()) {
		return r, false
	}
	if r.Aggregation == "sum" && r.Sum != nil && len(r.Values) == 0 {
		return r, *r.Sum >= -16*projectbundle.MaxTaskValue && *r.Sum <= 16*projectbundle.MaxTaskValue
	}
	if r.Aggregation != "collect" || r.Sum != nil || len(r.Values) < 1 || len(r.Values) > projectbundle.MaxParallelTasks {
		return r, false
	}
	for _, v := range r.Values {
		if v < -projectbundle.MaxTaskValue || v > projectbundle.MaxTaskValue {
			return r, false
		}
	}
	return r, true
}
