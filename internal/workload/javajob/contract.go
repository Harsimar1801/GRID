// Package javajob defines a locally authorized Java build and invocation.
package javajob

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"

	"grid.local/grid/internal/projectbundle"
	"grid.local/grid/internal/runtimeprofile"
	"grid.local/grid/internal/workload/nativejob"
)

const Name = "grid.java.v1"

var (
	ErrInvalid  = errors.New("invalid Java workload configuration")
	idPattern   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)
	mainPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*(\.[A-Za-z_][A-Za-z0-9_]*)*$`)
)

func (a *Approval) Allows(id string) bool { return a != nil && a.Placement.Includes(a.Worker, id) }

type Approval struct {
	runtimeprofile.Placement
	Worker       string                  `json:"worker"`
	Package      string                  `json:"package_sha256"`
	Image        string                  `json:"image_id"`
	Version      string                  `json:"jdk_version"`
	MainClass    string                  `json:"main_class"`
	CPU          int                     `json:"cpu_percent"`
	RAM          int                     `json:"ram_mib"`
	Heap         int                     `json:"heap_mib"`
	BuildSeconds int                     `json:"compile_timeout_seconds"`
	RunSeconds   int                     `json:"run_timeout_seconds"`
	Parallel     *projectbundle.Parallel `json:"parallel,omitempty"`
}

func (a *Approval) Bytes() []byte { raw, _ := json.Marshal(a); return raw }
func (a *Approval) ID() string {
	if a == nil {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(append([]byte("GRID Java invocation v1\x00"), a.Bytes()...)))
}
func (a *Approval) Valid() bool {
	if a == nil || !a.Placement.ValidFor(a.Worker) {
		return false
	}
	return (a.Parallel == nil || a.Parallel.Valid()) && idPattern.MatchString(a.Worker) && projectbundle.ValidDigest(a.Package) &&
		runtimeprofile.ValidImageID(a.Image) && runtimeprofile.ValidVersion(a.Version) &&
		len(a.MainClass) <= 160 && mainPattern.MatchString(a.MainClass) &&
		(a.CPU == 10 || a.CPU == 50 || a.CPU == 100) && a.RAM >= 256 && a.RAM <= 4096 && a.RAM&(a.RAM-1) == 0 &&
		a.Heap >= 32 && a.Heap <= a.RAM-max(128, a.RAM/4) && a.BuildSeconds >= 1 && a.BuildSeconds <= 300 &&
		a.RunSeconds >= 1 && a.RunSeconds <= 300
}
func Parse(raw []byte) (*Approval, error) {
	var a Approval
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if len(raw) > 4096 || !projectbundle.UniqueJSONFields(raw) || d.Decode(&a) != nil || d.Decode(new(any)) != io.EOF || !a.Valid() {
		return nil, ErrInvalid
	}
	return &a, nil
}
func Load(file string) (*Approval, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, errors.New("cannot open Java workload approval")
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
func ParseResult(raw []byte) (nativejob.Result, error) {
	return nativejob.ParseBuildResult(raw, func(name string) bool { return name == Name }, "program.jar", "PK\x03\x04")
}
