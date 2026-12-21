package controller

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	pb "grid.local/grid/gen/grid/v1"
	"grid.local/grid/internal/artifact"
	"grid.local/grid/internal/checkpoint"
	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/ingest"
	"grid.local/grid/internal/transport"
	"grid.local/grid/internal/workload/videojob"
)

const videoSource = "media/v1/inputs/"

func videoKey(task, digest string) string { return "media/v1/results/" + task + "/" + digest }

func (s *Server) videoUpload(w http.ResponseWriter, r *http.Request) {
	g := s.grants(r.Context())
	if r.Method != http.MethodPost {
		method(w, "POST")
		return
	}
	p := g.VideoApproval
	if !p.Valid() {
		problem(w, 403, "PermissionDenied", "video input is not approved")
		return
	}
	if s.Datasets == nil || s.Datasets.Objects == nil {
		problem(w, 503, "Unavailable", "video storage disabled")
		return
	}
	if r.Header.Get("Content-Type") != "video/mp4" {
		problem(w, 415, "UnsupportedMediaType", "expected video/mp4")
		return
	}
	if s.packageStages.Add(1) > 2 {
		s.packageStages.Add(-1)
		problem(w, 429, "ResourceExhausted", "media transfers busy")
		return
	}
	defer s.packageStages.Add(-1)
	setDatasetDeadlines(w, true)
	f, err := os.CreateTemp("", "grid-media-*")
	if err != nil {
		problem(w, 503, "Unavailable", "media staging failed")
		return
	}
	defer os.Remove(f.Name())
	defer f.Close()
	size, err := io.Copy(f, http.MaxBytesReader(w, r.Body, videojob.MaxInput))
	var large *http.MaxBytesError
	if errors.As(err, &large) {
		problem(w, 413, "ResourceExhausted", "video exceeds size limit")
		return
	}
	if err != nil || videojob.VerifyFile(f, size, p.Input, "video.mp4") != nil {
		problem(w, 400, "InvalidArgument", "expected approved MP4 bytes")
		return
	}
	if s.Datasets.Objects.Put(r.Context(), videoSource+p.Input, f, size) != nil {
		problem(w, 503, "Unavailable", "media storage failed")
		return
	}
	response := map[string]any{"sha256": p.Input, "size_bytes": size, "status": "stored_for_isolated_validation"}
	if info, e := videojob.InspectMP4(f, size); e == nil {
		response["metadata"] = info
	}
	send(w, 201, response)
}

// Verify in private storage before releasing the first byte. Object storage
// never decides which worker may read an input or which result is visible.
func (s *Server) readVideo(ctx context.Context, key, digest, name string, size int64, dst io.Writer) error {
	f, n, err := s.openVideo(ctx, key, digest, name, size)
	if err != nil {
		return err
	}
	defer artifact.Close(f)
	if dst != nil {
		_, err = io.CopyN(dst, f, n)
	}
	return err
}

func (s *Server) openVideo(ctx context.Context, key, digest, name string, size int64) (*os.File, int64, error) {
	if s.Datasets == nil || s.Datasets.Objects == nil {
		return nil, 0, ingest.ErrInvalid
	}
	src, err := s.Datasets.Objects.Open(ctx, key)
	if err != nil {
		return nil, 0, err
	}
	defer src.Close()
	f, err := os.CreateTemp("", "grid-media-read-*")
	if err != nil {
		return nil, 0, err
	}
	limit := int64(videojob.MaxInput)
	if size > 0 {
		limit = size
	}
	n, err := io.Copy(f, io.LimitReader(src, limit+1))
	if err != nil || size > 0 && n != size || videojob.VerifyFile(f, n, digest, name) != nil {
		artifact.Close(f)
		return nil, 0, ingest.ErrIntegrity
	}
	return f, n, nil
}

func (s *Server) planVideo(w http.ResponseWriter, r *http.Request, input, approval string, policy execution.Policy) {
	g := s.grants(r.Context())
	p := g.VideoApproval
	if !p.Valid() || p.ID() != approval || input != p.Input {
		problem(w, 403, "PermissionDenied", "video invocation outside approval")
		return
	}
	key, ok := submissionKey(w, r)
	if !ok {
		return
	}
	if s.packageStages.Add(1) > 2 {
		s.packageStages.Add(-1)
		problem(w, 429, "ResourceExhausted", "media transfers busy")
		return
	}
	defer s.packageStages.Add(-1)
	source, inputSize, err := s.openVideo(r.Context(), videoSource+input, input, "video.mp4", 0)
	if err != nil {
		problem(w, 422, "InvalidInput", "upload the approved video before submission")
		return
	}
	policy.IdempotencyKey = key
	defer artifact.Close(source)
	var job string
	mode := r.URL.Query().Get("execution")
	switch mode {
	case "", "single":
		job, err = s.Jobs.SubmitVideo(r.Context(), p, policy, inputSize)
	case "auto", "parallel":
		if !p.Distributed {
			problem(w, 403, "PermissionDenied", "distributed video requires owner approval")
			return
		}
		workers, e := s.Jobs.MediaWorkers(r.Context(), p.ID(), p.CPU, p.RAM)
		if e != nil {
			rpcError(w, failure(e))
			return
		}
		count := 1
		if info, err := videojob.InspectMP4(source, inputSize); err == nil {
			count = min(info.Frames, videojob.ChooseSegments(inputSize, workers, p.CPU, p.RAM))
			if mode == "parallel" && len(workers) >= 2 && info.Frames >= 2 && inputSize <= 16<<20 {
				count = 2
			}
		}
		job, err = s.Jobs.SubmitVideoGraph(r.Context(), p, policy, inputSize, count, mode)
	default:
		problem(w, 400, "InvalidArgument", "unknown video execution mode")
		return
	}
	if err != nil {
		rpcError(w, failure(err))
		return
	}
	if s.Wake != nil {
		s.Wake()
	}
	w.Header().Set("Location", "/v1/jobs/"+job)
	reply := map[string]any{"job_id": job, "partitions": 1}
	if mode != "" && mode != "single" {
		if snapshot, e := s.Jobs.Inspect(r.Context(), job); e == nil {
			reply["partitions"] = snapshot.Partitions
		}
	}
	send(w, 201, reply)
}

func (s *Server) videoDownload(w http.ResponseWriter, r *http.Request, id string, v videojob.Result) {
	if s.packageStages.Add(1) > 2 {
		s.packageStages.Add(-1)
		problem(w, 429, "ResourceExhausted", "media transfers busy")
		return
	}
	defer s.packageStages.Add(-1)
	setDatasetDeadlines(w, true)
	started := false
	writer := inputWriter(func(data []byte) (int, error) {
		if !started {
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Header().Set("Content-Disposition", `attachment; filename="`+v.Name+`"`)
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("X-Checksum-SHA256", v.SHA256)
			w.Header().Set("Content-Length", fmt.Sprint(v.Size))
			started = true
		}
		return w.Write(data)
	})
	if err := s.readVideo(r.Context(), videoKey(id, v.SHA256), v.SHA256, v.Name, v.Size, writer); err != nil && !started {
		problem(w, 502, "IntegrityFailure", "video artifact unavailable or corrupt")
	}
}

func approvedVideoWorker(ctx context.Context, p *videojob.Approval) bool {
	id, ok := transport.Worker(ctx)
	return ok && p.Allows(id.ID) && transport.PrivateWorker(ctx, id.ID)
}

func (s *Server) CommitVideo(stream grpc.ClientStreamingServer[pb.CommitVideoRequest, pb.CommitVideoResponse]) error {
	g := s.grants(stream.Context())
	p := g.VideoApproval
	if !p.Valid() || !approvedVideoWorker(stream.Context(), p) {
		return status.Error(codes.PermissionDenied, "video worker not approved")
	}
	if s.Datasets == nil || s.Datasets.Objects == nil {
		return status.Error(codes.Unavailable, "video storage disabled")
	}
	if s.staging.Add(1) > 8 {
		s.staging.Add(-1)
		return status.Error(codes.ResourceExhausted, "media transfers busy")
	}
	defer s.staging.Add(-1)
	ctx, cancel := context.WithTimeout(stream.Context(), ingest.TransferTimeout)
	defer cancel()
	// Recv may outlive a local deadline. Returning from this handler cancels
	// the transport. Only one bounded receive is outstanding at a time.
	recv := func() (*pb.CommitVideoRequest, error) {
		type item struct {
			msg *pb.CommitVideoRequest
			err error
		}
		ch := make(chan item, 1)
		go func() { m, e := stream.Recv(); ch <- item{m, e} }()
		timer := time.NewTimer(15 * time.Second)
		defer timer.Stop()
		select {
		case r := <-ch:
			return r.msg, r.err
		case <-ctx.Done():
			return nil, status.FromContextError(ctx.Err()).Err()
		case <-s.Draining:
			return nil, status.Error(codes.Unavailable, "controller draining")
		case <-timer.C:
			return nil, status.Error(codes.DeadlineExceeded, "video stream stalled")
		}
	}
	invalid := status.Error(codes.InvalidArgument, "invalid video transfer")
	first, err := recv()
	if err == io.EOF {
		return invalid
	}
	if err != nil {
		return err
	}
	h := first.GetHeader()
	if h == nil || !validID(h.TaskId) || !validID(h.AttemptId) || !validID(h.LeaseId) || h.FencingToken < 1 || h.FencingToken > 10 {
		return invalid
	}
	v, err := p.Verify(h.Result)
	if err != nil {
		return invalid
	}
	owned := func() error {
		in, err := s.Jobs.ActiveInput(ctx, h.TaskId, h.LeaseId, h.AttemptId, h.FencingToken)
		if err != nil {
			return failure(err)
		}
		if in.Adapter != videojob.Name || in.Key != p.Input || in.Approval != p.ID() {
			return status.Error(codes.PermissionDenied, "not the approved video task")
		}
		return nil
	}
	if err = owned(); err != nil {
		return err
	}
	unavailable := status.Error(codes.Unavailable, "video storage unavailable")
	partial, err := s.uploads.take(h)
	if err != nil {
		return err
	}
	keep := false
	defer func() { s.uploads.release(h.AttemptId, keep) }()
	f, n := partial.file, partial.size
	if h.Resumable {
		if err := stream.SendHeader(metadata.Pairs("grid-upload-offset", fmt.Sprint(n))); err != nil {
			keep = true
			return err
		}
	}
	for {
		part, err := recv()
		if err == io.EOF {
			break
		}
		if err != nil {
			keep = h.Resumable && (status.Code(err) == codes.Unavailable || status.Code(err) == codes.Canceled || status.Code(err) == codes.DeadlineExceeded)
			return err
		}
		data := part.GetData()
		if len(data) == 0 || len(data) > videojob.Chunk || n+int64(len(data)) > v.Size || (len(data) < videojob.Chunk && n+int64(len(data)) != v.Size) {
			return invalid
		}
		if err = owned(); err != nil {
			return err
		}
		if _, err = f.Write(data); err != nil {
			return unavailable
		}
		n += int64(len(data))
		partial.size = n
	}
	if n != v.Size || videojob.VerifyFile(f, n, v.SHA256, v.Name) != nil {
		return invalid
	}
	if err = owned(); err != nil {
		return err
	}
	items, err := artifactSources(videojob.Name, h.Result, nil)
	if err != nil {
		return invalid
	}
	if _, err = f.Seek(0, io.SeekStart); err != nil {
		return unavailable
	}
	items = append(items, artifact.Source{Entry: mediaEntry(v), Reader: f})
	items, err = s.attachEventArtifact(ctx, h.TaskId, items)
	if err != nil {
		return unavailable
	}
	batch, err := s.stageArtifacts(ctx, h.TaskId, h.AttemptId, items)
	if errors.Is(err, artifact.ErrQuota) {
		return status.Error(codes.Unavailable, "artifact quota exceeded")
	}
	if err != nil {
		return unavailable
	}
	_, retention := s.artifactPolicy()
	// Storage alone grants no visibility. Only the immutable, fenced receipt
	// makes a task-scoped content address downloadable.
	zero := int64(0)
	if err = s.Jobs.Record(ctx, checkpoint.Report{TaskID: h.TaskId, AttemptID: h.AttemptId, LeaseID: h.LeaseId, FencingToken: h.FencingToken, Value: &zero, Structured: h.Result, ArtifactBatch: batch, ArtifactRetention: retention}); err != nil {
		s.abandonArtifacts(ctx, batch)
		return failure(err)
	}
	if s.Wake != nil {
		s.Wake()
	}
	return stream.SendAndClose(&pb.CommitVideoResponse{})
}
