// Package sciencejob defines the single-worker scientific adapter. The
// complete, bounded numerical input is part of the owner's local approval.
package sciencejob

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"regexp"

	"grid.local/grid/internal/projectbundle"
	"grid.local/grid/internal/runtimeprofile"
)

const (
	Name      = "grid.scientific.v1"
	InputKind = "scientific-config"
	MaxResult = 32768
	maxConfig = 8192
	maxDim    = 32
)

var ErrInvalid = errors.New("invalid scientific approval or numerical result")
var runtimeVersion = regexp.MustCompile(`^[0-9]+[.][0-9]+[.][0-9]+[+]scipy[0-9]+[.][0-9]+[.][0-9]+$`)
var workerID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)

func (a *Approval) Allows(id string) bool { return a != nil && a.Placement.Includes(a.Worker, id) }

type Approval struct {
	runtimeprofile.Placement
	Worker    string    `json:"worker"`
	Image     string    `json:"image_id"`
	Version   string    `json:"runtime_version"`
	CPU       int       `json:"cpu_percent"`
	RAM       int       `json:"ram_mib"`
	Seconds   int       `json:"timeout_seconds"`
	Operation Operation `json:"operation"`
	Device    string    `json:"device,omitempty"`
	Parallel  *Parallel `json:"parallel,omitempty"`
	offset    uint64
}

// Exactly one variant is allowed. No expression language or user code.
type Operation struct {
	Multiply   *Multiply   `json:"multiply,omitempty"`
	Integrate  *Integrate  `json:"integrate,omitempty"`
	Statistics *Statistics `json:"statistics,omitempty"`
	Solve      *Solve      `json:"solve,omitempty"`
	MonteCarlo *MonteCarlo `json:"monte_carlo,omitempty"`
	Optimize   *Optimize   `json:"optimize,omitempty"`
}
type Multiply struct {
	Left  [][]float64 `json:"left"`
	Right [][]float64 `json:"right"`
}
type Integrate struct {
	Function string    `json:"function"`
	Bounds   []float64 `json:"bounds"`
}
type Statistics struct {
	Values []float64 `json:"values"`
}
type Solve struct {
	Matrix [][]float64 `json:"matrix"`
	RHS    []float64   `json:"rhs"`
}
type MonteCarlo struct {
	Samples int     `json:"samples"`
	Seed    *uint32 `json:"seed"`
}
type Optimize struct {
	Coefficients []float64 `json:"coefficients"`
	Bounds       []float64 `json:"bounds"`
}

func vector(v []float64, n int) bool {
	if len(v) != n || n == 0 {
		return false
	}
	for _, x := range v {
		if !(math.Abs(x) <= 1e6) {
			return false
		}
	}
	return true
}
func matrix(m [][]float64) bool {
	if len(m) == 0 || len(m) > maxDim || len(m[0]) > maxDim {
		return false
	}
	for _, row := range m {
		if !vector(row, len(m[0])) {
			return false
		}
	}
	return true
}
func interval(v []float64) bool {
	return vector(v, 2) && -100 <= v[0] && v[0] < v[1] && v[1] <= 100
}
func (o Operation) Kind() string {
	count := 0
	for _, present := range []bool{o.Multiply != nil, o.Integrate != nil, o.Statistics != nil, o.Solve != nil, o.MonteCarlo != nil, o.Optimize != nil} {
		if present {
			count++
		}
	}
	if count != 1 {
		return ""
	}
	if p := o.Multiply; p != nil && matrix(p.Left) && matrix(p.Right) && len(p.Left[0]) == len(p.Right) {
		return "multiply"
	}
	if p := o.Integrate; p != nil && interval(p.Bounds) && (p.Function == "sin" || p.Function == "square" || p.Function == "gaussian") {
		return "integrate"
	}
	if p := o.Statistics; p != nil && len(p.Values) <= 1024 && vector(p.Values, len(p.Values)) {
		return "statistics"
	}
	if p := o.Solve; p != nil && matrix(p.Matrix) && len(p.Matrix) == len(p.Matrix[0]) && vector(p.RHS, len(p.Matrix)) {
		return "solve"
	}
	if p := o.MonteCarlo; p != nil && p.Seed != nil && p.Samples >= 1 && p.Samples <= 10_000_000 {
		return "monte_carlo"
	}
	if p := o.Optimize; p != nil && interval(p.Bounds) && vector(p.Coefficients, 3) && p.Coefficients[0] >= 1e-6 {
		return "optimize"
	}
	return ""
}

func (a *Approval) Valid() bool {
	if a == nil || !a.Placement.ValidFor(a.Worker) {
		return false
	}
	return a != nil && workerID.MatchString(a.Worker) && runtimeprofile.ValidImageID(a.Image) && runtimeprofile.ValidVersion(a.Version) && runtimeVersion.MatchString(a.Version) &&
		(a.CPU == 10 || a.CPU == 50 || a.CPU == 100) && a.RAM >= 512 && a.RAM <= 4096 && a.RAM&(a.RAM-1) == 0 &&
		a.Seconds > 0 && a.Seconds <= 300 && a.Operation.Kind() != "" && (a.Device == "" || a.Device == "cpu" || a.Device == "cuda" && a.Operation.Multiply != nil) && (a.Parallel == nil || a.Shards() > 0) && len(a.Bytes()) <= maxConfig
}
func (a *Approval) Bytes() []byte { b, _ := json.Marshal(a); return b }
func (a *Approval) ID() string {
	if !a.Valid() {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(append([]byte("GRID scientific v1\x00"), append(a.Bytes(), a.offsetIdentity()...)...)))
}
func decode(raw []byte, v any) bool {
	// Go's JSON decoder silently converts null array elements to zero.
	if !projectbundle.UniqueJSONFields(raw) {
		return false
	}
	tokens := json.NewDecoder(bytes.NewReader(raw))
	for {
		t, err := tokens.Token()
		if err == io.EOF {
			break
		}
		if err != nil || t == nil {
			return false
		}
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	return d.Decode(v) == nil && d.Decode(new(any)) == io.EOF
}
func Parse(raw []byte) (*Approval, error) {
	var a Approval
	if len(raw) > maxConfig || !decode(raw, &a) || !a.Valid() {
		return nil, ErrInvalid
	}
	return &a, nil
}
func Load(path string) (*Approval, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, ErrInvalid
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil, ErrInvalid
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxConfig+1))
	if err != nil {
		return nil, ErrInvalid
	}
	return Parse(raw)
}
