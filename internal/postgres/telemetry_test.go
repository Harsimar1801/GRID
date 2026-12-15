package postgres

import (
	"encoding/json"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	pb "grid.local/grid/gen/grid/v1"
	"grid.local/grid/internal/controller"
)

func TestTelemetrySessionAndPresence(t *testing.T) {
	s := database(t)
	srv := controller.Server{Jobs: s}
	ctx := t.Context()
	old := registered(t, s, "probe")
	current := registered(t, s, "probe")
	req := &pb.ReportTelemetryRequest{WorkerId: "probe", SessionId: old.SessionID, Profile: &pb.HardwareProfile{
		CpuArchitecture: "amd64", OperatingSystem: "test", BatteryPercent: proto.Uint32(0), Charging: proto.Bool(false),
		Limits: &pb.ContributionLimits{CpuSlots: 2, MemoryMib: 128, ConcurrentTasks: 4},
	}}
	if _, err := srv.ReportTelemetry(ctx, req); status.Code(err) != codes.FailedPrecondition {
		t.Fatal(err)
	}
	req.SessionId = current.SessionID
	req.Profile.CpuUtilizationPercent = proto.Float64(101)
	if _, err := srv.ReportTelemetry(ctx, req); status.Code(err) != codes.InvalidArgument {
		t.Fatal(err)
	}
	req.Profile.CpuUtilizationPercent = nil
	if _, err := srv.ReportTelemetry(ctx, req); err != nil {
		t.Fatal(err)
	}
	rows, err := s.Workers(ctx)
	if err != nil || len(rows) != 1 || rows[0].TelemetryReceivedAt == nil {
		t.Fatal(rows, err)
	}
	got := map[string]json.RawMessage{}
	if err := json.Unmarshal(rows[0].HardwareProfile, &got); err != nil {
		t.Fatal(err)
	}
	if string(got["battery_percent"]) != "0" || string(got["charging"]) != "false" || got["cpu_utilization_percent"] != nil {
		t.Fatal(string(rows[0].HardwareProfile))
	}
	if err := s.Unregister(ctx, "probe", current.SessionID); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.ReportTelemetry(ctx, req); status.Code(err) != codes.FailedPrecondition {
		t.Fatal(err)
	}
}
