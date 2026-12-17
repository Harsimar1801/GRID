// Package buildjob defines the closed, owner-approved offline build contract.
package buildjob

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

const Name = "grid.build.v1"
const MaxArtifact = 240 << 10

var ErrInvalid = errors.New("invalid build approval or receipt")
var workerID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)

func (a *Approval) Allows(id string) bool { return a != nil && a.Placement.Includes(a.Worker, id) }

type Approval struct {
	runtimeprofile.Placement
	Worker  string              `json:"worker"`
	Package string              `json:"package_sha256"`
	Profile runtimeprofile.Kind `json:"profile"`
	Image   string              `json:"image_id"`
	Version string              `json:"tool_version"`
	CPU     int                 `json:"cpu_percent"`
	RAM     int                 `json:"ram_mib"`
	Seconds int                 `json:"timeout_seconds"`
}

func (a *Approval) Valid() bool {
	if a == nil || !a.Placement.ValidFor(a.Worker) {
		return false
	}
	return a != nil && workerID.MatchString(a.Worker) && a.Profile.Build() && projectbundle.ValidDigest(a.Package) &&
		runtimeprofile.ValidImageID(a.Image) && runtimeprofile.ValidVersion(a.Version) &&
		(a.CPU == 10 || a.CPU == 50 || a.CPU == 100) && a.RAM >= 512 && a.RAM <= 4096 && a.RAM&(a.RAM-1) == 0 && a.Seconds > 0 && a.Seconds <= 300
}
func (a *Approval) Bytes() []byte { b, _ := json.Marshal(a); return b }
func (a *Approval) ID() string {
	if !a.Valid() {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(append([]byte("GRID software build v1\x00"), a.Bytes()...)))
}

func decode(raw []byte, v any) bool {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	return projectbundle.UniqueJSONFields(raw) && d.Decode(v) == nil && d.Decode(new(any)) == io.EOF
}
func Parse(raw []byte) (*Approval, error) {
	var a Approval
	if len(raw) > 4096 || !decode(raw, &a) || !a.Valid() {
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
	data, err := io.ReadAll(io.LimitReader(f, 4097))
	if err != nil {
		return nil, ErrInvalid
	}
	return Parse(data)
}

type Result struct {
	Adapter  string                `json:"adapter"`
	Profile  runtimeprofile.Kind   `json:"profile"`
	Approval string                `json:"approval_sha256"`
	CacheHit bool                  `json:"cache_hit"`
	Build    nativejob.StageResult `json:"build"`
	Artifact *nativejob.Artifact   `json:"artifact,omitempty"`
}

func ParseResult(raw []byte) (Result, error) {
	var r Result
	if len(raw) > nativejob.MaxResult || !decode(raw, &r) || r.Adapter != Name || !r.Profile.Build() || !projectbundle.ValidDigest(r.Approval) || !r.Build.Valid() ||
		(r.Artifact != nil) != (*r.Build.Exit == 0) || r.CacheHit && r.Artifact == nil {
		return Result{}, ErrInvalid
	}
	if a := r.Artifact; a != nil {
		var name, magic string
		switch r.Profile {
		case runtimeprofile.CMake:
			name, magic = "libgrid.a", "!<arch>\n"
		case runtimeprofile.Go:
			name, magic = "grid.a", "!<arch>\n"
		case runtimeprofile.Maven, runtimeprofile.Gradle:
			name, magic = "grid.jar", "PK\x03\x04"
		case runtimeprofile.Node:
			name = "grid.js"
		}
		if a.Name != name || !a.Valid() || len(a.Data) == 0 || len(a.Data) > MaxArtifact || !bytes.HasPrefix(a.Data, []byte(magic)) {
			return Result{}, ErrInvalid
		}
	}
	return r, nil
}
func (a *Approval) Verify(raw []byte) (Result, error) {
	r, err := ParseResult(raw)
	if err != nil || !a.Valid() || r.Profile != a.Profile || r.Approval != a.ID() {
		return Result{}, ErrInvalid
	}
	return r, nil
}
