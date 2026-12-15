package predefined

import (
	"context"
	"encoding/json"
	"io"
	"math/big"
	"regexp"
	"strings"
	"time"

	"grid.local/grid/internal/workload"
)

type Metrics struct {
	InputBytes    int64 `json:"input_bytes"`
	RecordsIn     int64 `json:"records_in"`
	RecordsOut    int64 `json:"records_out"`
	OutputBytes   int   `json:"output_bytes"`
	ElapsedMicros int64 `json:"elapsed_micros"`
}
type Result struct {
	Kind    string          `json:"kind"`
	Scope   string          `json:"scope"`
	Metrics Metrics         `json:"metrics"`
	Data    json.RawMessage `json:"data"`
}

type countingReader struct {
	ctx context.Context
	in  io.Reader
	n   int64
}

func (r *countingReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := r.in.Read(p)
	r.n += int64(n)
	return n, err
}

func Run(ctx context.Context, c Config, input io.Reader) ([]byte, error) {
	if err := c.Validate(); err != nil {
		return nil, err
	}
	start := time.Now()
	r := &countingReader{ctx: ctx, in: input}
	var data any
	var in, out int64
	var err error
	switch c.Format() {
	case "csv":
		data, in, out, err = runCSV(c, r)
	case "jsonl":
		data, in, out, err = runJSON(c, r)
	case "text":
		data, in, out, err = runText(c, r)
	case "images":
		data, err = runImage(c, r)
		in, out = 1, 1
	default:
		err = workload.ErrInvalid
	}
	if err != nil {
		return nil, err
	}
	return encode(c, "partition", Metrics{InputBytes: r.n, RecordsIn: in, RecordsOut: out, ElapsedMicros: time.Since(start).Microseconds()}, data, MaxResult)
}

func encode(c Config, scope string, m Metrics, data any, limit int) ([]byte, error) {
	raw, err := json.Marshal(data)
	if err != nil || len(raw) > limit {
		return nil, workload.ErrInvalid
	}
	m.OutputBytes = len(raw)
	result, err := json.Marshal(Result{c.Kind, scope, m, raw})
	if err != nil || len(result) > limit {
		return nil, workload.ErrInvalid
	}
	return result, nil
}

func ParseResult(data []byte) (Result, error) {
	var r Result
	if len(data) > MaxResult || strict(data, &r) != nil || r.Scope != "partition" ||
		r.Metrics.OutputBytes != len(r.Data) || r.Metrics.InputBytes < 0 || r.Metrics.InputBytes > 256<<20 ||
		r.Metrics.RecordsIn < 0 || r.Metrics.RecordsIn > 256<<20 || r.Metrics.RecordsOut < 0 ||
		r.Metrics.RecordsOut > 256<<20 || r.Metrics.ElapsedMicros < 0 || r.Metrics.ElapsedMicros > 3600_000_000 || len(r.Data) == 0 {
		return r, workload.ErrInvalid
	}
	return r, nil
}

var decimal = regexp.MustCompile(`^[+-]?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)(?:[eE][+-]?[0-9]{1,2})?$`)

func number(s string) (*big.Rat, bool) {
	if len(s) > 64 || !decimal.MatchString(s) {
		return nil, false
	}
	n, ok := new(big.Rat).SetString(s)
	return n, ok
}

func match(p Predicate, s string) bool {
	switch p.Compare {
	case "eq":
		return s == p.Value
	case "ne":
		return s != p.Value
	case "contains":
		return strings.Contains(s, p.Value)
	default:
		actual, ok := number(s)
		if !ok {
			return false
		}
		want, _ := number(p.Value)
		return p.Compare == "gt" && actual.Cmp(want) > 0 || p.Compare == "lt" && actual.Cmp(want) < 0
	}
}
