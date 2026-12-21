// Package nativejob describes locally approved C and C++ builds and runs.
package nativejob

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"regexp"

	"grid.local/grid/internal/projectbundle"
	"grid.local/grid/internal/runtimeprofile"
)

const (
	C             = "grid.c.v1"
	CPP           = "grid.cpp.v1"
	MaxExecutable = 128 << 10
	MaxOutput     = 96 << 10
	MaxResult     = 384 << 10
)

var ErrInvalid = errors.New("invalid native workload configuration or result")
var namePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)

func Supports(adapter string) bool { return adapter == C || adapter == CPP }

func (a *Approval) Allows(id string) bool { return a != nil && a.Placement.Includes(a.Worker, id) }

type Approval struct {
	runtimeprofile.Placement
	Adapter      string                  `json:"adapter"`
	Worker       string                  `json:"worker"`
	Package      string                  `json:"package_sha256"`
	Compiler     runtimeprofile.Kind     `json:"compiler"`
	Image        string                  `json:"image_id"`
	Version      string                  `json:"compiler_version"`
	Standard     string                  `json:"standard"`
	Flags        []string                `json:"flags"`
	Run          bool                    `json:"run"`
	CPU          int                     `json:"cpu_percent"`
	RAM          int                     `json:"ram_mib"`
	BuildSeconds int                     `json:"compile_timeout_seconds"`
	RunSeconds   int                     `json:"run_timeout_seconds"`
	Units        []string                `json:"units,omitempty"`
	Parallel     *projectbundle.Parallel `json:"parallel,omitempty"`
}

func (a *Approval) Bytes() []byte { raw, _ := json.Marshal(a); return raw }
func (a *Approval) ID() string {
	if a == nil {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(append([]byte("GRID native invocation v1\x00"), a.Bytes()...)))
}
func decode(raw []byte, dst any) bool {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	return d.Decode(dst) == nil && d.Decode(new(any)) == io.EOF
}
func (a *Approval) Valid() bool {
	if a == nil || !a.Placement.ValidFor(a.Worker) {
		return false
	}
	if !Supports(a.Adapter) || !namePattern.MatchString(a.Worker) || !projectbundle.ValidDigest(a.Package) ||
		(a.Compiler != runtimeprofile.GCC && a.Compiler != runtimeprofile.Clang) ||
		!runtimeprofile.ValidImageID(a.Image) || !runtimeprofile.ValidVersion(a.Version) ||
		(a.CPU != 10 && a.CPU != 50 && a.CPU != 100) || a.RAM < 64 || a.RAM > 4096 || a.RAM&(a.RAM-1) != 0 ||
		a.BuildSeconds < 1 || a.BuildSeconds > 300 || a.Run && (a.RunSeconds < 1 || a.RunSeconds > 300) ||
		!a.Run && a.RunSeconds != 0 || a.Flags == nil || len(a.Flags) > 8 {
		return false
	}
	switch a.Standard {
	case "c11", "c17":
		if a.Adapter != C {
			return false
		}
	case "c++17", "c++20":
		if a.Adapter != CPP {
			return false
		}
	default:
		return false
	}
	seen := map[string]bool{}
	opt := false
	for _, flag := range a.Flags {
		if seen[flag] {
			return false
		}
		seen[flag] = true
		switch flag {
		case "-O0", "-O1", "-O2", "-Os":
			if opt {
				return false
			}
			opt = true
		case "-Wall", "-Wextra", "-Werror", "-pedantic":
		default:
			return false
		}
	}
	if a.Parallel != nil && (!a.Parallel.Valid() || !a.Run || len(a.Units) != 0) {
		return false
	}
	if len(a.Units) > 0 {
		if len(a.Units) < 2 || len(a.Units) > 16 || !runtimeprofile.SupportedArch(a.Architecture) {
			return false
		}
		for i, unit := range a.Units {
			if !validSource(a.Adapter, unit) || i > 0 && a.Units[i-1] >= unit {
				return false
			}
		}
	}
	return true
}

func validSource(adapter, source string) bool {
	if !fs.ValidPath(source) || len(source) > 192 {
		return false
	}
	ext := path.Ext(source)
	return adapter == C && ext == ".c" || adapter == CPP && (ext == ".cpp" || ext == ".cc" || ext == ".cxx")
}

func Parse(raw []byte) (*Approval, error) {
	var a Approval
	if len(raw) > 4096 || !projectbundle.UniqueJSONFields(raw) || !decode(raw, &a) || !a.Valid() {
		return nil, ErrInvalid
	}
	return &a, nil
}

func Load(file string) (*Approval, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, errors.New("cannot open native workload approval")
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

// BuildCommand returns only a known driver, exact flags and validated sources.
// The compiler resolves relative includes inside the container.
func (a *Approval) BuildCommand(m projectbundle.Manifest) ([]string, error) {
	if !a.Valid() || m.Runtime != a.Compiler || len(m.Sources) == 0 {
		return nil, ErrInvalid
	}
	driver := string(a.Compiler)
	if a.Adapter == CPP {
		if a.Compiler == runtimeprofile.GCC {
			driver = "g++"
		} else {
			driver = "clang++"
		}
	}
	args := append([]string{driver, "-std=" + a.Standard, "-o", "/output/program"}, a.Flags...)
	for _, source := range m.Sources {
		if !fs.ValidPath(source) {
			return nil, ErrInvalid
		}
		if !validSource(a.Adapter, source) {
			return nil, ErrInvalid
		}
		args = append(args, "/project/"+source)
	}
	return args, nil
}

type StageResult struct {
	Exit   *int   `json:"exit_status"`
	Stdout []byte `json:"stdout"`
	Stderr []byte `json:"stderr"`
}

func (s StageResult) Valid() bool {
	return s.Exit != nil && *s.Exit >= 0 && *s.Exit <= 255 && s.Stdout != nil && s.Stderr != nil && len(s.Stdout) <= 8192 && len(s.Stderr) <= 8192
}

type Artifact struct {
	Name   string `json:"name"`
	SHA256 string `json:"sha256"`
	Data   []byte `json:"data"`
}

func (a Artifact) Valid() bool {
	return namePattern.MatchString(a.Name) && a.Data != nil && a.SHA256 == fmt.Sprintf("%x", sha256.Sum256(a.Data))
}

type Result struct {
	Adapter    string       `json:"adapter"`
	Compile    StageResult  `json:"compile"`
	Run        *StageResult `json:"run,omitempty"`
	Executable *Artifact    `json:"executable,omitempty"`
	Artifacts  []Artifact   `json:"artifacts"`
}

func ParseResult(raw []byte) (Result, error) {
	return ParseBuildResult(raw, Supports, "program.elf", "\x7fELF")
}

// ParseBuildResult verifies the bounded result shared by compiled adapters.
func ParseBuildResult(raw []byte, supports func(string) bool, name, magic string) (Result, error) {
	var r Result
	if len(raw) > MaxResult || !projectbundle.UniqueJSONFields(raw) || !decode(raw, &r) || !supports(r.Adapter) || !r.Compile.Valid() || r.Artifacts == nil || len(r.Artifacts) > 8 ||
		(r.Executable != nil) != (*r.Compile.Exit == 0) || r.Run != nil && (!r.Run.Valid() || r.Executable == nil) || (r.Run == nil && len(r.Artifacts) != 0) {
		return Result{}, ErrInvalid
	}
	if a := r.Executable; a != nil && (a.Name != name || !a.Valid() || len(a.Data) > MaxExecutable || !bytes.HasPrefix(a.Data, []byte(magic))) {
		return Result{}, ErrInvalid
	}
	total := 0
	last := ""
	for _, a := range r.Artifacts {
		if !a.Valid() || a.Name <= last || a.Name == name {
			return Result{}, ErrInvalid
		}
		total += len(a.Data)
		last = a.Name
	}
	if total > MaxOutput {
		return Result{}, ErrInvalid
	}
	return r, nil
}
