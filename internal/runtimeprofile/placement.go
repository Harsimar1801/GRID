package runtimeprofile

import (
	"regexp"
	"runtime"
	"slices"
)

// Placement is part of the canonical approval hash. Empty optional fields
// preserve existing single-worker hashes.
type Placement struct {
	AdditionalWorkers []string `json:"additional_workers,omitempty"`
	Architecture      string   `json:"cpu_architecture,omitempty"`
}

var workerPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,63}$`)

func (p Placement) ValidFor(primary string) bool {
	if !workerPattern.MatchString(primary) || len(p.AdditionalWorkers) > 15 || p.Architecture != "" && !SupportedArch(p.Architecture) {
		return false
	}
	for i, id := range p.AdditionalWorkers {
		if !workerPattern.MatchString(id) || id == primary || slices.Contains(p.AdditionalWorkers[:i], id) {
			return false
		}
	}
	return true
}

func (p Placement) Includes(primary, id string) bool {
	return p.ValidFor(primary) && (id == primary || slices.Contains(p.AdditionalWorkers, id))
}
func (p Placement) Local() bool {
	return SupportedArch(runtime.GOARCH) && (p.Architecture == "" || p.Architecture == runtime.GOARCH)
}
func SupportedArch(arch string) bool { return arch == "amd64" || arch == "arm64" }
