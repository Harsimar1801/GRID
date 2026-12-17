package worker

import (
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	pb "grid.local/grid/gen/grid/v1"
	"grid.local/grid/internal/project"
	"grid.local/grid/internal/sandbox"
	"grid.local/grid/internal/scheduler"
	"grid.local/grid/internal/workload/dataset"
	"grid.local/grid/internal/workload/predefined"
	"grid.local/grid/internal/workload/sciencejob"
)

func TestScientificWorkerRejectsSubstitution(t *testing.T) {
	a := &sciencejob.Approval{Worker: "approved", Image: "sha256:" + strings.Repeat("a", 64), Version: "2.3.5+scipy1.16.3", CPU: 50, RAM: 512, Seconds: 30, Operation: sciencejob.Operation{Statistics: &sciencejob.Statistics{Values: []float64{1, 2}}}}
	if !a.Valid() {
		t.Fatal("fixture")
	}
	for _, change := range []func(*Agent, *pb.Assignment){
		func(w *Agent, _ *pb.Assignment) { w.Offer.WorkerID = "wrong" },
		func(w *Agent, _ *pb.Assignment) { w.Offer.MemoryMiB = 256 },
		func(_ *Agent, l *pb.Assignment) {
			l.OperationConfig = []byte(strings.Replace(string(a.Bytes()), "[1,2]", "[1,3]", 1))
		},
		func(_ *Agent, l *pb.Assignment) { l.ProjectSha256 = strings.Repeat("b", 64) },
		func(_ *Agent, l *pb.Assignment) { l.InputKey = "other" },
		func(_ *Agent, l *pb.Assignment) { l.BatchPlan = &pb.BatchPlan{} },
		func(_ *Agent, l *pb.Assignment) {
			l.FencingToken = 2
			l.Simulation = &pb.SimulationCheckpoint{Version: 1, Samples: 524288, Hits: 411618}
		},
	} {
		w := &Agent{Scientific: &sandbox.Scientific{Approval: a}, Offer: scheduler.Offer{WorkerID: a.Worker, CPU: 1, MemoryMiB: 512}}
		l := &pb.Assignment{TaskId: uuid.NewString(), AttemptId: uuid.NewString(), LeaseId: uuid.NewString(), LeaseSeconds: 60, FencingToken: 1, Adapter: sciencejob.Name, InputKey: a.ID(), ProjectSha256: a.ID(), OperationConfig: a.Bytes()}
		change(w, l)
		if err := w.runAttempt(t.Context(), nil, l, time.Now(), slog.Default()); status.Code(err) != codes.PermissionDenied {
			t.Fatal("unexpected authorization", err)
		}
	}
}

// No client or executor is installed. Rejection must precede every RPC,
// input fetch and execution, even for an otherwise valid lease.
func TestWorkerRejectsUnauthorizedAssignment(t *testing.T) {
	a := &Agent{}
	for _, tc := range []struct {
		adapter, approval, config string
		unknown                   bool
		want                      codes.Code
	}{
		{"python", "", "", false, codes.PermissionDenied},
		{"grid.build.v1", "", "", false, codes.PermissionDenied},
		{"grid.scientific.v1", "", "", false, codes.PermissionDenied},
		{"grid.video.v1", "", "", false, codes.PermissionDenied},
		{project.Runtime, "", "", false, codes.PermissionDenied},
		{dataset.Name, "foreign", "", false, codes.PermissionDenied},
		{predefined.Name, "", `{"kind":"text.lines","env":{"EXTRA":"value"}}`, false, codes.InvalidArgument},
		{dataset.Name, "", "", true, codes.InvalidArgument},
	} {
		task := &pb.Assignment{TaskId: uuid.NewString(), AttemptId: uuid.NewString(), LeaseId: uuid.NewString(),
			LeaseSeconds: 60, FencingToken: 1, Adapter: tc.adapter, InputKey: "datasets/safe", ProjectSha256: tc.approval}
		if tc.config != "" {
			task.OperationConfig = []byte(tc.config)
		}
		if tc.unknown {
			task.ProtoReflect().SetUnknown([]byte{0xf8, 0x07, 0x01})
		}
		if err := a.runAttempt(t.Context(), nil, task, time.Now(), slog.Default()); status.Code(err) != tc.want {
			t.Errorf("adapter %s: %v", tc.adapter, err)
		}
	}
}
