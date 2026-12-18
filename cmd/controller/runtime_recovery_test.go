package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"runtime"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	pb "grid.local/grid/gen/grid/v1"
	"grid.local/grid/internal/workload"
	"grid.local/grid/internal/workload/pythonjob"
)

// The two peers script the agent RPCs. The controller, TLS, storage and
// database are real. This test stops before running any submitted program.
func TestRuntimeRecoveryInterruptedInput(t *testing.T) {
	cfg := storageConfig(t)
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	// Larger than one gRPC chunk, within the fixture's 80 KiB file cap.
	data := bytes.Repeat([]byte("immutable input\n"), 4900)
	a := &pythonjob.Approval{Worker: "input-first", Package: strings.Repeat("b", 64), Image: "sha256:" + strings.Repeat("a", 64), Version: "3.13.2", Input: fmt.Sprintf("%x", sha256.Sum256(data)), Args: []string{}, CPU: 50, RAM: 128, Seconds: 30}
	a.AdditionalWorkers = []string{"input-next"}
	cfg.PythonApproval = a
	cfg.RuntimeProfiles = runtimeRegistry(t, a.Image)
	b := benchCluster{live: start(t, cfg), db: credentialStore(t, cfg)}
	defer b.clean(t)
	path := b.upload(t, benchCase{Format: "text", Files: []benchFile{{"data.txt", data}}})
	spec := fmt.Sprintf(`{"version":1,"category":"python","runtime":{"adapter":{"name":"grid.python","version":1},"project_sha256":%q},"inputs":[{"kind":"dataset","ref":%q}],"retry":{"max_attempts":2,"side_effect_free":true}}`, a.ID(), strings.TrimPrefix(path, "/v1/datasets/"))
	var job struct {
		ID string `json:"job_id"`
	}
	legacy := fmt.Sprintf(`{"runtime":"grid.python.v1","dataset_id":%q,"project_sha256":%q,"policy":{"max_attempts":2}}`, strings.TrimPrefix(path, "/v1/datasets/"), a.ID())
	if e := b.request("POST", "/v1/workloads", legacy, 400, nil); e != nil {
		t.Fatal(e)
	}
	if e := b.request("POST", "/v1/workloads/specifications", spec, 201, &job); e != nil {
		t.Fatal(e)
	}
	var got workload.Specification
	if e := b.request("GET", "/v1/jobs/"+job.ID+"/workload", "", 200, &got); e != nil || got.Recovery == nil || got.Recovery.Class != workload.Restartable {
		t.Fatal("policy", e)
	}
	var old pb.GridServiceClient
	var stale *pb.FetchInputRequest
	for index, id := range []string{a.Worker, "input-next"} {
		client := workerClient(t, issue(t, b.cfg, id, true))
		reg, e := client.RegisterWorker(ctx, registration(id))
		if e != nil {
			t.Fatal(e)
		}
		if e = b.db.SaveTelemetry(ctx, id, reg.SessionId, []byte(fmt.Sprintf(`{"cpu_architecture":%q,"logical_cores":4,"storage_available_bytes":"1073741824","ram_available_bytes":"1073741824","limits":{"cpu_slots":1,"memory_mib":128,"concurrent_tasks":1}}`, runtime.GOARCH))); e != nil {
			t.Fatal(e)
		}
		offer := &pb.ClaimRequest{WorkerId: id, SessionId: reg.SessionId, SupportsFencing: true, PredefinedOperations: true, ProjectSha256: a.ID(), CpuSlots: 1, MemoryMib: 128}
		if index == 1 {
			if res, e := client.Claim(ctx, offer); e != nil || res.GetAssignment() != nil {
				t.Fatal("unprepared worker admitted", e)
			}
		}
		profile := &pb.RuntimeCapability{Kind: "python", ImageId: a.Image, ImageArchitecture: runtime.GOARCH, ReadyApprovalSha256: a.ID(), ProjectBytes: 1024, Status: "ready", Version: a.Version, SizeBytes: 100}
		if _, e = client.ReportRuntimeCapabilities(ctx, &pb.ReportRuntimeCapabilitiesRequest{WorkerId: id, SessionId: reg.SessionId, Profiles: []*pb.RuntimeCapability{profile}, UsedBytes: 100, LimitBytes: 200}); e != nil {
			t.Fatal(e)
		}
		res, e := client.Claim(ctx, offer)
		if e != nil || res.GetAssignment() == nil || res.Assignment.FencingToken != uint32(index+1) {
			t.Fatal("claim", index, e)
		}
		l := res.Assignment
		r := &pb.ReportRequest{TaskId: l.TaskId, LeaseId: l.LeaseId, AttemptId: l.AttemptId, FencingToken: l.FencingToken, Outcome: &pb.ReportRequest_Started{Started: true}}
		if _, e = client.Report(ctx, r); e != nil {
			t.Fatal(e)
		}
		req := &pb.FetchInputRequest{TaskId: l.TaskId, LeaseId: l.LeaseId, AttemptId: l.AttemptId, FencingToken: l.FencingToken}
		streamCtx, stop := context.WithCancel(ctx)
		defer stop()
		stream, e := client.FetchInput(streamCtx, req)
		if e != nil {
			t.Fatal(e)
		}
		if index == 0 {
			old, stale = client, req
			first, e := stream.Recv()
			if e != nil || len(first.Data) == 0 || len(first.Data) >= len(data) {
				t.Fatal("partial transfer", e)
			}
			stop()
			// A new stream under the same live lease can continue from an
			// arbitrary byte without repeating the prefix. Reuse this offset
			// later to confirm the superseded attempt cannot resume.
			cursor := uint64(len(first.Data) - 1)
			req.Offset = &cursor
			resumed, err := client.FetchInput(ctx, req)
			if err != nil {
				t.Fatal(err)
			}
			sum := sha256.Sum256(data)
			pos := int(cursor)
			for {
				chunk, err := resumed.Recv()
				if err != nil || chunk.Offset == nil || chunk.GetOffset() != uint64(pos) {
					t.Fatal("bad position", err)
				}
				if len(chunk.FinalSha256) > 0 {
					if pos != len(data) || !bytes.Equal(chunk.FinalSha256, sum[:]) {
						t.Fatal("bad receipt")
					}
					if _, e := resumed.Recv(); e != io.EOF {
						t.Fatal("unexpected trailing bytes", e)
					}
					break
				}
				if len(chunk.Data) == 0 || !bytes.HasPrefix(data[pos:], chunk.Data) {
					t.Fatal("wrong suffix")
				}
				pos += len(chunk.Data)
			}
			r.Outcome = &pb.ReportRequest_Failure{Failure: &pb.Failure{Retryable: true, Classification: pb.FailureClass_FAILURE_CLASS_TRANSFER}}
			if _, e = client.Report(ctx, r); e != nil {
				t.Fatal(e)
			}
			if _, e = client.UnregisterWorker(ctx, &pb.UnregisterWorkerRequest{WorkerId: id, SessionId: reg.SessionId}); e != nil {
				t.Fatal(e)
			}
			time.Sleep(1100 * time.Millisecond)
			continue
		}
		if stale.TaskId != req.TaskId || stale.AttemptId == req.AttemptId {
			t.Fatal("invalid recovery identity")
		}
		previous, e := old.FetchInput(ctx, stale)
		if e == nil {
			_, e = previous.Recv()
		}
		requireCode(t, e, codes.FailedPrecondition)
		var recovered bytes.Buffer
		for {
			chunk, e := stream.Recv()
			if e == io.EOF {
				break
			}
			if e != nil {
				t.Fatal(e)
			}
			recovered.Write(chunk.Data)
		}
		if !bytes.Equal(recovered.Bytes(), data) {
			t.Fatal("replacement did not receive full input")
		}
	}
	if e := b.request("POST", "/v1/jobs/"+job.ID+"/cancel", "", 204, nil); e != nil {
		t.Fatal(e)
	}
}
