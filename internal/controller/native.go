package controller

import (
	"context"
	"net/http"

	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/workload/buildjob"
	"grid.local/grid/internal/workload/javajob"
	"grid.local/grid/internal/workload/sciencejob"
)

func (s *Server) planApproved(w http.ResponseWriter, r *http.Request, adapter, bundle, approval string, policy execution.Policy) {
	g := s.grants(r.Context())
	var submit func(context.Context, execution.Policy) (string, error)
	if adapter == sciencejob.Name {
		p := g.ScientificApproval
		if p.Valid() && p.ID() == approval && bundle == approval {
			submit = func(ctx context.Context, policy execution.Policy) (string, error) {
				return s.Jobs.SubmitScientific(ctx, p, policy)
			}
		}
	} else if adapter == buildjob.Name {
		p := g.BuildApproval
		if p.Valid() && p.Package == bundle && p.ID() == approval {
			submit = func(ctx context.Context, policy execution.Policy) (string, error) {
				return s.Jobs.SubmitBuild(ctx, p, policy)
			}
		}
	} else if adapter == javajob.Name {
		p := g.JavaApproval
		if p != nil && p.Package == bundle && p.ID() == approval {
			submit = func(ctx context.Context, policy execution.Policy) (string, error) {
				return s.Jobs.SubmitJava(ctx, p, policy)
			}
		}
	} else {
		p := g.NativeApproval
		if p != nil && p.Adapter == adapter && p.Package == bundle && p.ID() == approval {
			submit = func(ctx context.Context, policy execution.Policy) (string, error) {
				return s.Jobs.SubmitNative(ctx, p, policy)
			}
		}
	}
	if submit == nil {
		problem(w, 403, "PermissionDenied", "invocation is outside controller approval")
		return
	}
	key, ok := submissionKey(w, r)
	if !ok {
		return
	}
	policy.IdempotencyKey = key
	job, err := submit(r.Context(), policy)
	if err != nil {
		rpcError(w, failure(err))
		return
	}
	if s.Wake != nil {
		s.Wake()
	}
	w.Header().Set("Location", "/v1/jobs/"+job)
	send(w, 201, map[string]any{"job_id": job, "partitions": 1})
}
