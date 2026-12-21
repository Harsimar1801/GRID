package sandbox

import (
	"bytes"
	"context"
	"errors"
	"math"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"grid.local/grid/internal/runtimeprofile"
	"grid.local/grid/internal/workload/sciencejob"
)

func scientificFixture(t testing.TB) *Scientific {
	t.Helper()
	image := os.Getenv("GRID_TEST_SCIENTIFIC_IMAGE")
	if image == "" {
		t.Skip("requires reviewed scientific image")
	}
	reg, err := runtimeprofile.NewRegistry([]runtimeprofile.Profile{{Kind: runtimeprofile.Scientific, ImageID: image}})
	if err != nil {
		t.Fatal(err)
	}
	cache, err := NewRuntimeCache(t.TempDir(), reg, 2<<30)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := cache.Clean(context.Background(), runtimeprofile.Scientific); err != nil {
			t.Error(err)
		}
	})
	cap, err := cache.Prepare(t.Context(), runtimeprofile.Scientific, image)
	if err != nil {
		t.Fatal(err)
	}
	t.Log("prepared", cap.Version, image)
	return &Scientific{Cache: cache, Approval: &sciencejob.Approval{Worker: "owner", Image: image, Version: cap.Version, CPU: 100, RAM: 512, Seconds: 30}}
}

// Scalar Go reference for the vectorized SplitMix64 quarter-circle test.
func referencePi(seed uint32, n int) []float64 {
	state := uint64(seed)
	square := func() uint64 {
		state += 0x9e3779b97f4a7c15
		z := state
		z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
		z = (z ^ (z >> 27)) * 0x94d049bb133111eb
		x := (z ^ (z >> 31)) >> 33
		return x * x
	}
	hits := 0
	for range n {
		if square()+square() <= 1<<62 {
			hits++
		}
	}
	return []float64{4 * float64(hits) / float64(n), float64(hits)}
}

type scientificCase struct {
	op   sciencejob.Operation
	want []float64
}

func scientificCases() []scientificCase {
	seed := uint32(42)
	return []scientificCase{
		{sciencejob.Operation{Multiply: &sciencejob.Multiply{Left: [][]float64{{1, 2, 3}, {4, 5, 6}}, Right: [][]float64{{7, 8}, {9, 10}, {11, 12}}}}, []float64{58, 64, 139, 154}},
		{sciencejob.Operation{Integrate: &sciencejob.Integrate{Function: "sin", Bounds: []float64{0, math.Pi}}}, []float64{2}},
		{sciencejob.Operation{Statistics: &sciencejob.Statistics{Values: []float64{4, 1, 3, 2}}}, []float64{2.5, 1.25, 2.5, 1, 4}},
		{sciencejob.Operation{Solve: &sciencejob.Solve{Matrix: [][]float64{{3, 1}, {1, 2}}, RHS: []float64{9, 8}}}, []float64{2, 3}},
		{sciencejob.Operation{MonteCarlo: &sciencejob.MonteCarlo{Seed: &seed, Samples: 1_000_000}}, referencePi(seed, 1_000_000)},
		{sciencejob.Operation{Optimize: &sciencejob.Optimize{Bounds: []float64{-3, 4}, Coefficients: []float64{1, -4, 5}}}, []float64{2, 1}},
	}
}

func TestScientificDocker(t *testing.T) {
	s := scientificFixture(t)
	// An old inventory-only receipt does not establish SciPy availability.
	records, _, err := s.Cache.receipts()
	if err != nil {
		t.Fatal(err)
	}
	old := records[runtimeprofile.Scientific]
	old.Version = "2.3.5"
	if err = s.Cache.save(old); err != nil {
		t.Fatal(err)
	}
	if got := s.Cache.Discover(t.Context()); !got.Valid() || got.Profiles[0].Status != runtimeprofile.Unprepared {
		t.Fatal(got)
	}
	if cap, err := s.Cache.Prepare(t.Context(), runtimeprofile.Scientific, s.Approval.Image); err != nil || cap.Version != s.Approval.Version {
		t.Fatal("upgrade", err)
	}
	for _, tc := range scientificCases() {
		t.Run(tc.op.Kind(), func(t *testing.T) {
			s.Approval.Operation = tc.op
			if !s.Ready(t.Context()) {
				t.Fatal("not ready")
			}
			raw, err := s.Execute(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			r, err := s.Approval.Verify(raw)
			if err != nil || !slices.EqualFunc(r.Values, tc.want, func(a, b float64) bool { return math.Abs(a-b) < 1e-10 }) {
				t.Fatal(r, err)
			}
			t.Log(r.Values)
			if tc.op.MonteCarlo != nil {
				again, err := s.Execute(t.Context())
				if err != nil || !bytes.Equal(again, raw) {
					t.Fatal("seeded replay", err)
				}
			}
		})
	}
	s.Approval.Operation = sciencejob.Operation{Solve: &sciencejob.Solve{Matrix: [][]float64{{1, 2}, {2, 4}}, RHS: []float64{1, 2}}}
	if _, err := s.Execute(t.Context()); !errors.Is(err, sciencejob.ErrInvalid) {
		t.Fatal("singular system", err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 250*time.Millisecond)
	defer cancel()
	if _, err := s.Execute(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("timeout", err)
	}
	cancelled, stop := context.WithCancel(t.Context())
	stop()
	if _, err := s.Execute(cancelled); !errors.Is(err, context.Canceled) {
		t.Fatal("cancel", err)
	}
	s.Approval.Version = "0.0.1+scipy0.0.1"
	if s.Ready(t.Context()) {
		t.Fatal("incorrect version")
	}
	if _, err := s.Execute(t.Context()); !errors.Is(err, ErrApproval) {
		t.Fatal("version mismatch", err)
	}
}

func TestScientificIsolation(t *testing.T) {
	args := scientificArgs("test", &sciencejob.Approval{CPU: 10, RAM: 512}, "")
	for _, v := range []string{"--cpus=0.10", "--memory=512m", "--memory-swap=512m", "--pids-limit=1", "--network=none", "--read-only", "--cap-drop=ALL", "--user=65532:65532", "OPENBLAS_NUM_THREADS=1", "OMP_THREAD_LIMIT=1", "MKL_NUM_THREADS=1", "--pull=never", "-I", "-i"} {
		if !slices.Contains(args, v) {
			t.Error("missing", v)
		}
	}
	for _, arg := range args {
		if strings.Contains(arg, "docker.sock") || strings.Contains(arg, "type=bind") {
			t.Fatal("host access")
		}
	}
}

func BenchmarkScientificDocker(b *testing.B) {
	s := scientificFixture(b)
	for _, tc := range scientificCases() {
		b.Run(tc.op.Kind(), func(b *testing.B) {
			s.Approval.Operation = tc.op
			for b.Loop() {
				if _, err := s.Execute(b.Context()); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
