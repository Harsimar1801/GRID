package nativejob

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"grid.local/grid/internal/projectbundle"
	"grid.local/grid/internal/runtimeprofile"
)

func TestNativeCompilerConfiguration(t *testing.T) {
	hash := strings.Repeat("a", 64)
	a := Approval{Adapter: CPP, Worker: "owner", Package: hash, Compiler: runtimeprofile.Clang, Image: "sha256:" + hash,
		Version: "14.0.6", Standard: "c++20", Flags: []string{"-Wall", "-O2"}, CPU: 50, RAM: 256, BuildSeconds: 10}
	m := projectbundle.Manifest{Runtime: runtimeprofile.Clang, Sources: []string{"src/main.cpp", "src/add.cc"}}
	command, err := a.BuildCommand(m)
	if err != nil || !slices.Equal(command, []string{"clang++", "-std=c++20", "-o", "/output/program", "-Wall", "-O2", "/project/src/main.cpp", "/project/src/add.cc"}) {
		t.Fatal(command, err)
	}
	for _, flag := range []string{"@arguments", "-fplugin=/tmp/evil.so", "-Xlinker", "-B/opt", "-include", "-L/tmp", "-O3", "-O1", "-std=c++14", "-Wl,--script=a"} {
		b := a
		b.Flags = append(slices.Clone(a.Flags), flag)
		if _, err = b.BuildCommand(m); err == nil {
			t.Fatal("unapproved flag", flag)
		}
	}
	m.Sources = []string{"main.c"}
	if _, err = a.BuildCommand(m); err == nil {
		t.Fatal("wrong language")
	}
}

func TestNativeArtifactIntegrity(t *testing.T) {
	if _, err := ParseResult([]byte(`{"adapter":"grid.c.v1","compile":{"exit_status":2,"EXIT_STATUS":1,"stdout":"","stderr":""},"artifacts":[]}`)); err == nil {
		t.Fatal("accepted ambiguous compile outcome")
	}
	exit := 0
	data := []byte("\x7fELFexample")
	r := Result{Adapter: C, Compile: StageResult{Exit: &exit, Stdout: []byte{}, Stderr: []byte{}}, Artifacts: []Artifact{},
		Executable: &Artifact{Name: "program.elf", Data: data, SHA256: fmt.Sprintf("%x", sha256.Sum256(data))}}
	check := func(valid bool) {
		t.Helper()
		raw, _ := json.Marshal(r)
		if _, err := ParseResult(raw); (err == nil) != valid {
			t.Fatal(err)
		}
	}
	check(true)
	r.Executable.Data[4] = 'X'
	check(false)
	r.Executable = nil
	check(false)
	exit = 1
	check(true)
	r.Run = &r.Compile
	check(false)
}
