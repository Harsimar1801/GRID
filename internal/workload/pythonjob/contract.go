// Package pythonjob defines a single owner-approved Python invocation.
package pythonjob

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"unicode"

	"grid.local/grid/internal/projectbundle"
	"grid.local/grid/internal/runtimeprofile"
)

const Name = "grid.python.v1"
const MaxInput = 8 << 20
const MaxResult = 256 << 10

var ErrInvalid = errors.New("invalid Python invocation or result")

var outputName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)

func (a *Approval) Allows(id string) bool { return a != nil && a.Placement.Includes(a.Worker, id) }

type Approval struct {
	runtimeprofile.Placement
	Worker   string                  `json:"worker"`
	Package  string                  `json:"package_sha256"`
	Image    string                  `json:"image_id"`
	Version  string                  `json:"python_version"`
	Input    string                  `json:"input_sha256"`
	Args     []string                `json:"args"`
	CPU      int                     `json:"cpu_percent"`
	RAM      int                     `json:"ram_mib"`
	Seconds  int                     `json:"timeout_seconds"`
	Parallel *projectbundle.Parallel `json:"parallel,omitempty"`
}

func (a *Approval) Bytes() []byte {
	raw, _ := json.Marshal(a)
	return raw
}
func (a *Approval) ID() string {
	if a == nil {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(append([]byte(Name+"\x00"), a.Bytes()...)))
}

func decode(raw []byte, dst any) bool {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	return d.Decode(dst) == nil && d.Decode(new(any)) == io.EOF
}

func validResources(cpu, ram int) bool {
	return (cpu == 10 || cpu == 50 || cpu == 100) &&
		(ram == 64 || ram == 128 || ram == 256 || ram == 512 || ram == 1024 || ram == 2048 || ram == 4096)
}

func Parse(raw []byte) (*Approval, error) {
	var a Approval
	if len(raw) > 4096 || !projectbundle.UniqueJSONFields(raw) || !decode(raw, &a) || !a.Placement.ValidFor(a.Worker) ||
		!projectbundle.ValidDigest(a.Package) || a.Parallel == nil && !projectbundle.ValidDigest(a.Input) ||
		a.Parallel != nil && (!a.Parallel.Valid() || a.Input != "" || len(a.Args) != 0) ||
		!runtimeprofile.ValidImageID(a.Image) || !runtimeprofile.ValidVersion(a.Version) ||
		!validResources(a.CPU, a.RAM) || a.Seconds < 1 || a.Seconds > 300 || a.Args == nil || len(a.Args) > 16 {
		return nil, ErrInvalid
	}
	for _, arg := range a.Args {
		if len(arg) > 128 {
			return nil, ErrInvalid
		}
		for _, ch := range arg {
			if unicode.IsControl(ch) || ch == unicode.ReplacementChar {
				return nil, ErrInvalid
			}
		}
	}
	return &a, nil
}

func Load(path string) (*Approval, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, errors.New("cannot open Python approval")
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil, ErrInvalid
	}
	raw, err := io.ReadAll(io.LimitReader(f, 4097))
	if err != nil {
		return nil, ErrInvalid
	}
	return Parse(raw)
}

type Artifact struct {
	Name string `json:"name"`
	Data []byte `json:"data"`
}
type Result struct {
	Adapter   string     `json:"adapter"`
	Exit      int        `json:"exit_status"`
	Stdout    []byte     `json:"stdout"`
	Stderr    []byte     `json:"stderr"`
	Artifacts []Artifact `json:"artifacts"`
}

func ParseResult(raw []byte) (Result, error) {
	var r Result
	if len(raw) > MaxResult || !projectbundle.UniqueJSONFields(raw) || !decode(raw, &r) || r.Adapter != Name || r.Exit < 0 || r.Exit > 255 ||
		r.Stdout == nil || r.Stderr == nil || len(r.Stdout) > 8192 || len(r.Stderr) > 8192 || r.Artifacts == nil || len(r.Artifacts) > 8 {
		return Result{}, ErrInvalid
	}
	n := 0
	last := ""
	for _, a := range r.Artifacts {
		if !outputName.MatchString(a.Name) || a.Name <= last || a.Data == nil {
			return Result{}, ErrInvalid
		}
		n += len(a.Data)
		last = a.Name
	}
	if n > 128<<10 {
		return Result{}, ErrInvalid
	}
	// Require an explicit exit code, including when it is zero.
	var supplied struct {
		Exit *int `json:"exit_status"`
	}
	if json.Unmarshal(raw, &supplied) != nil || supplied.Exit == nil {
		return Result{}, ErrInvalid
	}
	return r, nil
}
