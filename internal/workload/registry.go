package workload

import (
	"errors"
	"fmt"
)

var ErrUnsupported = errors.New("unsupported workload")

// AdapterDefinition binds an API version to an existing durable execution
// identifier. Registration is performed by compiled code at startup.
type AdapterDefinition struct {
	Adapter            AdapterVersion `json:"adapter"`
	Category           Category       `json:"category"`
	ExecutionID        string         `json:"-"`
	Environment        string         `json:"environment"`
	InputKind          string         `json:"input_kind"`
	AlternateInputKind string         `json:"alternate_input_kind,omitempty"`
	OutputKind         string         `json:"output_kind"`
	RequiresApproval   bool           `json:"requires_approval"`
}

type Registry struct {
	entries map[AdapterVersion]AdapterDefinition
	ordered []AdapterDefinition
}

func NewRegistry(definitions ...AdapterDefinition) (Registry, error) {
	r := Registry{entries: make(map[AdapterVersion]AdapterDefinition, len(definitions))}
	ids := make(map[string]bool, len(definitions))
	for _, d := range definitions {
		if d.Adapter.Name == "" || d.Adapter.Version < 1 || d.ExecutionID == "" || !knownCategory(d.Category) ||
			d.Environment == "" || d.InputKind == "" || d.OutputKind == "" || ids[d.ExecutionID] {
			return Registry{}, fmt.Errorf("%w: adapter definition", ErrInvalid)
		}
		if _, exists := r.entries[d.Adapter]; exists {
			return Registry{}, fmt.Errorf("%w: duplicate adapter version", ErrInvalid)
		}
		ids[d.ExecutionID] = true
		r.entries[d.Adapter] = d
		r.ordered = append(r.ordered, d)
	}
	return r, nil
}

func (r Registry) Definitions() []AdapterDefinition {
	return append([]AdapterDefinition(nil), r.ordered...)
}

func knownCategory(category Category) bool {
	for _, supported := range Categories() {
		if category == supported {
			return true
		}
	}
	return false
}

func (r Registry) Resolve(s Specification) (AdapterDefinition, error) {
	if !knownCategory(s.Category) {
		return AdapterDefinition{}, fmt.Errorf("%w: category", ErrInvalid)
	}
	if s.Version != SpecificationVersion {
		return AdapterDefinition{}, fmt.Errorf("%w: specification version", ErrUnsupported)
	}
	d, ok := r.entries[s.Runtime.Adapter]
	if !ok || d.Category != s.Category {
		return AdapterDefinition{}, fmt.Errorf("%w: adapter for category", ErrUnsupported)
	}
	if s.Runtime.Compatibility.Environment != "" && s.Runtime.Compatibility.Environment != d.Environment {
		return AdapterDefinition{}, fmt.Errorf("%w: runtime environment", ErrUnsupported)
	}
	if s.Timeout.Mode != "" && s.Timeout.Mode != WorkerLeaseTimeout || s.Permissions.Network || s.Permissions.HostFilesystem ||
		!d.RequiresApproval && s.Runtime.ProjectSHA256 != "" || s.Recovery != nil {
		return AdapterDefinition{}, fmt.Errorf("%w: timeout, permissions, approval or read-only recovery", ErrInvalid)
	}
	if len(s.Inputs) == 0 || len(s.Inputs) > 1024 ||
		len(s.Outputs) > 1 || len(s.Outputs) == 1 && s.Outputs[0].Kind != d.OutputKind {
		return AdapterDefinition{}, fmt.Errorf("%w: artifacts", ErrInvalid)
	}
	for _, a := range s.Inputs {
		if a.Kind == "" || a.Kind != d.InputKind && a.Kind != d.AlternateInputKind || a.Ref == "" {
			return AdapterDefinition{}, fmt.Errorf("%w: input artifact", ErrInvalid)
		}
	}
	return d, nil
}
