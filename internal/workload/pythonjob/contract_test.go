package pythonjob

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestPythonApproval(t *testing.T) {
	h := strings.Repeat("a", 64)
	a := Approval{Worker: "owner", Package: h, Image: "sha256:" + h, Version: "3.13.18", Input: h, Args: []string{"--scale", "2"}, CPU: 50, RAM: 128, Seconds: 30}
	parsed, err := Parse(a.Bytes())
	if err != nil || parsed.ID() != a.ID() {
		t.Fatal(parsed, err)
	}
	for _, change := range []func(*Approval){
		func(p *Approval) { p.Args = []string{"hi\nthere"} },
		func(p *Approval) { p.Seconds = 301 },
		func(p *Approval) { p.CPU = 25 },
		func(p *Approval) { p.RAM = 12 },
		func(p *Approval) { p.Image = "mutable:latest" },
		func(p *Approval) { p.Version = "latest" },
		func(p *Approval) { p.Input = "some/path" },
	} {
		candidate := a
		change(&candidate)
		if _, err := Parse(candidate.Bytes()); err == nil {
			t.Fatal(candidate)
		}
	}
	a.Args = []string{"--scale", "3"}
	if a.ID() == parsed.ID() {
		t.Fatal("arguments are not bound to approval")
	}
}

func TestPythonResult(t *testing.T) {
	if _, err := ParseResult([]byte(`{"adapter":"grid.python.v1","EXIT_STATUS":1,"exit_status":0,"stdout":"","stderr":"","artifacts":[]}`)); err == nil {
		t.Fatal("accepted ambiguous exit status")
	}
	r := Result{Adapter: Name, Exit: 7, Stdout: []byte("8"), Stderr: []byte{}, Artifacts: []Artifact{{"result.bin", []byte{1, 2}}}}
	raw, _ := json.Marshal(r)
	if _, err := ParseResult(raw); err != nil {
		t.Fatal(err)
	}
	r.Artifacts[0].Name = "../unsafe"
	raw, _ = json.Marshal(r)
	if _, err := ParseResult(raw); err == nil {
		t.Fatal("accepted unsafe artifact name")
	}
}
