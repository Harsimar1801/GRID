package controller

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"slices"
	"time"

	"github.com/google/uuid"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	pb "grid.local/grid/gen/grid/v1"
	"grid.local/grid/internal/projectbundle"
	"grid.local/grid/internal/review"
	"grid.local/grid/internal/runtimeprofile"
	"grid.local/grid/internal/transport"
	"grid.local/grid/internal/workload/buildjob"
	"grid.local/grid/internal/workload/javajob"
	"grid.local/grid/internal/workload/nativejob"
	"grid.local/grid/internal/workload/pythonjob"
	"grid.local/grid/internal/workload/renderjob"
	"grid.local/grid/internal/workload/sciencejob"
	"grid.local/grid/internal/workload/videojob"
)

type ReviewStore interface {
	AddProfile(context.Context, runtimeprofile.Profile) error
	Profiles(context.Context) ([]runtimeprofile.Profile, error)
	CanDownload(context.Context, string, string) error
	Reviews(context.Context, bool) ([]review.Record, error)
	ChangeReview(context.Context, review.Record, string) error
	Retired(context.Context, []string) ([]string, error)
}
type grants struct {
	PythonApproval     *pythonjob.Approval
	JavaApproval       *javajob.Approval
	NativeApproval     *nativejob.Approval
	BuildApproval      *buildjob.Approval
	ScientificApproval *sciencejob.Approval
	VideoApproval      *videojob.Approval
	RenderApproval     *renderjob.Approval
	ids                map[string]string
	legacy             []review.Record
}

func (s *Server) grants(ctx context.Context) grants {
	g := grants{PythonApproval: s.PythonApproval, JavaApproval: s.JavaApproval, NativeApproval: s.NativeApproval, BuildApproval: s.BuildApproval, ScientificApproval: s.ScientificApproval, VideoApproval: s.VideoApproval, RenderApproval: s.RenderApproval}
	if s.Reviews == nil {
		return g
	}
	ids := []string{s.PythonApproval.ID(), s.JavaApproval.ID(), s.NativeApproval.ID(), s.BuildApproval.ID(), s.ScientificApproval.ID(), s.VideoApproval.ID(), s.RenderApproval.ID()}
	retired, e := s.Reviews.Retired(ctx, ids)
	if e != nil {
		return grants{}
	}
	rows, e := s.Reviews.Reviews(ctx, false)
	if e != nil {
		return grants{}
	}
	g.ids = map[string]string{}
	keep := func(category, id, worker string) bool {
		if slices.Contains(retired, id) {
			return false
		}
		g.legacy = append(g.legacy, review.Record{ID: id, Digest: id, Category: category, Worker: worker, Status: "configured"})
		return true
	}
	if p := g.PythonApproval; p != nil && !keep("python", p.ID(), p.Worker) {
		g.PythonApproval = nil
	}
	if p := g.JavaApproval; p != nil && !keep("java", p.ID(), p.Worker) {
		g.JavaApproval = nil
	}
	if p := g.NativeApproval; p != nil && !keep("native", p.ID(), p.Worker) {
		g.NativeApproval = nil
	}
	if p := g.BuildApproval; p != nil && !keep("build", p.ID(), p.Worker) {
		g.BuildApproval = nil
	}
	if p := g.ScientificApproval; p != nil && !keep("scientific", p.ID(), p.Worker) {
		g.ScientificApproval = nil
	}
	if p := g.VideoApproval; p != nil && !keep("video", p.ID(), p.Worker) {
		g.VideoApproval = nil
	}
	if p := g.RenderApproval; p != nil && slices.Contains(retired, p.ID()) {
		g.RenderApproval = nil
	}
	reg := s.registry(ctx)
	for _, r := range rows {
		d, err := r.Check(reg)
		if err != nil || r.Status != "approved" {
			continue
		}
		g.ids[d.ID()] = r.ID
		switch p := d.Invocation.(type) {
		case *pythonjob.Approval:
			g.PythonApproval = p
		case *javajob.Approval:
			g.JavaApproval = p
		case *nativejob.Approval:
			g.NativeApproval = p
		case *buildjob.Approval:
			g.BuildApproval = p
		case *sciencejob.Approval:
			g.ScientificApproval = p
		case *videojob.Approval:
			g.VideoApproval = p
		}
	}
	return g
}

// The operator can propose an invocation and withdraw it, never decide as owner.
func (s *Server) approvalRequests(w http.ResponseWriter, r *http.Request) {
	if s.Reviews == nil {
		problem(w, 503, "Unavailable", "Approval storage unavailable")
		return
	}
	ctx := r.Context()
	switch r.Method {
	case "GET":
		rows, e := s.Reviews.Reviews(ctx, true)
		if e != nil {
			problem(w, 503, "Unavailable", "Cannot read approvals")
			return
		}
		send(w, 200, review.Inventory{Profiles: s.registry(ctx).Profiles(), Requests: append(append([]review.Record{}, s.grants(ctx).legacy...), rows...)})
	case "POST":
		var input struct {
			Category string          `json:"category"`
			Config   json.RawMessage `json:"config"`
			Withdraw string          `json:"withdraw"`
			Digest   string          `json:"digest"`
		}
		if decodeSubmission(w, r, 16384, &input) != nil {
			problem(w, 400, "InvalidArgument", "Invalid request")
			return
		}
		legacy := s.grants(ctx).legacy
		if input.Withdraw != "" {
			rec := review.Record{ID: input.Withdraw, Digest: input.Digest}
			action := "revoked"
			for _, p := range legacy {
				if p.ID == input.Withdraw && p.Digest == input.Digest {
					rec = p
					rec.ID = uuid.NewString()
					action = "retire"
				}
			}
			if !validID(rec.ID) || !projectbundle.ValidDigest(rec.Digest) || s.Reviews.ChangeReview(ctx, rec, action) != nil {
				problem(w, 409, "Conflict", "Approval changed. Refresh before withdrawing.")
				return
			}
			send(w, 200, map[string]bool{"withdrawn": true})
			return
		}
		d, err := review.Parse(input.Category, input.Config)
		if err != nil {
			problem(w, 400, "InvalidArgument", "Check the runtime version, operation, timeouts and resource limits.")
			return
		}
		for _, p := range legacy {
			if p.Category == input.Category {
				problem(w, 409, "Conflict", "Revoke the configured invocation first.")
				return
			}
		}
		p, ok := s.registry(ctx).Find(d.Profile.Kind)
		if !ok || p != d.Profile {
			problem(w, 403, "PermissionDenied", "Choose a controller-approved image.")
			return
		}
		rec := review.Record{ID: uuid.NewString(), Category: input.Category, Config: d.Bytes(), Worker: d.Worker, Digest: d.ID(), Status: "pending"}
		if d.Package != "" {
			err = s.reviewPackage(ctx, d, func(_ *os.File, m projectbundle.Manifest, n int64) error { rec.Manifest = &m; rec.Size = n; return nil })
			if err != nil {
				problem(w, 400, "InvalidArgument", "Upload a verified ZIP for this profile and retry.")
				return
			}
		}
		if s.Reviews.ChangeReview(ctx, rec, "request") != nil {
			problem(w, 409, "Conflict", "Check enrollment and withdraw any open request for this category.")
			return
		}
		send(w, 201, rec)
	default:
		method(w, "GET, POST")
	}
}

func (s *Server) reviewPackage(ctx context.Context, d review.Details, consume func(*os.File, projectbundle.Manifest, int64) error) error {
	if s.Datasets == nil || s.Datasets.Objects == nil || d.Package == "" {
		return review.Invalid
	}
	defer s.packageStages.Add(-1)
	if s.packageStages.Add(1) > 2 {
		return review.Invalid
	}
	src, e := s.Datasets.Objects.Open(ctx, "project-packages/v1/"+d.Package)
	if e != nil {
		return e
	}
	defer src.Close()
	f, e := os.CreateTemp("", "grid-review-*")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	defer f.Close()
	n, sum, e := projectbundle.Stage(f, src)
	if e != nil || sum != d.Package {
		return review.Invalid
	}
	m, e := projectbundle.Inspect(f, n)
	if e != nil || m.Runtime != d.Profile.Kind {
		return review.Invalid
	}
	if _, e = f.Seek(0, 0); e != nil {
		return e
	}
	return consume(f, m, n)
}

var deniedReview = status.Error(codes.PermissionDenied, "Review unavailable. Check enrollment and refresh requests.")

func (s *Server) ownerReview(ctx context.Context, worker, id, digest string) (review.Record, error) {
	if s.Reviews == nil || !transport.PrivateWorker(ctx, worker) || !validID(id) || !projectbundle.ValidDigest(digest) {
		return review.Record{}, deniedReview
	}
	rows, e := s.Reviews.Reviews(ctx, true)
	if e == nil {
		for _, r := range rows {
			if r.ID == id && r.Worker == worker && r.Digest == digest && (r.Status == "pending" || r.Status == "approved") {
				return r, nil
			}
		}
	}
	return review.Record{}, deniedReview
}
func (s *Server) ReviewWorkloads(ctx context.Context, q *pb.ReviewWorkloadsRequest) (*pb.ReviewWorkloadsResponse, error) {
	if s.Reviews == nil || !transport.PrivateWorker(ctx, q.WorkerId) {
		return nil, deniedReview
	}
	if q.Decision != "" {
		if !slices.Contains([]string{"approved", "rejected", "revoked"}, q.Decision) {
			return nil, deniedReview
		}
		r, e := s.ownerReview(ctx, q.WorkerId, q.RequestId, q.ApprovalSha256)
		if e != nil {
			return nil, e
		}
		if _, e = r.Check(s.registry(ctx)); q.Decision == "approved" && e != nil {
			return nil, deniedReview
		}
		if s.Reviews.ChangeReview(ctx, r, q.Decision) != nil {
			return nil, deniedReview
		}
	}
	rows, e := s.Reviews.Reviews(ctx, true)
	if e != nil {
		return nil, deniedReview
	}
	b, e := json.Marshal(review.Inventory{Profiles: s.registry(ctx).Profiles(), Requests: rows})
	if e != nil {
		return nil, deniedReview
	}
	return &pb.ReviewWorkloadsResponse{InventoryJson: b}, nil
}
func (s *Server) DownloadReview(q *pb.DownloadReviewRequest, stream grpc.ServerStreamingServer[pb.DownloadReviewResponse]) error {
	ctx, cancel := context.WithTimeout(stream.Context(), 45*time.Second)
	defer cancel()
	r, e := s.ownerReview(ctx, q.WorkerId, q.RequestId, q.ApprovalSha256)
	if e != nil {
		return e
	}
	d, e := r.Check(s.registry(ctx))
	if e != nil || r.Status != "approved" {
		return deniedReview
	}
	e = s.reviewPackage(ctx, d, func(f *os.File, _ projectbundle.Manifest, size int64) error {
		if q.Offset > uint64(size) {
			return review.Invalid
		}
		if _, err := f.Seek(int64(q.Offset), io.SeekStart); err != nil {
			return err
		}
		offset := q.Offset
		for {
			b := make([]byte, 128<<10)
			n, err := f.Read(b)
			if err == io.EOF {
				return nil
			}
			if err != nil {
				return err
			}
			if err = s.Reviews.CanDownload(ctx, q.RequestId, q.ApprovalSha256); err != nil {
				return err
			}
			sent := make(chan error, 1)
			position := offset
			msg := &pb.DownloadReviewResponse{Data: b[:n], Offset: &position}
			offset += uint64(n)
			go func() { sent <- stream.Send(msg) }()
			select {
			case err = <-sent:
				if err != nil {
					return err
				}
			case <-ctx.Done():
				return ctx.Err()
			case <-s.Draining:
				return deniedReview
			}
		}
	})
	if e != nil {
		return deniedReview
	}
	return nil
}
