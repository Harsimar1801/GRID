package sciencejob

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
)

func testApproval(o Operation) *Approval {
	return &Approval{Worker: "owner", Image: "sha256:" + strings.Repeat("a", 64), Version: "2.3.5+scipy1.16.3", CPU: 50, RAM: 512, Seconds: 30, Operation: o}
}

func TestScientificApproval(t *testing.T) {
	seed := uint32(0)
	a := testApproval(Operation{MonteCarlo: &MonteCarlo{Samples: 1000, Seed: &seed}})
	first := a.ID()
	if p, err := Parse(a.Bytes()); err != nil || first == "" || p.ID() != first {
		t.Fatal(err)
	}
	seed++
	if a.ID() == first {
		t.Fatal("seed is not bound")
	}
	for _, op := range []string{
		`{}`, `{"statistics":{"values":[]}}`, `{"statistics":{"values":[null]}}`, `{"statistics":{"values":[1e400]}}`,
		`{"multiply":{"left":[[1],[1,2]],"right":[[2]]}}`, `{"multiply":{"left":[[1]],"right":[[2],[3]]}}`,
		`{"integrate":{"function":"eval","bounds":[0,1]}}`, `{"integrate":{"function":"sin","bounds":[1,0]}}`,
		`{"solve":{"matrix":[[1,2]],"rhs":[1]}}`, `{"monte_carlo":{"samples":12}}`, `{"monte_carlo":{"samples":10000001,"seed":0}}`,
		`{"monte_carlo":{"seed":1,"samples":10,"SEED":2}}`, `{"monte_carlo":{"samples":100,"seed":1,"threads":2}}`,
		`{"statistics":{"values":[1]},"monte_carlo":{"samples":1,"seed":1}}`,
		`{"optimize":{"bounds":[0,1],"coefficients":[-1,1,2]}}`,
	} {
		old, _ := json.Marshal(a.Operation)
		if _, err := Parse([]byte(strings.Replace(string(a.Bytes()), string(old), op, 1))); err == nil {
			t.Error("accepted", op)
		}
	}
	for _, mutate := range []func(*Approval){
		func(a *Approval) { a.Version = "2.3.5" }, func(a *Approval) { a.Image = "tag" }, func(a *Approval) { a.RAM = 128 },
		func(a *Approval) { a.CPU = 101 }, func(a *Approval) { a.Seconds = 0 }, func(a *Approval) { a.Seconds = 301 },
		func(a *Approval) { a.Operation = Operation{Statistics: &Statistics{Values: []float64{math.NaN()}}} },
		func(a *Approval) { a.Operation = Operation{Statistics: &Statistics{Values: make([]float64, 1025)}} },
	} {
		other := *a
		mutate(&other)
		if other.Valid() {
			t.Error("invalid policy accepted")
		}
	}
}

func TestScientificReferenceChecks(t *testing.T) {
	seed := uint32(1)
	for _, tc := range []struct {
		op   Operation
		want []float64
	}{
		{Operation{Multiply: &Multiply{[][]float64{{1, 2}}, [][]float64{{3}, {4}}}}, []float64{11}},
		{Operation{Integrate: &Integrate{"gaussian", []float64{-1, 1}}}, []float64{1.493648265624854}},
		{Operation{Integrate: &Integrate{"square", []float64{-1, 2}}}, []float64{3}},
		{Operation{Solve: &Solve{[][]float64{{2}}, []float64{1}}}, []float64{0.5}},
		{Operation{Statistics: &Statistics{[]float64{-3, 1, 2}}}, []float64{0, 14.0 / 3, 1, -3, 2}},
		{Operation{MonteCarlo: &MonteCarlo{8, &seed}}, []float64{3, 6}},
		{Operation{Optimize: &Optimize{[]float64{1, -8, 5}, []float64{0, 2}}}, []float64{2, -7}},
	} {
		a := testApproval(tc.op)
		r := Result{Name, a.ID(), tc.op.Kind(), tc.want}
		raw, _ := json.Marshal(r)
		if _, err := a.Verify(raw); err != nil {
			t.Fatal(r.Operation, err)
		}
		for _, bad := range [][]float64{nil, append(tc.want, 0), slicesWithChangedValue(tc.want)} {
			r.Values = bad
			data, _ := json.Marshal(r)
			if _, err := a.Verify(data); err == nil {
				t.Error("accepted", r)
			}
		}
		a.Seconds++
		if _, err := a.Verify(raw); err == nil {
			t.Error("foreign receipt")
		}
	}
}

func slicesWithChangedValue(v []float64) []float64 {
	out := append([]float64(nil), v...)
	out[0]++
	return out
}
