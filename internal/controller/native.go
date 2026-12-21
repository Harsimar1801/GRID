package controller

import (
	"context"
	"net/http"

	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/workload/buildjob"
	"grid.local/grid/internal/workload/javajob"
	"grid.local/grid/internal/workload/nativejob"
	"grid.local/grid/internal/workload/pythonjob"
	"grid.local/grid/internal/workload/renderjob"
	"grid.local/grid/internal/workload/sciencejob"
)

func (s *Server) planApproved(w http.ResponseWriter, r *http.Request, adapter, bundle, approval string, policy execution.Policy) {
	g := s.grants(r.Context())
	var submit func(context.Context, execution.Policy) (string, error)
	mode := r.URL.Query().Get("execution")
	parallel := nativejob.Supports(adapter) || adapter == renderjob.Name || adapter == sciencejob.Name || adapter == pythonjob.Name || adapter == javajob.Name
	if mode != "" && mode != "single" && !(mode == "auto" && adapter == sciencejob.Name) && !(mode == "parallel" && parallel) {
		problem(w, 400, "InvalidArgument", "unsupported execution mode")
		return
	}
	if adapter == renderjob.Name {
		p := g.RenderApproval
		if p.Valid() && p.ID() == approval && bundle == approval {
			submit = func(ctx context.Context, policy execution.Policy) (string, error) {
				return s.Jobs.SubmitRender(ctx, p, policy, mode == "parallel")
			}
		}
	} else if adapter == sciencejob.Name {
		p := g.ScientificApproval
		if p.Valid() && p.ID() == approval && bundle == approval {
			submit = func(ctx context.Context, policy execution.Policy) (string, error) {
				if mode == "auto" {
					return s.Jobs.SubmitAdaptiveScience(ctx, p, policy)
				}
				if mode == "parallel" {
					return s.Jobs.SubmitScienceGraph(ctx, p, policy)
				}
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
	} else if adapter == pythonjob.Name {
		p := g.PythonApproval
		if mode == "parallel" && p != nil && p.Parallel.Valid() && p.Package == bundle && p.ID() == approval {
			submit = func(ctx context.Context, policy execution.Policy) (string, error) {
				return s.Jobs.SubmitParallelProject(ctx, adapter, p.Bytes(), policy)
			}
		}
	} else if adapter == javajob.Name {
		p := g.JavaApproval
		if p != nil && p.Package == bundle && p.ID() == approval {
			submit = func(ctx context.Context, policy execution.Policy) (string, error) {
				if mode == "parallel" {
					return s.Jobs.SubmitParallelProject(ctx, adapter, p.Bytes(), policy)
				}
				return s.Jobs.SubmitJava(ctx, p, policy)
			}
		}
	} else {
		p := g.NativeApproval
		if p != nil && p.Adapter == adapter && p.Package == bundle && p.ID() == approval {
			submit = func(ctx context.Context, policy execution.Policy) (string, error) {
				if mode == "parallel" {
					if p.Parallel != nil {
						return s.Jobs.SubmitParallelProject(ctx, adapter, p.Bytes(), policy)
					}
					return s.Jobs.SubmitNativeGraph(ctx, p, policy)
				}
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
	partitions := int32(1)
	if mode == "parallel" || mode == "auto" {
		if j, e := s.Jobs.Inspect(r.Context(), job); e == nil {
			partitions = j.Partitions
		}
	}
	send(w, 201, map[string]any{"job_id": job, "partitions": partitions})
}
