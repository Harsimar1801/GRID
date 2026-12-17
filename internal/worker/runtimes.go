package worker

import (
	"context"
	"log/slog"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	pb "grid.local/grid/gen/grid/v1"
	"grid.local/grid/internal/runtimeprofile"
)

// Inventory has a separate deadline and cannot interrupt heartbeats or execution.
func (a *Agent) reportRuntimes(ctx context.Context, client pb.GridServiceClient, session string, logger *slog.Logger) {
	for ctx.Err() == nil {
		check, cancel := context.WithTimeout(ctx, 15*time.Second)
		snapshot := a.RuntimeInventory(check)
		a.addLocality(check, &snapshot)
		cancel()
		if ctx.Err() != nil {
			return
		}
		req := &pb.ReportRuntimeCapabilitiesRequest{WorkerId: a.Offer.WorkerID, SessionId: session, UsedBytes: snapshot.Used, LimitBytes: snapshot.Limit}
		for _, p := range snapshot.Profiles {
			req.Profiles = append(req.Profiles, &pb.RuntimeCapability{Kind: string(p.Kind), ImageId: p.ImageID, Status: string(p.Status), Version: p.Version, SizeBytes: p.Size, ImageArchitecture: p.Architecture, ReadyApprovalSha256: p.ReadyApproval, ProjectBytes: p.ProjectBytes, DependencyCount: p.DependencyCount, BuildCached: p.BuildCached})
		}
		call, stop := context.WithTimeout(ctx, 5*time.Second)
		_, err := client.ReportRuntimeCapabilities(call, req)
		stop()
		if status.Code(err) == codes.Unimplemented {
			return
		}
		if err != nil && ctx.Err() == nil {
			logger.Warn("runtime inventory rejected", "code", status.Code(err).String())
		}
		select {
		case <-ctx.Done():
			return
		case <-a.runtimeChanged:
		case <-time.After(runtimeprofile.ReportInterval):
		}
	}
}
