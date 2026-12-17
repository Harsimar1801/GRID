package sandbox

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"grid.local/grid/internal/runtimeprofile"
	"grid.local/grid/internal/workload/nativejob"
)

func nativeBundle(t *testing.T, kind runtimeprofile.Kind, files map[string]string, sources, inputs []string) (string, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "project.zip")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	raw, _ := json.Marshal(map[string]any{"version": 1, "runtime": kind, "sources": sources, "inputs": inputs, "dependencies": []string{}})
	files["grid.json"] = string(raw)
	for name, body := range files {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = io.WriteString(w, body); err != nil {
			t.Fatal(err)
		}
	}
	if err = z.Close(); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	raw, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return path, fmt.Sprintf("%x", sha256.Sum256(raw))
}

func TestNativeDocker(t *testing.T) {
	id := os.Getenv("GRID_TEST_NATIVE_IMAGE")
	if id == "" {
		t.Skip("set GRID_TEST_NATIVE_IMAGE to a reviewed local toolchain image")
	}
	ctx := t.Context()
	profiles, err := runtimeprofile.NewRegistry([]runtimeprofile.Profile{{Kind: runtimeprofile.GCC, ImageID: id}, {Kind: runtimeprofile.Clang, ImageID: id}})
	if err != nil {
		t.Fatal(err)
	}
	cache, err := NewRuntimeCache(t.TempDir(), profiles, 3<<30)
	if err != nil {
		t.Fatal(err)
	}
	caps := map[runtimeprofile.Kind]string{}
	for _, kind := range []runtimeprofile.Kind{runtimeprofile.GCC, runtimeprofile.Clang} {
		cap, err := cache.Prepare(ctx, kind, id)
		if err != nil {
			t.Fatal(kind, err)
		}
		caps[kind] = cap.Version
		t.Cleanup(func() {
			if err := cache.Clean(context.Background(), kind); err != nil {
				t.Error(err)
			}
		})
	}
	cSource := `#include <stdio.h>
#include <unistd.h>
int main(void) {
    FILE *f = fopen("/sys/fs/cgroup/cpu.max", "r");
    long quota=0,period=0;
    if (!f || fscanf(f,"%ld %ld",&quota,&period)!=2 || quota*2!=period) return 9;
    fclose(f);
    f = fopen("/sys/fs/cgroup/memory.max","r");
    long memory=0;
    if (!f || fscanf(f,"%ld",&memory)!=1 || memory!=268435456 || getuid()!=65532 ||
        access("/var/run/docker.sock",F_OK)==0 || access("/sys/class/net/eth0",F_OK)==0) return 10;
    fclose(f);
    f=fopen("numbers.txt","r");
    int a,b;
    if (!f || fscanf(f,"%d %d",&a,&b)!=2) return 11;
    fclose(f);
    f=fopen("/output/result.txt","w");
    if (!f) return 12;
    fprintf(f,"%d\n",a+b);
    fclose(f);
    puts("finished");
    return 7;
}
`
	for _, tc := range []struct {
		name, adapter, standard string
		compiler                runtimeprofile.Kind
		files                   map[string]string
		sources, inputs         []string
		run                     bool
		buildCode, runCode      int
	}{
		{"gcc-c-build", nativejob.C, "c17", runtimeprofile.GCC, map[string]string{"main.c": "int main(void){return 0;}"}, []string{"main.c"}, []string{}, false, 0, 0},
		{"gcc-c-run", nativejob.C, "c17", runtimeprofile.GCC, map[string]string{"main.c": cSource, "numbers.txt": "3 5\n"}, []string{"main.c"}, []string{"numbers.txt"}, true, 0, 7},
		{"clang-cpp-multi", nativejob.CPP, "c++17", runtimeprofile.Clang, map[string]string{"main.cpp": "#include \"sum.hpp\"\nint main(){return sum(2,3)==5?0:1;}\n", "sum.cpp": "int sum(int a,int b){return a+b;}\n", "sum.hpp": "int sum(int,int);\n"}, []string{"main.cpp", "sum.cpp"}, []string{}, true, 0, 0},
		{"invalid-source", nativejob.C, "c17", runtimeprofile.GCC, map[string]string{"main.c": "int main(){ parseerror ! }"}, []string{"main.c"}, []string{}, true, 1, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path, digest := nativeBundle(t, tc.compiler, tc.files, tc.sources, tc.inputs)
			a := &nativejob.Approval{Adapter: tc.adapter, Worker: "example", Package: digest, Compiler: tc.compiler, Image: id,
				Version: caps[tc.compiler], Standard: tc.standard, Flags: []string{"-Wall", "-O2"}, Run: tc.run, CPU: 50, RAM: 256, BuildSeconds: 20}
			if tc.run {
				a.RunSeconds = 15
			}
			n := Native{Cache: cache, Approval: a, Bundle: path}
			raw, err := n.Execute(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			report, err := nativejob.ParseResult(raw)
			if err != nil || *report.Compile.Exit != tc.buildCode {
				t.Fatal(report, err)
			}
			if tc.buildCode != 0 {
				if len(report.Compile.Stderr) == 0 || report.Run != nil || report.Executable != nil {
					t.Fatal("missing compiler diagnostics or ran bad program")
				}
				return
			}
			if report.Executable == nil || !report.Executable.Valid() || (report.Run != nil) != tc.run {
				t.Fatal("artifact or run mismatch")
			}
			if report.Run != nil && *report.Run.Exit != tc.runCode {
				t.Fatalf("unexpected exit %d", *report.Run.Exit)
			}
			if tc.name == "gcc-c-run" && (string(report.Run.Stdout) != "finished\n" || len(report.Artifacts) != 1 || string(report.Artifacts[0].Data) != "8\n") {
				t.Fatal("incorrect reference output")
			}
		})
	}
	t.Run("timeout-cancellation", func(t *testing.T) {
		bundle, digest := nativeBundle(t, runtimeprofile.GCC, map[string]string{"main.c": "#include <unistd.h>\nint main(void){sleep(60);return 0;}"}, []string{"main.c"}, []string{})
		a := &nativejob.Approval{Adapter: nativejob.C, Worker: "example", Package: digest, Compiler: runtimeprofile.GCC, Image: id,
			Version: caps[runtimeprofile.GCC], Standard: "c17", Flags: []string{}, Run: true, CPU: 50, RAM: 256, BuildSeconds: 20, RunSeconds: 2}
		n := Native{Cache: cache, Approval: a, Bundle: bundle}
		if _, err = n.Execute(t.Context()); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal("run timeout", err)
		}
		a.RunSeconds = 20
		records, _, err := cache.receipts()
		if err != nil {
			t.Fatal(err)
		}
		engine, closeEngine, err := cache.docker()
		if err != nil {
			t.Fatal(err)
		}
		defer closeEngine()
		d := engine.(runtimeDocker)
		name := nativeName(records[runtimeprofile.GCC].Tag, "run")
		work, stop := context.WithCancel(t.Context())
		defer stop()
		done := make(chan error, 1)
		go func() { _, err := n.Execute(work); done <- err }()
		running := false
		for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); {
			state, err := d.docker.command(t.Context(), d.config, "inspect", "--format", "{{.State.Running}}", name).Output()
			if err == nil && strings.TrimSpace(string(state)) == "true" {
				running = true
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		stop()
		if err := <-done; !running || !errors.Is(err, context.Canceled) {
			t.Fatal("active run cancellation", running, err)
		}
		out, err := d.docker.command(t.Context(), d.config, "ps", "-aq", "--filter", "name=^/"+name+"$").Output()
		if err != nil || len(out) != 0 {
			t.Fatal("container remained after cancellation", err)
		}
	})
}
