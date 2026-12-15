package worker

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/proto"
	pb "grid.local/grid/gen/grid/v1"
	"grid.local/grid/internal/checkpoint"
	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/sandbox"
	"grid.local/grid/internal/workload"
	"grid.local/grid/internal/workload/dataset"
	"grid.local/grid/internal/workload/predefined"
)

func TestBatteryTransitions(t *testing.T) {
	policy := execution.PowerPolicy{MinPercent: 15, DrainPercent: 25}
	state := powerReady
	for _, test := range []struct {
		percent *uint32
		want    pb.PowerParticipation
	}{
		{nil, powerReady}, {proto.Uint32(50), powerReady}, {proto.Uint32(25), powerDrain}, {nil, powerDrain},
		{proto.Uint32(15), powerStop}, {proto.Uint32(0), powerStop}, {proto.Uint32(26), powerDrain}, {proto.Uint32(27), powerReady},
	} {
		state = powerParticipation(policy, &pb.HardwareProfile{BatteryPercent: test.percent}, state)
		if state != test.want {
			t.Fatal(test.percent, state, test.want)
		}
	}
	for _, charging := range []*bool{nil, proto.Bool(false), proto.Bool(true), proto.Bool(false)} {
		got := powerParticipation(execution.PowerPolicy{ChargingOnly: true}, &pb.HardwareProfile{Charging: charging}, state)
		if (got == powerReady) != (charging != nil && *charging) {
			t.Fatal(charging, got)
		}
	}
}

type powerTestExecutor struct{ started chan struct{} }

func (x powerTestExecutor) Execute(ctx context.Context, _ workload.Partition, _ sandbox.Stage) (workload.Result, error) {
	close(x.started)
	<-ctx.Done()
	return workload.Result{}, ctx.Err()
}

type powerTestClient struct {
	pb.GridServiceClient
	failure *pb.Failure
}

func (c *powerTestClient) Report(_ context.Context, r *pb.ReportRequest, _ ...grpc.CallOption) (*pb.ReportResponse, error) {
	if f := r.GetFailure(); f != nil {
		c.failure = f
	}
	return &pb.ReportResponse{}, nil
}

func TestChargingLossStopsExecution(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	x := powerTestExecutor{started: make(chan struct{})}
	a := &Agent{Executor: x, ExecutionTimeout: 4 * time.Second, Power: execution.PowerPolicy{ChargingOnly: true}}
	a.power.Store(int32(powerReady))
	client := &powerTestClient{}
	task := &pb.Assignment{TaskId: uuid.NewString(), LeaseId: uuid.NewString(), AttemptId: uuid.NewString(), FencingToken: 1,
		LeaseSeconds: 10, Adapter: dataset.Name, InputKey: "datasets/power", RetryAvailable: true}
	done := make(chan error, 1)
	go func() { done <- a.runAttempt(ctx, client, task, time.Now(), slog.Default()) }()
	select {
	case <-x.started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	state := powerParticipation(a.Power, &pb.HardwareProfile{Charging: proto.Bool(false)}, a.powerState())
	a.power.Store(int32(state))
	if err := <-done; err != nil || !client.failure.GetRetryable() || client.failure.GetClassification() != pb.FailureClass_FAILURE_CLASS_POWER_POLICY {
		t.Fatal(client.failure, err)
	}
}

func TestPowerPauseFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pause")
	policy := execution.PowerPolicy{PauseFile: path}
	if got := powerParticipation(policy, nil, powerReady); got != powerReady {
		t.Fatal(got)
	}
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if got := powerParticipation(policy, nil, powerReady); got != powerPaused {
		t.Fatal(got)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if got := powerParticipation(policy, nil, powerPaused); got != powerReady {
		t.Fatal(got)
	}
}

type pausingClient struct {
	powerTestClient
	onStart func()
}

func (p *pausingClient) Report(ctx context.Context, r *pb.ReportRequest, opts ...grpc.CallOption) (*pb.ReportResponse, error) {
	if r.GetStarted() {
		p.onStart()
	}
	return p.powerTestClient.Report(ctx, r, opts...)
}

func TestParticipationChangesDuringStart(t *testing.T) {
	for _, mode := range []string{"pause", "drain", "restricted"} {
		t.Run(mode, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "paused")
			x := &batchExecutor{}
			a := &Agent{Executor: x, ExecutionTimeout: 5 * time.Second, Power: execution.PowerPolicy{PauseFile: path, DrainPercent: 25}}
			a.power.Store(int32(powerReady))
			client := &pausingClient{onStart: func() {
				switch mode {
				case "pause":
					if err := os.WriteFile(path, nil, 0600); err != nil {
						t.Fatal(err)
					}
				case "drain":
					a.power.Store(int32(powerDrain))
				case "restricted":
					a.power.Store(int32(powerStop))
				}
			}}
			task := &pb.Assignment{TaskId: uuid.NewString(), LeaseId: uuid.NewString(), AttemptId: uuid.NewString(), FencingToken: 1, LeaseSeconds: 10, Adapter: dataset.Name, InputKey: "datasets/paused", RetryAvailable: true}
			if err := a.runAttempt(t.Context(), client, task, time.Now(), slog.Default()); err != nil {
				t.Fatal(err)
			}
			if len(x.staged) != 0 || !client.failure.GetRetryable() || client.failure.GetClassification() != pb.FailureClass_FAILURE_CLASS_POWER_POLICY {
				t.Fatal("did not yield before data access")
			}
		})
	}
}

func TestPowerDrainPublishesBeforeYield(t *testing.T) {
	task := &pb.Assignment{RetryAvailable: true, BatchPlan: &pb.BatchPlan{Version: checkpoint.Version, HeaderBytes: 2, Ends: []int64{4, 6}}}
	for _, retry := range []bool{true, false} {
		task.RetryAvailable = retry
		client := &checkpointClient{input: "v\na\nb\n"}
		executor := &batchExecutor{}
		a := &Agent{Executor: executor}
		a.power.Store(int32(powerDrain))
		result, err := a.executeBatches(t.Context(), client, task, workload.Partition{Adapter: predefined.Name}, slog.Default())
		if !slices.Equal(client.reports, []uint32{1}) || errors.Is(err, errPowerYield) != retry || (len(result.Structured) == 0) != retry {
			t.Fatal(client.reports, result, err)
		}
	}
}
