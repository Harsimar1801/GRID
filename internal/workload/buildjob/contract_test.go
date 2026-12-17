package buildjob

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"grid.local/grid/internal/workload/nativejob"
)

func TestBuildApprovalAndReceipt(t *testing.T) {
	a := Approval{Worker: "worker-1", Profile: "node", Package: strings.Repeat("a", 64), Image: "sha256:" + strings.Repeat("1", 64), Version: "18.0", CPU: 50, RAM: 512, Seconds: 60}
	if copy, err := Parse(a.Bytes()); err != nil || copy.ID() != a.ID() {
		t.Fatal(err)
	}
	if _, err := Parse([]byte(strings.Replace(string(a.Bytes()), "{", `{"PROFILE":"go",`, 1))); err == nil {
		t.Fatal("ambiguous profile")
	}
	for _, edit := range []func(*Approval){
		func(a *Approval) { a.Worker = "" }, func(a *Approval) { a.Profile = "bash" }, func(a *Approval) { a.Version = "latest" }, func(a *Approval) { a.Image = "node:latest" }, func(a *Approval) { a.Seconds = 301 }, func(a *Approval) { a.RAM = 128 }, func(a *Approval) { a.CPU = 101 },
	} {
		b := a
		edit(&b)
		if _, err := Parse(b.Bytes()); err == nil {
			t.Fatal("accepted invalid approval")
		}
	}
	exit := 0
	data := []byte("export default 1")
	r := Result{Adapter: Name, Approval: a.ID(), Profile: a.Profile, Build: nativejob.StageResult{Exit: &exit, Stdout: []byte{}, Stderr: []byte{}}, Artifact: &nativejob.Artifact{Name: "grid.js", Data: data, SHA256: fmt.Sprintf("%x", sha256.Sum256(data))}}
	check := func(valid bool) {
		t.Helper()
		raw, _ := json.Marshal(r)
		if _, err := a.Verify(raw); (err == nil) != valid {
			t.Fatal(err)
		}
	}
	check(true)
	a.Worker = "another"
	check(false)
	a.Worker = "worker-1"
	exit = 1
	check(false)
	exit = 0
	r.Artifact.Name = "../grid.js"
	check(false)
	r.Artifact.Name = "grid.js"
	r.Artifact.Data[0] ^= 1
	check(false)
}
