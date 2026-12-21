// Package runtimeprofile defines locally approved runtime image policies and
// the bounded inventory reported by workers.
package runtimeprofile

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"regexp"
	"strings"
	"time"

	"grid.local/grid/internal/controljson"
)

const ReportInterval = time.Minute
const FreshFor = 3 * time.Minute
const MaxProfiles = 12
const MaxBytes = 64 << 30

type Kind string

const (
	Python     Kind = "python"
	GCC        Kind = "gcc"
	Clang      Kind = "clang"
	Java       Kind = "java"
	FFmpeg     Kind = "ffmpeg"
	Blender    Kind = "blender"
	Scientific Kind = "scientific"
	CMake      Kind = "cmake"
	Maven      Kind = "maven"
	Gradle     Kind = "gradle"
	Go         Kind = "go"
	Node       Kind = "node"
)

func (k Kind) Valid() bool {
	switch k {
	case Python, GCC, Clang, Java, FFmpeg, Scientific, Blender:
		return true
	default:
		return k.Build()
	}
}

func (k Kind) Build() bool {
	switch k {
	case CMake, Maven, Gradle, Go, Node:
		return true
	}
	return false
}

// ImageID is the full content-addressed local image configuration ID.
// Registry manifest digests and mutable tags are different identifiers.
type Profile struct {
	Kind    Kind   `json:"kind"`
	ImageID string `json:"image_id"`
}

var version = regexp.MustCompile(`^[0-9][a-zA-Z0-9.+_~-]{0,63}$`)

// This fixed-width check runs twice per eligible runtime candidate.
func ValidImageID(id string) bool {
	if len(id) != 71 || !strings.HasPrefix(id, "sha256:") {
		return false
	}
	for i := 7; i < len(id); i++ {
		c := id[i]
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}
func ValidVersion(v string) bool { return version.MatchString(v) }

type Registry struct{ profiles []Profile }

func (r Registry) Profiles() []Profile { return append([]Profile{}, r.profiles...) }

func (r Registry) Find(kind Kind) (Profile, bool) {
	for _, p := range r.profiles {
		if p.Kind == kind {
			return p, true
		}
	}
	return Profile{}, false
}

func NewRegistry(profiles []Profile) (Registry, error) {
	var r Registry
	for _, p := range profiles {
		if _, exists := r.Find(p.Kind); exists || !p.Kind.Valid() || !ValidImageID(p.ImageID) {
			return Registry{}, errors.New("runtime registry requires unique supported kinds and full sha256 image IDs")
		}
		r.profiles = append(r.profiles, p)
	}
	return r, nil
}

func LoadRegistry(path string) (Registry, error) {
	if path == "" {
		return Registry{}, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return Registry{}, errors.New("cannot open runtime registry")
	}
	defer f.Close()
	const limit = 8192
	input, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || len(input) > limit {
		return Registry{}, errors.New("cannot read bounded runtime registry")
	}
	var file struct {
		Version  int       `json:"version"`
		Profiles []Profile `json:"profiles"`
	}
	dec := json.NewDecoder(strings.NewReader(string(input)))
	dec.DisallowUnknownFields()
	if !controljson.Unique(input) || dec.Decode(&file) != nil || dec.Decode(new(any)) != io.EOF || file.Version != 1 || file.Profiles == nil {
		return Registry{}, errors.New("runtime registry requires a version 1 profiles list")
	}
	return NewRegistry(file.Profiles)
}

type Status string

const (
	Ready        Status = "ready"
	Unprepared   Status = "unprepared"
	Missing      Status = "missing_image"
	Unavailable  Status = "docker_unavailable"
	Mismatch     Status = "image_mismatch"
	Preparing    Status = "preparing"
	Failed       Status = "preparation_failed"
	OverBudget   Status = "over_budget"
	InvalidCache Status = "invalid_cache"
)

type Capability struct {
	Profile
	Architecture    string `json:"image_architecture,omitempty"`
	ReadyApproval   string `json:"ready_approval_sha256,omitempty"`
	ProjectBytes    int64  `json:"project_bytes,omitempty"`
	DependencyCount uint32 `json:"dependency_count,omitempty"`
	BuildCached     bool   `json:"build_cached,omitempty"`
	Status          Status `json:"status"`
	Version         string `json:"version,omitempty"`
	Size            int64  `json:"size_bytes,omitempty"`
}

func (c Capability) Valid() bool {
	if !c.Kind.Valid() || !ValidImageID(c.ImageID) {
		return false
	}
	if c.Architecture != "" && (!SupportedArch(c.Architecture) || c.Status != Ready) {
		return false
	}
	if c.ReadyApproval != "" {
		if c.Status != Ready || !SupportedArch(c.Architecture) || !ValidImageID("sha256:"+c.ReadyApproval) || c.ProjectBytes < 0 || c.ProjectBytes > 16<<20 ||
			c.DependencyCount > 512 || c.BuildCached && !c.Kind.Build() || (c.ProjectBytes == 0) != (c.Kind == FFmpeg || c.Kind == Scientific || c.Kind == Blender) ||
			(c.DependencyCount > 0 && c.Kind != Python && c.Kind != Java) {
			return false
		}
	} else if c.BuildCached || c.ProjectBytes != 0 || c.DependencyCount != 0 {
		return false
	}
	switch c.Status {
	case Ready:
		return ValidVersion(c.Version) && c.Size > 0 && c.Size <= MaxBytes
	case Unprepared, Missing, Unavailable, Mismatch, Preparing, Failed, OverBudget, InvalidCache:
		return c.Version == "" && c.Size == 0
	default:
		return false
	}
}

type Snapshot struct {
	Profiles []Capability `json:"profiles"`
	Used     int64        `json:"used_bytes"`
	Limit    int64        `json:"limit_bytes"`
}

func (s Snapshot) Valid() bool {
	if len(s.Profiles) > MaxProfiles || s.Limit < 0 || s.Limit > MaxBytes || s.Used < 0 || s.Used > MaxProfiles*MaxBytes {
		return false
	}
	var readyBytes int64
	seen := map[Kind]bool{}
	for _, c := range s.Profiles {
		if !c.Valid() || seen[c.Kind] {
			return false
		}
		seen[c.Kind] = true
		if c.Status == Ready {
			readyBytes += c.Size
		}
	}
	return readyBytes <= s.Used && (readyBytes == 0 || s.Used <= s.Limit)
}

type Observation struct {
	Snapshot
	ObservedAt *time.Time `json:"observed_at,omitempty"`
	Fresh      bool       `json:"fresh"`
}
