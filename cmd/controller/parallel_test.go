package main

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"grid.local/grid/internal/config"
	"grid.local/grid/internal/projectbundle"
	"grid.local/grid/internal/runtimeprofile"
	"grid.local/grid/internal/sandbox"
	"grid.local/grid/internal/worker"
	"grid.local/grid/internal/workload/javajob"
	"grid.local/grid/internal/workload/nativejob"
	"grid.local/grid/internal/workload/paralleljob"
	"grid.local/grid/internal/workload/pythonjob"
	"grid.local/grid/internal/workload/sciencejob"
)

func TestPhase66ScientificGraph(t *testing.T) {
	image := os.Getenv("GRID_TEST_SCIENTIFIC_IMAGE")
	if image == "" || os.Getenv("GRID_TEST_IMAGE_ID") == "" {
		t.Skip("set disposable dataset and scientific image pins")
	}
	seed := uint32(86)
	left := [][]float64{{1, 2, 3}, {4, 5, 6}, {7, 8, 9}}
	right := [][]float64{{2, 0}, {1, 3}, {4, 5}}
	matrixReference := []float64{}
	for _, row := range left {
		for j := range right[0] {
			var value float64
			for k, x := range row {
				value += x * right[k][j]
			}
			matrixReference = append(matrixReference, value)
		}
	}
	for _, item := range []struct {
		name      string
		operation sciencejob.Operation
		blocks    sciencejob.Parallel
		want      []float64
	}{
		{"matrix", sciencejob.Operation{Multiply: &sciencejob.Multiply{Left: left, Right: right}}, sciencejob.Parallel{Rows: 2, Columns: 2}, matrixReference},
		{"sweep", sciencejob.Operation{Integrate: &sciencejob.Integrate{Function: "square", Bounds: []float64{0, 3}}}, sciencejob.Parallel{UpperBounds: []float64{3, 6, 9}}, []float64{9, 72, 243}},
		{"monte-carlo", sciencejob.Operation{MonteCarlo: &sciencejob.MonteCarlo{Samples: 2_700_013, Seed: &seed}}, sciencejob.Parallel{Replicas: 2}, nil},
	} {
		t.Run(item.name, func(t *testing.T) {
			var approval *sciencejob.Approval
			ctx, b, nodes := runtimeGraphFixture(t, runtimeprofile.Scientific, image, func(c *config.Config, owner string, placement runtimeprofile.Placement, version string) {
				approval = &sciencejob.Approval{Placement: placement, Worker: owner, Image: image, Version: version, CPU: 100, RAM: 512, Seconds: 40, Operation: item.operation, Parallel: &item.blocks}
				c.ScientificApproval = approval
			}, func(a *worker.Agent, c *sandbox.RuntimeCache) {
				a.Scientific = &sandbox.Scientific{Cache: c, Approval: approval}
			})
			waitPhase65Ready(t, ctx, b, approval.ID())
			submit := func(mode string) string {
				return submitPhase65(t, b, mode, "scientific", "grid.scientific", approval.ID(), sciencejob.InputKind, approval.ID())
			}
			read := func(id string) sciencejob.Result {
				raw, _ := mediaRequest(t, ctx, b.live, "GET", "/v1/tasks/"+id+"/result", "", nil, 200)
				result, err := sciencejob.ParseResult(raw)
				if err != nil {
					t.Fatal(err)
				}
				return result
			}
			want := item.want
			var single time.Duration
			if item.name != "sweep" {
				start := time.Now()
				base := waitMediaJob(t, ctx, b.live, submit("single"), 1)
				single = time.Since(start)
				baseline := read(base[0].ID).Values
				if want == nil {
					want = baseline
				} else if !reflect.DeepEqual(baseline, want) {
					t.Fatal(baseline, want)
				}
			}
			start := time.Now()
			job := submit("parallel")
			tasks := waitMediaJob(t, ctx, b.live, job, approval.Shards()+1)
			split := time.Since(start)
			got := read(tasks[len(tasks)-1].ID).Values
			if !slices.EqualFunc(got, want, func(x, y float64) bool {
				if item.name == "sweep" {
					return math.Abs(x-y) <= 1e-10
				}
				return x == y
			}) {
				t.Fatal(got, want)
			}
			t.Logf("scientific %s same host single=%v distributed=%v result=%v", item.name, single, split, want)
			if item.name != "monte-carlo" {
				return
			}
			waitPhase65Ready(t, ctx, b, approval.ID())
			for _, n := range nodes {
				n.checkpointOnly.Store(true)
				n.gate.Store(true)
			}
			job = submit("parallel")
			lost := interruptGraphWorker(t, ctx, b, job, nodes)
			tasks = waitMediaJob(t, ctx, b.live, job, approval.Shards()+1)
			phase65Reassigned(t, ctx, b, lost, nodes[1].name)
			var restored bool
			if err := b.db.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM simulation_checkpoints WHERE task_id=$1 AND restored)`, lost).Scan(&restored); err != nil || !restored {
				t.Fatal("prefix not restored", err)
			}
			if got := read(tasks[len(tasks)-1].ID).Values; !reflect.DeepEqual(got, want) {
				t.Fatal(got, want)
			}
		})
	}
}

func TestPhase66ApprovedProjectGraphs(t *testing.T) {
	for _, item := range []struct {
		lang, env, category, adapter string
		kind                         runtimeprofile.Kind
	}{
		{"python", "GRID_TEST_RUNTIME_PYTHON_IMAGE", "python", "grid.python", runtimeprofile.Python},
		{"java", "GRID_TEST_JAVA_IMAGE", "java", "grid.java", runtimeprofile.Java},
		{"c", "GRID_TEST_NATIVE_IMAGE", "c-cpp", "grid.c", runtimeprofile.GCC},
		{"cpp", "GRID_TEST_NATIVE_IMAGE", "c-cpp", "grid.cpp", runtimeprofile.Clang},
	} {
		t.Run(item.lang, func(t *testing.T) {
			image := os.Getenv(item.env)
			if image == "" || os.Getenv("GRID_TEST_IMAGE_ID") == "" {
				t.Skip("set runtime and dataset image pins")
			}
			f, err := os.Create(filepath.Join(t.TempDir(), "project.zip"))
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if err := projectbundle.PackDirectory(f, "../../examples/parallel/"+item.lang); err != nil {
				t.Fatal(err)
			}
			if err := f.Close(); err != nil {
				t.Fatal(err)
			}
			raw, err := os.ReadFile(f.Name())
			if err != nil {
				t.Fatal(err)
			}
			pkg := digest(raw)
			zip, err := os.Open(f.Name())
			if err != nil {
				t.Fatal(err)
			}
			manifest, err := projectbundle.Inspect(zip, int64(len(raw)))
			zip.Close()
			if err != nil || !manifest.Parallel.Valid() {
				t.Fatal(err)
			}
			approved := ""
			var python *pythonjob.Approval
			var java *javajob.Approval
			var native *nativejob.Approval
			ctx, b, nodes := runtimeGraphFixture(t, item.kind, image, func(c *config.Config, owner string, placement runtimeprofile.Placement, version string) {
				switch item.kind {
				case runtimeprofile.Python:
					python = &pythonjob.Approval{Placement: placement, Worker: owner, Package: pkg, Image: image, Version: version,
						Args: []string{}, CPU: 100, RAM: 256, Seconds: 20, Parallel: manifest.Parallel}
					approved, c.PythonApproval = python.ID(), python
				case runtimeprofile.Java:
					java = &javajob.Approval{Placement: placement, Worker: owner, Package: pkg, Image: image, Version: version, MainClass: "Main",
						CPU: 100, RAM: 512, Heap: 128, BuildSeconds: 30, RunSeconds: 20, Parallel: manifest.Parallel}
					approved, c.JavaApproval = java.ID(), java
				default:
					standard := "c17"
					if item.kind == runtimeprofile.Clang {
						standard = "c++17"
					}
					native = &nativejob.Approval{Placement: placement, Worker: owner, Package: pkg, Compiler: item.kind,
						Adapter: item.adapter + ".v1", Image: image, Version: version, Standard: standard, Flags: []string{"-O2"},
						Run: true, CPU: 100, RAM: 512, BuildSeconds: 30, RunSeconds: 20, Parallel: manifest.Parallel}
					approved, c.NativeApproval = native.ID(), native
				}
			}, func(a *worker.Agent, c *sandbox.RuntimeCache) {
				switch {
				case python != nil:
					source, err := os.Open(f.Name())
					if err != nil {
						t.Fatal(err)
					}
					defer source.Close()
					if _, err = c.PrepareDependencies(t.Context(), source, pkg, image); err != nil {
						t.Fatal(err)
					}
					a.Python = &sandbox.Python{Cache: c, Approval: python, Bundle: f.Name()}
				case java != nil:
					a.Java = &sandbox.Java{Cache: c, Approval: java, Bundle: f.Name()}
				default:
					a.Native = &sandbox.Native{Cache: c, Approval: native, Bundle: f.Name()}
				}
			})
			waitPhase65Ready(t, ctx, b, approved)
			job := submitPhase65(t, b, "parallel", item.category, item.adapter, approved, "project-package", pkg)
			tasks := waitMediaJob(t, ctx, b.live, job, 4)
			verifyPhase66Project(t, ctx, b, job, tasks[3].ID)
			if item.lang == "python" {
				job = submitPhase65(t, b, "parallel", item.category, item.adapter, approved, "project-package", pkg)
				verifyPhase66ProjectRecovery(t, ctx, b, job, nodes)
			}
		})
	}
}

func verifyPhase66Project(t *testing.T, ctx context.Context, b benchCluster, job, task string) {
	t.Helper()
	raw, h := mediaRequest(t, ctx, b.live, "GET", "/v1/tasks/"+task+"/artifacts/result.json", "", nil, 200)
	output, ok := paralleljob.ParseResult(raw)
	if !ok || output.Sum == nil || *output.Sum != 50 || h.Get("X-Checksum-SHA256") != digest(raw) {
		t.Fatal(string(raw))
	}
	var snapshot struct {
		Completed int             `json:"completed"`
		Result    json.RawMessage `json:"result"`
	}
	graph, _ := mediaRequest(t, ctx, b.live, "GET", "/v1/jobs/"+job+"/application", "", nil, 200)
	if err := json.Unmarshal(graph, &snapshot); err != nil || snapshot.Completed != 4 {
		t.Fatal(err, snapshot)
	}
	var early bool
	err := b.db.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM tasks child JOIN tasks parent ON parent.job_id=child.job_id
 AND parent.input_ordinal=ANY(child.dag_parents) JOIN task_attempts first ON first.id=parent.attempt_id
 JOIN task_attempts second ON second.id=child.attempt_id WHERE child.job_id=$1 AND second.started_at < first.ended_at)`, job).Scan(&early)
	if err != nil || early {
		t.Fatal("dependency order", err)
	}
}
