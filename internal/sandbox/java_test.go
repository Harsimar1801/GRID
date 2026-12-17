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

	"grid.local/grid/internal/monitor"
	"grid.local/grid/internal/projectbundle"
	"grid.local/grid/internal/runtimeprofile"
	"grid.local/grid/internal/workload/javajob"
)

func javaBundle(t *testing.T, sources map[string]string, jar *projectbundle.Jar, dependency []byte) (string, string) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "project.zip")
	f, err := os.Create(file)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	add := func(name, data string) {
		t.Helper()
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = io.WriteString(w, data); err != nil {
			t.Fatal(err)
		}
	}
	m := projectbundle.Manifest{Version: 1, Runtime: runtimeprofile.Java, Inputs: []string{}, Dependencies: []projectbundle.Dependency{}}
	for name, source := range sources {
		m.Sources = append(m.Sources, name)
		add(name, source)
	}
	if jar != nil {
		m.Jars = []projectbundle.Jar{*jar}
		add(jar.Path, string(dependency))
	}
	raw, _ := json.Marshal(m)
	add("grid.json", string(raw))
	if err = z.Close(); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	raw, err = os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return file, fmt.Sprintf("%x", sha256.Sum256(raw))
}

func TestJavaDocker(t *testing.T) {
	id := os.Getenv("GRID_TEST_JAVA_IMAGE")
	if id == "" {
		t.Skip("set GRID_TEST_JAVA_IMAGE to the approved JDK image ID")
	}
	ctx := t.Context()
	reg, err := runtimeprofile.NewRegistry([]runtimeprofile.Profile{{Kind: runtimeprofile.Java, ImageID: id}})
	if err != nil {
		t.Fatal(err)
	}
	cache, err := NewRuntimeCache(t.TempDir(), reg, 2<<30)
	if err != nil {
		t.Fatal(err)
	}
	cap, err := cache.Prepare(ctx, runtimeprofile.Java, id)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := cache.Clean(context.Background(), runtimeprofile.Java); err != nil {
			t.Error(err)
		}
	})
	approval := javajob.Approval{Worker: "java-example", Image: id, Version: cap.Version, MainClass: "demo.Main",
		CPU: 50, RAM: 256, Heap: 64, BuildSeconds: 25, RunSeconds: 15}
	main := `package demo;
import java.nio.file.*;
public class Main {
    public static void main(String[] args) throws Exception {
        if (Runtime.getRuntime().maxMemory() > (64L << 20)
            || !Files.readString(Path.of("/sys/fs/cgroup/memory.max")).trim().equals("268435456")
            || Files.exists(Path.of("/var/run/docker.sock"))
            || Files.exists(Path.of("/sys/class/net/eth0"))) {
            throw new AssertionError("runtime limits");
        }
        int value = MathHelper.dot();
        System.out.println(value);
        Files.writeString(Path.of("/output/result.txt"), value + "\n");
    }
}
`
	sources := map[string]string{"demo/Main.java": main,
		"demo/MathHelper.java": "package demo; public class MathHelper { public static int dot(){return 1*4+2*5+3*6;} }"}
	bundle, digest := javaBundle(t, sources, nil, nil)
	a := approval
	a.Package = digest
	p := Java{Cache: cache, Approval: &a, Bundle: bundle}
	raw, err := p.Execute(ctx)
	if err != nil {
		t.Fatal(err)
	}
	r, err := javajob.ParseResult(raw)
	if err != nil || r.Run == nil || *r.Run.Exit != 0 || r.Executable == nil || string(r.Run.Stdout) != "32\n" ||
		len(r.Artifacts) != 1 || string(r.Artifacts[0].Data) != "32\n" {
		t.Fatalf("unexpected result %s, %v", raw, err)
	}
	dependency := projectbundle.Jar{Path: "lib/dot.jar", SHA256: r.Executable.SHA256}
	t.Run("approved-jar", func(t *testing.T) {
		a := approval
		a.MainClass = "Use"
		bundle, digest := javaBundle(t, map[string]string{"Use.java": "public class Use { public static void main(String[] a){ System.out.println(demo.MathHelper.dot()*2); } }"},
			&dependency, r.Executable.Data)
		a.Package = digest
		p := Java{Cache: cache, Approval: &a, Bundle: bundle}
		raw, err := p.Execute(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		got, err := javajob.ParseResult(raw)
		if err != nil || got.Run == nil || *got.Run.Exit != 0 || string(got.Run.Stdout) != "64\n" {
			t.Fatalf("unexpected result %s, %v", raw, err)
		}
	})
	for _, tc := range []struct {
		name, source, want string
		compiles           bool
	}{
		{"syntax-error", "package demo; public class Main { bad token }", "error:", false},
		{"missing-main", "package demo; public class Main { public void main(String[] a){} }", "must declare", false},
		{"exception", "package demo; public class Main { public static void main(String[] a){throw new IllegalStateException(\"example\");} }", "IllegalStateException", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := approval
			bundle, digest := javaBundle(t, map[string]string{"demo/Main.java": tc.source}, nil, nil)
			a.Package = digest
			p := Java{Cache: cache, Approval: &a, Bundle: bundle}
			wantStage := "compile"
			if tc.compiles {
				wantStage = "run"
			}
			var diagnostic, exit, dependencies bool
			observed := monitor.Observe(t.Context(), func(s monitor.Sample) {
				dependencies = dependencies || s.Kind == "dependency"
				if s.Stage == wantStage {
					diagnostic = diagnostic || s.Kind == "stderr" && strings.Contains(s.Text, tc.want)
					exit = exit || s.Kind == "exit" && s.Exit != nil && *s.Exit != 0
				}
			})
			raw, err := p.Execute(observed)
			if err != nil {
				t.Fatal(err)
			}
			result, err := javajob.ParseResult(raw)
			if err != nil {
				t.Fatal(err)
			}
			stage := result.Compile
			if tc.compiles {
				if result.Run == nil {
					t.Fatal("missing run")
				}
				stage = *result.Run
			} else if result.Run != nil {
				t.Fatal("ran invalid build")
			}
			if !diagnostic || !exit || !dependencies {
				t.Fatal("missing monitored Java event", wantStage, diagnostic, exit, dependencies)
			}
			if *stage.Exit == 0 || !strings.Contains(string(stage.Stderr), tc.want) {
				t.Fatalf("missing diagnostic %q", stage.Stderr)
			}
		})
	}
	t.Run("timeout-and-cancellation", func(t *testing.T) {
		a := approval
		bundle, digest := javaBundle(t, map[string]string{"demo/Main.java": "package demo; public class Main { public static void main(String[] a) throws Exception {Thread.sleep(60000);} }"}, nil, nil)
		a.Package, a.RunSeconds = digest, 2
		p := Java{Cache: cache, Approval: &a, Bundle: bundle}
		if _, err := p.Execute(t.Context()); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal("deadline", err)
		}
		a.RunSeconds = 25
		receipts, _, err := cache.receipts()
		if err != nil {
			t.Fatal(err)
		}
		engine, closeEngine, err := cache.docker()
		if err != nil {
			t.Fatal(err)
		}
		defer closeEngine()
		d := engine.(runtimeDocker)
		name := javaName(receipts[runtimeprofile.Java].Tag, "run")
		job, stop := context.WithCancel(t.Context())
		defer stop()
		done := make(chan error, 1)
		go func() { _, err := p.Execute(job); done <- err }()
		running := false
		for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); {
			out, err := d.docker.command(t.Context(), d.config, "inspect", "--format", "{{.State.Running}}", name).Output()
			if err == nil && strings.TrimSpace(string(out)) == "true" {
				running = true
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		stop()
		if err := <-done; !running || !errors.Is(err, context.Canceled) {
			t.Fatal("cancel running JVM", running, err)
		}
		out, err := d.docker.command(t.Context(), d.config, "ps", "-aq", "--filter", "name=^/"+name+"$").Output()
		if err != nil || len(out) != 0 {
			t.Fatal("JVM container remained after cancellation", err)
		}
	})
}
