package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	pb "grid.local/grid/gen/grid/v1"
	"grid.local/grid/internal/artifact"
	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/runtimeprofile"
	"grid.local/grid/internal/sandbox"
	"grid.local/grid/internal/scheduler"
	"grid.local/grid/internal/storage"
	"grid.local/grid/internal/transport"
	"grid.local/grid/internal/worker"
	"grid.local/grid/internal/workload/videojob"
)

func TestVideoWorkerEndToEnd(t *testing.T) {
	image, datasetImage := os.Getenv("GRID_TEST_VIDEO_IMAGE"), os.Getenv("GRID_TEST_IMAGE_ID")
	if image == "" || datasetImage == "" {
		t.Skip("set reviewed FFmpeg and dataset images")
	}
	cfg := storageConfig(t)
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	reg, err := runtimeprofile.NewRegistry([]runtimeprofile.Profile{{Kind: runtimeprofile.FFmpeg, ImageID: image}})
	if err != nil {
		t.Fatal(err)
	}
	cache, err := sandbox.NewRuntimeCache(t.TempDir(), reg, 2<<30)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := cache.Clean(t.Context(), runtimeprofile.FFmpeg); err != nil {
			t.Error(err)
		}
	}()
	cap, err := cache.Prepare(ctx, runtimeprofile.FFmpeg, image)
	if err != nil {
		t.Fatal(err)
	}
	input, err := os.ReadFile("../../examples/video/sample.mp4")
	if err != nil {
		t.Fatal(err)
	}
	a := &videojob.Approval{Worker: "ffmpeg-owner", Input: fmt.Sprintf("%x", sha256.Sum256(input)), Image: image, Version: cap.Version,
		Operation: videojob.Operation{Kind: videojob.Frames, Count: 12, Every: 1}, CPU: 100, RAM: 512, Seconds: 50}
	cfg.VideoApproval, cfg.RuntimeProfiles = a, reg
	l := start(t, cfg)
	api := func(method, path, media string, body []byte, auth bool, want int) ([]byte, http.Header) {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, method, "http://"+l.cfg.HTTP+path, bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if auth {
			req.Header.Set("Authorization", "Bearer "+l.cfg.Token)
		}
		if media != "" {
			req.Header.Set("Content-Type", media)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != want {
			t.Fatalf("%s returned %d, want %d (%s): %v", path, resp.StatusCode, want, raw, err)
		}
		return raw, resp.Header
	}
	api("POST", "/v1/media", "video/mp4", input, false, 401)
	api("POST", "/v1/media", "text/plain", input, true, 415)
	api("POST", "/v1/media", "video/mp4", input[:64], true, 400)
	api("POST", "/v1/media", "video/mp4", input, true, 201)
	request := fmt.Sprintf(`{"version":1,"category":"video","runtime":{"adapter":{"name":"grid.video","version":1},"project_sha256":%q},"inputs":[{"kind":"video-sha256","ref":%q}]}`, a.ID(), a.Input)
	var job struct {
		ID string `json:"job_id"`
	}
	if err = l.request("POST", "/v1/workloads/specifications", request, 201, &job); err != nil {
		t.Fatal(err)
	}
	conn, err := transport.DialWorker(issue(t, l.cfg, a.Worker, true))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	unlisted, err := transport.DialWorker(issue(t, l.cfg, "other-worker", true))
	if err != nil {
		t.Fatal(err)
	}
	defer unlisted.Close()
	other := pb.NewGridServiceClient(unlisted)
	foreign, err := other.CommitVideo(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = foreign.CloseAndRecv(); status.Code(err) != codes.PermissionDenied {
		t.Fatal("unapproved stream", err)
	}
	exec, err := sandbox.NewProfile(ctx, datasetImage, 1, 512, 1, t.TempDir(), a.Worker)
	if err != nil {
		t.Fatal(err)
	}
	defer exec.Close()
	agent := &worker.Agent{Hardware: runtimeTestHost{}, Executor: exec, RuntimeInventory: cache.Discover, Video: &sandbox.Video{Cache: cache, Approval: a}, Connection: conn,
		Offer: scheduler.Offer{WorkerID: a.Worker, CPU: 1, MemoryMiB: 512}, MaxConcurrentTasks: 1, ExecutionTimeout: 55 * time.Second}
	work, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { defer close(done); agent.Run(work) }()
	defer func() { stop(); <-done }()
	var task execution.Task
	for {
		var tasks []execution.Task
		if err = l.request("GET", "/v1/jobs/"+job.ID+"/tasks", "", 200, &tasks); err != nil || len(tasks) != 1 {
			t.Fatal("single task", err)
		}
		task = tasks[0]
		if task.State == execution.Completed {
			break
		}
		if ctx.Err() != nil || task.State == execution.Failed {
			t.Fatal("task", task.State, ctx.Err())
		}
		time.Sleep(100 * time.Millisecond)
	}
	if task.VideoPercent == nil || *task.VideoPercent != 100 {
		t.Fatal("progress should reach 100 at commit")
	}
	path := "/v1/tasks/" + task.ID
	raw, _ := api("GET", path+"/result", "", nil, true, 200)
	r, err := a.Verify(raw)
	if err != nil {
		t.Fatal(err)
	}
	download := path + "/artifacts/" + r.Name
	api("GET", download, "", nil, false, 401)
	data, headers := api("GET", download, "", nil, true, 200)
	frames, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || len(frames.File) != 12 || len(data) <= videojob.Chunk || headers.Get("X-Checksum-SHA256") != r.SHA256 ||
		fmt.Sprintf("%x", sha256.Sum256(data)) != r.SHA256 {
		t.Fatal("incorrect download", err)
	}
	req, err := http.NewRequestWithContext(ctx, "GET", "http://"+l.cfg.HTTP+download, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+l.cfg.Token)
	req.Header.Set("Range", "bytes=1234-")
	req.Header.Set("If-Range", headers.Get("ETag"))
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	suffix, err := io.ReadAll(res.Body)
	res.Body.Close()
	if err != nil || res.StatusCode != 206 || !bytes.Equal(suffix, data[1234:]) || res.Header.Get("X-Checksum-SHA256") != r.SHA256 {
		t.Fatal("artifact suffix", err, res.StatusCode)
	}
	objects, err := storage.Connect(cfg.Objects)
	if err != nil {
		t.Fatal(err)
	}
	db := credentialStore(t, cfg)
	registerArtifactCleanup(t, db, objects)
	manifestPath := "/v1/jobs/" + job.ID + "/tasks/" + task.ID + "/artifacts"
	api("GET", manifestPath, "", nil, false, 401)
	api("GET", "/v1/jobs/"+uuid.NewString()+"/tasks/"+task.ID+"/artifacts/media", "", nil, true, 404)
	rawManifest, _ := api("GET", manifestPath, "", nil, true, 200)
	var manifest artifact.Manifest
	if err = json.Unmarshal(rawManifest, &manifest); err != nil || manifest.Job != job.ID || manifest.Task != task.ID || len(manifest.Entries) < 2 || bytes.Contains(rawManifest, []byte("artifacts/v1/")) {
		t.Fatal("invalid manifest", err)
	}
	_, batch, err := db.ArtifactManifest(ctx, job.ID, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	key := artifact.Key(batch, "media")
	if os.Getenv(measureRuntime) == "true" {
		started := time.Now()
		verified, metadata := api("GET", manifestPath+"/media", "", nil, true, 200)
		elapsed := time.Since(started)
		if !bytes.Equal(verified, data) || metadata.Get("X-Checksum-SHA256") != r.SHA256 {
			t.Fatal("managed download changed")
		}
		var publish, committed time.Time
		err := db.Pool.QueryRow(ctx, `SELECT p.entered_at,c.entered_at FROM tasks t
 JOIN runtime_stages p ON p.attempt_id=t.attempt_id AND p.stage='publish'
 JOIN runtime_stages c ON c.attempt_id=t.attempt_id AND c.stage='committed'
 WHERE t.id=$1`, task.ID).Scan(&publish, &committed)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("timing media publish_to_commit=%s artifact_download=%s bytes=%d", committed.Sub(publish), elapsed, len(verified))
	}
	data[len(data)-1] ^= 1
	if err = objects.Put(ctx, key, bytes.NewReader(data), int64(len(data))); err != nil {
		t.Fatal(err)
	}
	body, _ := api("GET", manifestPath+"/media", "", nil, true, 502)
	if !json.Valid(body) {
		t.Fatal("corrupt object should return a JSON error")
	}
	header := &pb.VideoHeader{TaskId: task.ID, Result: raw}
	if err = db.Pool.QueryRow(ctx, "SELECT id,lease_id,ordinal FROM task_attempts WHERE task_id=$1", task.ID).Scan(&header.AttemptId, &header.LeaseId, &header.FencingToken); err != nil {
		t.Fatal(err)
	}
	stale, err := pb.NewGridServiceClient(conn).CommitVideo(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err = stale.Send(&pb.CommitVideoRequest{Part: &pb.CommitVideoRequest_Header{Header: header}}); err != nil && err != io.EOF {
		t.Fatal(err)
	}
	if _, err = stale.CloseAndRecv(); status.Code(err) != codes.FailedPrecondition {
		t.Fatal("accepted upload for closed attempt", err)
	}
	if _, err = db.Pool.Exec(ctx, "UPDATE artifact_publications SET expires_at=now()-interval '1 hour' WHERE id=$1", batch); err != nil {
		t.Fatal(err)
	}
	api("GET", manifestPath, "", nil, true, 410)
	api("GET", download, "", nil, true, 410)
	if _, err = db.PurgeArtifacts(ctx, objects); err != nil {
		t.Fatal(err)
	}
	if _, err = objects.Size(ctx, key); err == nil {
		t.Fatal("expired media still in object storage")
	}
	api("GET", manifestPath, "", nil, true, 410)
}
