package application

import (
	"bytes"
	"encoding/json"
	"math/big"
	"slices"
	"strings"

	"grid.local/grid/internal/partition"
	"grid.local/grid/internal/workload"
	"grid.local/grid/internal/workload/predefined"
)

const SumKind = "grid.sum.v1"

// Sum reduces a CSV value column through a deterministic tree. Odd nodes
// carry forward without duplicating a row or scheduling a unary join.
type Sum struct {
	FanIn        int
	JoinAttempts int32
}

func (s Sum) Operation() predefined.Config {
	return predefined.Config{Kind: "csv.aggregate", Column: "value"}
}
func (s Sum) Decompose(sources int, attempts int32) Plan {
	if sources < 1 || sources > predefined.MaxPartitions || s.FanIn < 2 || s.FanIn > 16 {
		return Plan{}
	}
	p := Plan{Kind: SumKind}
	level := make([]int32, sources)
	for i := range level {
		level[i] = int32(i)
		p.Nodes = append(p.Nodes, Node{[]int32{}, attempts})
	}
	limit := s.JoinAttempts
	if limit == 0 {
		limit = attempts
	}
	for len(level) > 1 {
		var next []int32
		for len(level) > 0 {
			n := min(len(level), s.FanIn)
			if n == 1 {
				next = append(next, level[0])
				break
			}
			next = append(next, int32(len(p.Nodes)))
			p.Nodes = append(p.Nodes, Node{level[:n], limit})
			level = level[n:]
		}
		// A carried source can precede the new joins in ordinal order.
		slices.Sort(next)
		level = next
	}
	return p
}

// No floating point or rounding at intermediate boundaries. The dataset
// adapter admits decimal fields up to 64 bytes. Reject unrepresentable sums.
func Total(raw []byte) (string, error) {
	r, err := predefined.ParseResult(raw)
	var s predefined.Summary
	if err != nil || r.Kind != "csv.aggregate" || json.Unmarshal(r.Data, &s) != nil ||
		s.Count != r.Metrics.RecordsIn || s.Count < 1 || len(s.Sum) > 512 || strings.ContainsAny(s.Sum, "eEpP") {
		return "", workload.ErrInvalid
	}
	v, ok := new(big.Rat).SetString(s.Sum)
	if !ok || v.RatString() != s.Sum {
		return "", workload.ErrInvalid
	}
	digits, exact := v.FloatPrec()
	if !exact || digits > 64 {
		return "", workload.ErrInvalid
	}
	str := v.FloatString(digits)
	if len(str) > 64 {
		return "", workload.ErrInvalid
	}
	return str, nil
}
func (Sum) Join(receipts [][]byte) (Input, error) {
	if len(receipts) < 2 || len(receipts) > 16 {
		return Input{}, workload.ErrInvalid
	}
	var data bytes.Buffer
	data.WriteString("value\n")
	total := new(big.Rat)
	for _, raw := range receipts {
		s, err := Total(raw)
		if err != nil {
			return Input{}, err
		}
		data.WriteString(s + "\n")
		v, _ := new(big.Rat).SetString(s)
		total.Add(total, v)
	}
	digits, _ := total.FloatPrec()
	return Input{Part: partition.Part{Records: int64(len(receipts))}, Content: data.Bytes(), Expected: total.FloatString(digits)}, nil
}
