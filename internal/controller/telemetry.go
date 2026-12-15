package controller

import (
	"context"
	"math"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"

	pb "grid.local/grid/gen/grid/v1"
	"grid.local/grid/internal/scheduler"
)

func (s *Server) ReportTelemetry(ctx context.Context, req *pb.ReportTelemetryRequest) (*pb.ReportTelemetryResponse, error) {
	if !scheduler.ValidID(req.GetWorkerId()) || !validID(req.GetSessionId()) || !validProfile(req.GetProfile()) {
		return nil, status.Error(codes.InvalidArgument, "invalid hardware telemetry")
	}
	data, err := (protojson.MarshalOptions{UseProtoNames: true}).Marshal(req.Profile)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid hardware telemetry")
	}
	if err := s.Jobs.SaveTelemetry(ctx, req.WorkerId, req.SessionId, data); err != nil {
		return nil, failure(err)
	}
	if s.RefreshETA != nil && req.Profile.GetPowerParticipation() != pb.PowerParticipation_POWER_PARTICIPATION_UNSPECIFIED {
		s.RefreshETA()
	}
	return &pb.ReportTelemetryResponse{}, nil
}

func validProfile(p *pb.HardwareProfile) bool {
	if p == nil || p.Limits == nil {
		return false
	}
	l := p.Limits
	if l.CpuSlots < 1 || l.CpuSlots > 1024 || l.MemoryMib < 64 || l.MemoryMib > 4096 || l.ConcurrentTasks < 1 || l.ConcurrentTasks > 1024 {
		return false
	}
	if p.CpuArchitecture == "" || len(p.CpuArchitecture) > 32 || p.OperatingSystem == "" || len(p.OperatingSystem) > 64 || len(p.GetCpuModel()) > 512 {
		return false
	}
	if p.PhysicalCores != nil && p.LogicalCores != nil && *p.PhysicalCores > *p.LogicalCores {
		return false
	}
	if p.RamTotalBytes != nil && p.RamAvailableBytes != nil && *p.RamAvailableBytes > *p.RamTotalBytes {
		return false
	}
	if p.CpuUtilizationPercent != nil {
		v := *p.CpuUtilizationPercent
		if math.IsNaN(v) || v < 0 || v > 100 {
			return false
		}
	}
	if p.GetBatteryPercent() > 100 || len(p.Gpus.GetDevices()) > 32 ||
		p.GetPowerParticipation() < pb.PowerParticipation_POWER_PARTICIPATION_UNSPECIFIED ||
		p.GetPowerParticipation() > pb.PowerParticipation_POWER_PARTICIPATION_PAUSED {
		return false
	}
	for _, gpu := range p.Gpus.GetDevices() {
		if gpu == nil || len(gpu.GetModel()) > 512 || len(gpu.GetVendorId()) > 64 || len(gpu.GetDeviceId()) > 64 {
			return false
		}
	}
	return true
}
