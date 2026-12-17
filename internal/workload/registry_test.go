package workload

import (
	"errors"
	"testing"
)

func TestVersionedRegistry(t *testing.T) {
	v1 := AdapterDefinition{Adapter: AdapterVersion{"example", 1}, Category: DatasetProcessing, ExecutionID: "example.v1", Environment: LinuxContainer, InputKind: ManagedDataset, OutputKind: JobArtifact}
	v2 := v1
	v2.Adapter.Version = 2
	v2.ExecutionID = "example.v2"
	r, err := NewRegistry(v1, v2)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = NewRegistry(v1, v1); !errors.Is(err, ErrInvalid) {
		t.Fatal("accepted duplicate registration", err)
	}
	entries := r.Definitions()
	entries[1].Adapter.Version = 3
	spec := Specification{Version: 1, Category: DatasetProcessing, Runtime: RuntimeRequirements{Adapter: v2.Adapter}, Inputs: []InputArtifact{{ManagedDataset, "dataset-id"}}}
	if selected, err := r.Resolve(spec); err != nil || selected != v2 {
		t.Fatal(selected, err)
	}
	for _, category := range Categories()[1:] {
		rejected := spec
		rejected.Category = category
		if _, err := r.Resolve(rejected); !errors.Is(err, ErrUnsupported) {
			t.Errorf("%s: %v", category, err)
		}
	}
	for _, tc := range []struct {
		name   string
		mutate func(*Specification)
		want   error
	}{
		{"schema-version", func(s *Specification) { s.Version++ }, ErrUnsupported},
		{"adapter-version", func(s *Specification) { s.Runtime.Adapter.Version++ }, ErrUnsupported},
		{"environment", func(s *Specification) { s.Runtime.Compatibility.Environment = "host" }, ErrUnsupported},
		{"unknown-category", func(s *Specification) { s.Category = "other" }, ErrInvalid},
		{"filesystem", func(s *Specification) { s.Permissions.HostFilesystem = true }, ErrInvalid},
		{"network", func(s *Specification) { s.Permissions.Network = true }, ErrInvalid},
		{"timeout", func(s *Specification) { s.Timeout.Mode = "unbounded" }, ErrInvalid},
		{"output", func(s *Specification) { s.Outputs = []OutputArtifact{{Kind: "host-file"}} }, ErrInvalid},
		{"input", func(s *Specification) { s.Inputs = []InputArtifact{{Kind: "url", Ref: "https://example.com"}} }, ErrInvalid},
		{"recovery", func(s *Specification) { s.Recovery = &RecoveryCapabilities{BatchCheckpoints: true} }, ErrInvalid},
		{"approval", func(s *Specification) { s.Runtime.ProjectSHA256 = "fake" }, ErrInvalid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			changed := spec
			tc.mutate(&changed)
			if _, err := r.Resolve(changed); !errors.Is(err, tc.want) {
				t.Fatal(err)
			}
		})
	}
}
