package worker

import (
	"context"
	"runtime"

	"grid.local/grid/internal/runtimeprofile"
	"grid.local/grid/internal/sandbox"
)

// Revalidate the local profile, dependencies and pinned input on replacement.
// Inventory can have aged since the scheduler's last sample. Never prepare
// missing software as a side effect of recovering an attempt.
func (a *Agent) retryReady(ctx context.Context, approval string) bool {
	if a.RuntimeInventory == nil || approval == "" {
		return false
	}
	s := a.RuntimeInventory(ctx)
	a.addLocality(ctx, &s)
	for _, p := range s.Profiles {
		if p.Status == runtimeprofile.Ready && p.ReadyApproval == approval {
			return true
		}
	}
	return false
}

// Only advertise resources for the invocation consented to by this worker.
func (a *Agent) addLocality(ctx context.Context, s *runtimeprofile.Snapshot) {
	var kind runtimeprofile.Kind
	var id, image, version, path, digest string
	var cache *sandbox.RuntimeCache
	owner := a.Offer.WorkerID
	switch {
	case a.Python != nil && a.Python.Approval.Allows(owner):
		p := a.Python.Approval
		kind, id, image, version, path, digest, cache = runtimeprofile.Python, p.ID(), p.Image, p.Version, a.Python.Bundle, p.Package, a.Python.Cache
	case a.Native != nil && a.Native.Approval.Allows(owner):
		p := a.Native.Approval
		kind, id, image, version, path, digest, cache = p.Compiler, p.ID(), p.Image, p.Version, a.Native.Bundle, p.Package, a.Native.Cache
	case a.Java != nil && a.Java.Approval.Allows(owner):
		p := a.Java.Approval
		kind, id, image, version, path, digest, cache = runtimeprofile.Java, p.ID(), p.Image, p.Version, a.Java.Bundle, p.Package, a.Java.Cache
	case a.Build != nil && a.Build.Approval.Allows(owner):
		p := a.Build.Approval
		kind, id, image, version, path, digest, cache = p.Profile, p.ID(), p.Image, p.Version, a.Build.Bundle, p.Package, a.Build.Cache
	case a.Render != nil && a.Render.Approval.Allows(owner) && a.Render.LocallyEligible():
		p := a.Render.Approval
		kind, id, image, version = runtimeprofile.Blender, p.ID(), p.Image, p.Version
	case a.Video != nil && a.Video.Approval.Allows(owner):
		p := a.Video.Approval
		kind, id, image, version = runtimeprofile.FFmpeg, p.ID(), p.Image, p.Version
	case a.Scientific != nil && a.Scientific.Approval.Allows(owner) && a.Scientific.LocallyEligible():
		p := a.Scientific.Approval
		kind, id, image, version = runtimeprofile.Scientific, p.ID(), p.Image, p.Version
	default:
		return
	}
	for i := range s.Profiles {
		p := &s.Profiles[i]
		if p.Kind != kind || p.Status != runtimeprofile.Ready || p.Architecture != runtime.GOARCH || p.ImageID != image || p.Version != version {
			continue
		}
		if digest != "" {
			size, deps, ok := cache.ObserveBundle(ctx, kind, path, digest)
			if !ok {
				return
			}
			p.ProjectBytes, p.DependencyCount = size, deps
		}
		p.ReadyApproval = id
		p.BuildCached = kind.Build() && a.Build.HasVerifiedResult()
		return
	}
}
