package controller

import (
	"encoding/json"
	"io"
	"strings"
	"testing"

	"grid.local/grid/internal/artifact"
	"grid.local/grid/internal/workload/buildjob"
	"grid.local/grid/internal/workload/javajob"
	"grid.local/grid/internal/workload/nativejob"
	"grid.local/grid/internal/workload/pythonjob"
	"grid.local/grid/internal/workload/sciencejob"
)

func TestArtifactReportUsesOnlyPublicFields(t *testing.T) {
	const hash = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	p := pythonjob.Approval{Worker: "owner", Package: hash, Input: hash, Image: "sha256:" + hash, Version: "3.13", Args: []string{}, CPU: 50, RAM: 128, Seconds: 30}
	raw := []byte(`{"adapter":"grid.python.v1","exit_status":0,"STDOUT":"aGk=","stderr":"","Artifacts":[]}`)
	items, err := artifactSources(pythonjob.Name, raw, p.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range items {
		if item.Kind != "report" {
			continue
		}
		var fields map[string]json.RawMessage
		if err := json.NewDecoder(item.Reader).Decode(&fields); err != nil || len(fields) != 2 || string(fields["exit_status"]) != "0" || string(fields["adapter"]) != `"grid.python.v1"` {
			t.Fatal("report must contain only adapter and exit status")
		}
		return
	}
	t.Fatal("missing report")
}

func TestArtifactSourceKinds(t *testing.T) {
	const diagnostic = "Authorization: test credential"
	exit := 0
	stage := nativejob.StageResult{Exit: &exit, Stdout: []byte("built\n"), Stderr: []byte(diagnostic)}
	makeFile := func(name, body string) *nativejob.Artifact {
		data := []byte(body)
		hash := artifact.New("entry", name, "file", data).SHA256
		return &nativejob.Artifact{Name: name, Data: data, SHA256: hash}
	}
	approval := strings.Repeat("d", 64)
	for _, tc := range []struct {
		adapter, kind string
		result        any
	}{
		{nativejob.C, "binary", nativejob.Result{Adapter: nativejob.C, Compile: stage, Executable: makeFile("program.elf", "\x7fELF"), Artifacts: []nativejob.Artifact{}}},
		{javajob.Name, "jar", nativejob.Result{Adapter: javajob.Name, Compile: stage, Executable: makeFile("program.jar", "PK\x03\x04"), Artifacts: []nativejob.Artifact{}}},
		{buildjob.Name, "build-package", buildjob.Result{Adapter: buildjob.Name, Profile: "node", Approval: approval, Build: stage, Artifact: makeFile("grid.js", "export default 1;")}},
		{sciencejob.Name, "numerical-result", sciencejob.Result{Adapter: sciencejob.Name, Approval: approval, Operation: "integrate", Values: []float64{9}}},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			raw, err := json.Marshal(tc.result)
			if err != nil {
				t.Fatal(err)
			}
			items, err := artifactSources(tc.adapter, raw, nil)
			if err != nil || len(items) < 1 || items[0].Kind != tc.kind {
				t.Fatal(tc.kind, err)
			}
			for _, item := range items {
				data, err := io.ReadAll(item.Reader)
				if err != nil || artifact.New(item.ID, item.Name, item.Kind, data) != item.Entry || strings.Contains(string(data), diagnostic) {
					t.Fatal("invalid checksum or exposed log")
				}
				if item.Kind == "report" && strings.Contains(string(data), "stdout") {
					t.Fatal("report contains duplicate log data")
				}
			}
		})
	}
}
