package runtimeprofile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRuntimeRegistryValidation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runtimes.json")
	id := "sha256:" + strings.Repeat("a", 64)
	profile := `{"kind":"python","image_id":"` + id + `"}`
	load := func(body string) (Registry, error) {
		t.Helper()
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		return LoadRegistry(path)
	}
	for _, bad := range []string{
		`{"version":1,"profiles":[{"kind":"java","KIND":"python","image_id":"` + id + `"}]}`,
		`{"version":1,"profiles":[{"kind":"python","image_id":"` + id + `","image_id":"` + id + `"}]}`,
		`{"version":2,"profiles":[` + profile + `]}`,
		`{"version":1,"profiles":[` + profile + `,` + profile + `]}`,
		strings.Replace(`{"version":1,"profiles":[`+profile+`]}`, id, "python:latest", 1),
		`{"version":1,"profiles":[{"kind":"python","image_id":"` + id + `","command":"sh"}]}`,
		`{"version":1,"profiles":[` + strings.Replace(profile, "python", "bash", 1) + `]}`,
		`{"version":1,"profiles":[` + profile + `]}{}`,
	} {
		if _, err := load(bad); err == nil {
			t.Fatal("accepted invalid runtime registry")
		}
	}
	reg, err := load(`{"version":1,"profiles":[` + profile + `]}`)
	if err != nil {
		t.Fatal(err)
	}
	copy := reg.Profiles()
	copy[0].ImageID = ""
	p, ok := reg.Find(Python)
	if !ok || p.ImageID != id {
		t.Fatal(p)
	}
}
