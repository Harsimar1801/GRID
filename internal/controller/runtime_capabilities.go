package controller

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	pb "grid.local/grid/gen/grid/v1"
	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/runtimeprofile"
	"grid.local/grid/internal/scheduler"
	"grid.local/grid/internal/transport"
)

func (s *Server) ReportRuntimeCapabilities(ctx context.Context, r *pb.ReportRuntimeCapabilitiesRequest) (*pb.ReportRuntimeCapabilitiesResponse, error) {
	if !transport.PrivateWorker(ctx, r.GetWorkerId()) {
		return nil, status.Error(codes.PermissionDenied, "private authenticated worker required")
	}
	if !validID(r.GetSessionId()) || len(r.GetProfiles()) > runtimeprofile.MaxProfiles {
		return nil, status.Error(codes.InvalidArgument, "invalid runtime inventory")
	}
	snapshot := runtimeprofile.Snapshot{Profiles: make([]runtimeprofile.Capability, 0, len(r.Profiles)), Used: r.UsedBytes, Limit: r.LimitBytes}
	for _, p := range r.Profiles {
		snapshot.Profiles = append(snapshot.Profiles, runtimeprofile.Capability{
			Profile:      runtimeprofile.Profile{Kind: runtimeprofile.Kind(p.GetKind()), ImageID: p.GetImageId()},
			Architecture: p.GetImageArchitecture(), ReadyApproval: p.GetReadyApprovalSha256(), ProjectBytes: p.GetProjectBytes(), DependencyCount: p.GetDependencyCount(), BuildCached: p.GetBuildCached(),
			Status: runtimeprofile.Status(p.GetStatus()), Version: p.GetVersion(), Size: p.GetSizeBytes(),
		})
	}
	if !snapshot.Valid() {
		return nil, status.Error(codes.InvalidArgument, "invalid runtime inventory")
	}
	reg := s.registry(ctx)
	for _, p := range snapshot.Profiles {
		approved, ok := reg.Find(p.Kind)
		if !ok || p.Profile != approved {
			return nil, status.Error(codes.PermissionDenied, "runtime profile is not approved")
		}
	}
	raw, err := json.Marshal(snapshot)
	if err == nil {
		err = s.Jobs.SaveRuntimeCapabilities(ctx, r.WorkerId, r.SessionId, raw)
	}
	if err != nil {
		return nil, failure(err)
	}
	return &pb.ReportRuntimeCapabilitiesResponse{}, nil
}

func (s *Server) approvedRuntimes(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		method(w, http.MethodGet)
		return
	}
	send(w, 200, s.registry(r.Context()).Profiles())
}

func (s *Server) workerRuntimes(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		method(w, http.MethodGet)
		return
	}
	id := r.PathValue("id")
	if !scheduler.ValidID(id) {
		problem(w, 400, "InvalidArgument", "invalid worker id")
		return
	}
	observation, err := s.Jobs.RuntimeCapabilities(r.Context(), id)
	if errors.Is(err, execution.ErrWorkerMissing) {
		problem(w, 404, "NotFound", "worker not found")
		return
	}
	if err != nil {
		rpcError(w, failure(err))
		return
	}
	// A changed controller allowlist may retire observations made earlier.
	reg := s.registry(r.Context())
	approved := observation.Profiles[:0]
	for _, cap := range observation.Profiles {
		if profile, ok := reg.Find(cap.Kind); ok && profile == cap.Profile {
			approved = append(approved, cap)
		}
	}
	observation.Profiles = approved
	send(w, 200, observation)
}

func (s *Server) registry(ctx context.Context) runtimeprofile.Registry {
	if s.Reviews == nil {
		return s.RuntimeProfiles
	}
	extra, e := s.Reviews.Profiles(ctx)
	if e != nil {
		return s.RuntimeProfiles
	}
	pins := s.RuntimeProfiles.Profiles()
	for _, p := range extra {
		if _, exists := s.RuntimeProfiles.Find(p.Kind); !exists {
			pins = append(pins, p)
		}
	}
	reg, e := runtimeprofile.NewRegistry(pins)
	if e != nil {
		return s.RuntimeProfiles
	}
	return reg
}

func (s *Server) approveProfile(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		method(w, http.MethodPost)
		return
	}
	var pin runtimeprofile.Profile
	if s.Reviews == nil || decodeSubmission(w, r, 512, &pin) != nil || !pin.Kind.Valid() || !runtimeprofile.ValidImageID(pin.ImageID) {
		problem(w, 400, "InvalidArgument", "Choose a supported profile and a full local image ID.")
		return
	}
	if _, exists := s.RuntimeProfiles.Find(pin.Kind); exists || s.Reviews.AddProfile(r.Context(), pin) != nil {
		problem(w, 409, "Conflict", "Cannot replace an approved image. Refresh the registry.")
		return
	}
	send(w, 201, pin)
}
