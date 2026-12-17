package sciencejob

import (
	"math"
	"slices"

	"grid.local/grid/internal/projectbundle"
)

type Result struct {
	Adapter   string    `json:"adapter"`
	Approval  string    `json:"approval_sha256"`
	Operation string    `json:"operation"`
	Values    []float64 `json:"values"`
}

func ParseResult(raw []byte) (Result, error) {
	var r Result
	if len(raw) > MaxResult || !decode(raw, &r) || r.Adapter != Name || !projectbundle.ValidDigest(r.Approval) ||
		len(r.Values) == 0 || len(r.Values) > maxDim*maxDim {
		return Result{}, ErrInvalid
	}
	switch r.Operation {
	case "multiply", "integrate", "statistics", "solve", "monte_carlo", "optimize":
		return r, nil
	}
	return Result{}, ErrInvalid
}
func (a *Approval) Verify(raw []byte) (Result, error) {
	r, err := ParseResult(raw)
	if err != nil || !a.Valid() || r.Approval != a.ID() || r.Operation != a.Operation.Kind() || !a.Operation.check(r.Values) {
		return Result{}, ErrInvalid
	}
	return r, nil
}

func closeTo(got, want float64) bool {
	return math.Abs(got-want) <= 1e-9*math.Max(1, math.Abs(want))
}

// Independent bounded checks before publication. Allow for cancellation in
// dot products. Never run an unbounded simulation under a database lock.
func (o Operation) check(v []float64) bool {
	switch {
	case o.Multiply != nil:
		p := o.Multiply
		cols := len(p.Right[0])
		if len(v) != len(p.Left)*cols {
			return false
		}
		for i, row := range p.Left {
			for j := 0; j < cols; j++ {
				var sum, scale float64
				for k, x := range row {
					term := x * p.Right[k][j]
					sum += term
					scale += math.Abs(term)
				}
				if math.Abs(v[i*cols+j]-sum) > 1e-10+2e-14*scale {
					return false
				}
			}
		}
		return true
	case o.Integrate != nil:
		p := o.Integrate
		l, h := p.Bounds[0], p.Bounds[1]
		var want float64
		switch p.Function {
		case "sin":
			want = math.Cos(l) - math.Cos(h)
		case "square":
			want = (h - l) * (l*l + l*h + h*h) / 3
		case "gaussian":
			want = math.Sqrt(math.Pi) * (math.Erf(h) - math.Erf(l)) / 2
		}
		return len(v) == 1 && closeTo(v[0], want)
	case o.Statistics != nil:
		data := slices.Clone(o.Statistics.Values)
		slices.Sort(data)
		n := len(data)
		median := (data[(n-1)/2] + data[n/2]) / 2
		// Compensate for cancellation when the inputs straddle zero.
		var mean, variance, correction float64
		for _, x := range data {
			y := x - correction
			next := mean + y
			correction = (next - mean) - y
			mean = next
		}
		mean /= float64(n)
		for _, x := range data {
			variance += (x - mean) * (x - mean)
		}
		return len(v) == 5 && v[1] >= 0 && closeTo(v[0], mean) && closeTo(v[1], variance/float64(n)) && closeTo(v[2], median) && v[3] == data[0] && v[4] == data[n-1]
	case o.Solve != nil:
		p := o.Solve
		if len(v) != len(p.RHS) {
			return false
		}
		for i, row := range p.Matrix {
			var sum, scale float64
			for j, x := range row {
				sum += x * v[j]
				scale += math.Abs(x * v[j])
			}
			if math.IsInf(scale, 0) || math.Abs(sum-p.RHS[i]) > 1e-10+1e-12*scale {
				return false
			}
		}
		return true
	case o.MonteCarlo != nil:
		samples := float64(o.MonteCarlo.Samples)
		return len(v) == 2 && v[1] >= 0 && v[1] <= samples && math.Trunc(v[1]) == v[1] && v[0] == 4*v[1]/samples
	case o.Optimize != nil:
		p := o.Optimize
		a, b, c := p.Coefficients[0], p.Coefficients[1], p.Coefficients[2]
		x := min(p.Bounds[1], max(p.Bounds[0], -b/(2*a)))
		return len(v) == 2 && v[0] >= p.Bounds[0] && v[0] <= p.Bounds[1] && closeTo(v[0], x) && closeTo(v[1], (a*v[0]+b)*v[0]+c)
	}
	return false
}
