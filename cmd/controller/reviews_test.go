package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	pb "grid.local/grid/gen/grid/v1"
	"grid.local/grid/internal/pki"
	"grid.local/grid/internal/projectbundle"
	"grid.local/grid/internal/review"
	"grid.local/grid/internal/runtimeprofile"
	"grid.local/grid/internal/workload/javajob"
	"grid.local/grid/internal/workload/sciencejob"
)

func TestReviewLifecycle(t *testing.T) {
	cfg := isolated(t)
	a := &sciencejob.Approval{Worker: "owner", Image: "sha256:" + strings.Repeat("b", 64), Version: "2.1.1+scipy1.2.3", CPU: 50, RAM: 512, Seconds: 60, Operation: sciencejob.Operation{Statistics: &sciencejob.Statistics{Values: []float64{1, 2}}}}
	l := start(t, cfg)
	var empty review.Inventory
	if e := l.request("GET", "/v1/approval-requests", "", 200, &empty); e != nil || empty.Requests == nil {
		t.Fatal("empty inbox must be an array", e)
	}
	for _, tc := range []struct {
		image string
		code  int
	}{{"latest", 400}, {a.Image, 201}, {"sha256:" + strings.Repeat("d", 64), 409}} {
		if e := l.request("POST", "/v1/runtime-profiles/approve", fmt.Sprintf(`{"kind":"scientific","image_id":%q}`, tc.image), tc.code, nil); e != nil {
			t.Fatal(e)
		}
	}
	ctx := t.Context()
	bundle := issue(t, l.cfg, a.Worker, true)
	owner := workerClient(t, bundle)
	other := workerClient(t, issue(t, l.cfg, "other", true))
	for name, c := range map[string]pb.GridServiceClient{"owner": owner, "other": other} {
		if _, e := c.RegisterWorker(ctx, registration(name)); e != nil {
			t.Fatal(e)
		}
	}
	const path = "/v1/approval-requests"
	body := fmt.Sprintf(`{"category":"scientific","config":%s}`, a.Bytes())
	var row review.Record
	post := func(body string, want int) {
		t.Helper()
		if e := l.request("POST", path, body, want, &row); e != nil {
			t.Fatal(e)
		}
	}
	post(strings.Replace(body, a.Image, "sha256:"+strings.Repeat("c", 64), 1), 403)
	post(strings.Replace(body, `"worker":`, `"additional_workers":["other"],"worker":`, 1), 400)
	post(body, 201)
	if row.Status != "pending" || row.Digest != a.ID() {
		t.Fatal("incorrect proposal")
	}
	post(body, 409)
	q := &pb.ReviewWorkloadsRequest{WorkerId: "other", RequestId: row.ID, ApprovalSha256: row.Digest, Decision: "approved"}
	if _, e := other.ReviewWorkloads(ctx, q); e == nil {
		t.Fatal("foreign decision")
	}
	if v, e := other.ReviewWorkloads(ctx, &pb.ReviewWorkloadsRequest{WorkerId: "other"}); e != nil || bytes.Contains(v.InventoryJson, []byte(row.ID)) {
		t.Fatal("foreign data")
	}
	q.WorkerId = "owner"
	if _, e := other.ReviewWorkloads(ctx, q); e == nil {
		t.Fatal("spoofed identity")
	}
	check := func(enabled bool) {
		t.Helper()
		var data json.RawMessage
		if e := l.request("GET", "/v1/runtimes", "", 200, &data); e != nil || bytes.Contains(data, []byte(a.ID())) != enabled {
			t.Fatalf("enabled=%v err=%v", enabled, e)
		}
	}
	check(false)
	if _, e := owner.ReviewWorkloads(ctx, q); e != nil {
		t.Fatal(e)
	}
	check(true)
	l.stop()
	l = start(t, cfg)
	bundle.RPC = l.cfg.RPC
	owner = workerClient(t, bundle)
	check(true)
	spec := fmt.Sprintf(`{"version":1,"category":"scientific","runtime":{"adapter":{"name":"grid.scientific","version":1},"project_sha256":%q},"inputs":[{"kind":"scientific-config","ref":%q}]}`, a.ID(), a.ID())
	for range 2 {
		if err := l.request("POST", "/v1/workloads/specifications", spec, 201, nil); err != nil {
			t.Fatal(err)
		}
	}
	reg, err := owner.RegisterWorker(ctx, &pb.RegisterWorkerRequest{WorkerId: a.Worker, CpuSlots: 1, MemoryMib: 512})
	if err != nil {
		t.Fatal(err)
	}
	host := runtimeTestHost{}.Sample(ctx)
	host.Limits = &pb.ContributionLimits{CpuSlots: 1, MemoryMib: 512, ConcurrentTasks: 1}
	if _, err = owner.ReportTelemetry(ctx, &pb.ReportTelemetryRequest{WorkerId: a.Worker, SessionId: reg.SessionId, Profile: host}); err != nil {
		t.Fatal(err)
	}
	cap := &pb.RuntimeCapability{Kind: "scientific", ImageId: a.Image, ImageArchitecture: host.CpuArchitecture, ReadyApprovalSha256: a.ID(), Status: "ready", Version: a.Version, SizeBytes: 100}
	if _, err = owner.ReportRuntimeCapabilities(ctx, &pb.ReportRuntimeCapabilitiesRequest{WorkerId: a.Worker, SessionId: reg.SessionId, Profiles: []*pb.RuntimeCapability{cap}, UsedBytes: 100, LimitBytes: 200}); err != nil {
		t.Fatal(err)
	}
	claim := &pb.ClaimRequest{SupportsFencing: true, WorkerId: a.Worker, SessionId: reg.SessionId, CpuSlots: 1, MemoryMib: 512, PredefinedOperations: true, ProjectSha256: a.ID()}
	assignment, err := owner.Claim(ctx, claim)
	if err != nil || assignment.GetAssignment() == nil || !bytes.Equal(assignment.Assignment.OperationConfig, a.Bytes()) {
		t.Fatal("approved claim", err)
	}
	q.Decision = "revoked"
	if _, e := owner.ReviewWorkloads(ctx, q); e != nil {
		t.Fatal(e)
	}
	check(false)
	if err = l.request("POST", "/v1/workloads/specifications", spec, 403, nil); err != nil {
		t.Fatal(err)
	}
	var stillActive bool
	if err = credentialStore(t, l.cfg).Pool.QueryRow(ctx, "SELECT EXISTS(SELECT FROM tasks WHERE id=$1 AND state='leased')", assignment.Assignment.TaskId).Scan(&stillActive); err != nil || !stillActive {
		t.Fatal("revocation changed a committed lease", err)
	}
	q.Decision = "approved"
	if _, e := owner.ReviewWorkloads(ctx, q); e == nil {
		t.Fatal("replayed consent")
	}
	post(body, 201)
	q.RequestId = row.ID
	q.Decision = "rejected"
	if _, e := owner.ReviewWorkloads(ctx, q); e != nil {
		t.Fatal(e)
	}
	check(false)
	if err := credentialStore(t, l.cfg).Revoke(ctx, "owner"); err != nil {
		t.Fatal(err)
	}
	if _, e := owner.ReviewWorkloads(ctx, &pb.ReviewWorkloadsRequest{WorkerId: "owner"}); e == nil {
		t.Fatal("revoked certificate")
	}
}

func TestReviewTransfer(t *testing.T) {
	cfg := storageConfig(t)
	var zip bytes.Buffer
	if e := projectbundle.PackDirectory(&zip, "../../examples/java/matrix"); e != nil {
		t.Fatal(e)
	}
	a := &javajob.Approval{Worker: "owner", Package: fmt.Sprintf("%x", sha256.Sum256(zip.Bytes())), Image: "sha256:" + strings.Repeat("b", 64), Version: "17", CPU: 50, RAM: 512, MainClass: "demo.Main", Heap: 64, BuildSeconds: 60, RunSeconds: 60}
	cfg.RuntimeProfiles, _ = runtimeprofile.NewRegistry([]runtimeprofile.Profile{{Kind: runtimeprofile.Java, ImageID: a.Image}})
	l := start(t, cfg)
	c := workerClient(t, issue(t, l.cfg, "owner", true))
	ctx := t.Context()
	if _, e := c.RegisterWorker(ctx, registration("owner")); e != nil {
		t.Fatal(e)
	}
	req, _ := http.NewRequestWithContext(ctx, "POST", "http://"+l.cfg.HTTP+"/v1/project-packages", bytes.NewReader(zip.Bytes()))
	req.Header.Set("Authorization", "Bearer "+cfg.Token)
	req.Header.Set("Content-Type", "application/zip")
	res, e := http.DefaultClient.Do(req)
	if e != nil {
		t.Fatal(e)
	}
	res.Body.Close()
	if res.StatusCode != 201 {
		t.Fatal(res.StatusCode)
	}
	var r review.Record
	if e = l.request("POST", "/v1/approval-requests", fmt.Sprintf(`{"category":"java","config":%s}`, a.Bytes()), 201, &r); e != nil {
		t.Fatal(e)
	}
	if r.Manifest == nil || r.Manifest.Runtime != "java" || r.Digest != a.ID() {
		t.Fatal("bad review metadata")
	}
	q := &pb.DownloadReviewRequest{WorkerId: "owner", RequestId: r.ID, ApprovalSha256: a.ID()}
	if pending, err := c.DownloadReview(ctx, q); err == nil {
		if _, err = pending.Recv(); err == nil {
			t.Fatal("released before consent")
		}
	}
	if _, err := c.ReviewWorkloads(ctx, &pb.ReviewWorkloadsRequest{WorkerId: "owner", RequestId: r.ID, ApprovalSha256: a.ID(), Decision: "approved"}); err != nil {
		t.Fatal(err)
	}
	stream, e := c.DownloadReview(ctx, q)
	if e != nil {
		t.Fatal(e)
	}
	var got bytes.Buffer
	for {
		chunk, err := stream.Recv()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		got.Write(chunk.Data)
	}
	if !bytes.Equal(got.Bytes(), zip.Bytes()) {
		t.Fatal("project changed")
	}
	q.Offset = uint64(zip.Len() / 2)
	suffix, err := c.DownloadReview(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	chunk, err := suffix.Recv()
	if err != nil || chunk.GetOffset() != q.Offset || !bytes.Equal(chunk.Data, zip.Bytes()[q.Offset:]) {
		t.Fatal("incorrect resumed ZIP", err)
	}
	if _, err = suffix.Recv(); err != io.EOF {
		t.Fatal("invalid ZIP end", err)
	}
	if e = l.request("POST", "/v1/approval-requests", fmt.Sprintf(`{"withdraw":%q,"digest":%q}`, r.ID, r.Digest), 200, nil); e != nil {
		t.Fatal(e)
	}
	if stream, e = c.DownloadReview(ctx, q); e == nil {
		if _, e = stream.Recv(); e == nil {
			t.Fatal("released after withdrawal")
		}
	}
}

func TestReviewConfiguredRetirement(t *testing.T) {
	cfg := isolated(t)
	a := &javajob.Approval{Worker: "legacy", Image: "sha256:" + strings.Repeat("d", 64), Package: strings.Repeat("a", 64), Version: "17", MainClass: "Main", Heap: 64, CPU: 50, RAM: 512, BuildSeconds: 60, RunSeconds: 60}
	cfg.JavaApproval = a
	l := start(t, cfg)
	const path = "/v1/approval-requests"
	var inv review.Inventory
	if err := l.request("GET", path, "", 200, &inv); err != nil || len(inv.Requests) != 1 || inv.Requests[0].Status != "configured" {
		t.Fatal("configured approval missing", err)
	}
	if err := l.request("POST", path, fmt.Sprintf(`{"withdraw":%q,"digest":%q}`, a.ID(), a.ID()), 200, nil); err != nil {
		t.Fatal(err)
	}
	l.stop()
	l = start(t, cfg)
	var data json.RawMessage
	if err := l.request("GET", "/v1/runtimes", "", 200, &data); err != nil || bytes.Contains(data, []byte(a.ID())) {
		t.Fatal("retired approval reactivated", err)
	}
}

// Exercise the real desktop pipe and TLS connection without running a workload.
func TestReviewDesktopPipe(t *testing.T) {
	cfg := isolated(t)
	ctx, cancel := context.WithTimeout(t.Context(), 75*time.Second)
	defer cancel()
	dir := t.TempDir()
	binary := filepath.Join(dir, "grid-worker.exe")
	if err := exec.CommandContext(ctx, "go", "build", "-o", binary, "../worker").Run(); err != nil {
		t.Fatal(err)
	}
	a := &sciencejob.Approval{Worker: "desktop", Image: "sha256:" + strings.Repeat("1", 64), Version: "2.2.1+scipy1.2.3", CPU: 50, RAM: 512, Seconds: 30, Operation: sciencejob.Operation{Statistics: &sciencejob.Statistics{Values: []float64{1, 2}}}}
	cfg.RuntimeProfiles, _ = runtimeprofile.NewRegistry([]runtimeprofile.Profile{{Kind: runtimeprofile.Scientific, ImageID: a.Image}})
	l := start(t, cfg)
	fp, err := pki.Issue(cfg.TLSDir, filepath.Join(dir, "bundle"), a.Worker)
	if err != nil {
		t.Fatal(err)
	}
	if err = credentialStore(t, cfg).Approve(ctx, a.Worker, fp); err != nil {
		t.Fatal(err)
	}
	var rec review.Record
	pipe := func(action string, consent bool) string {
		t.Helper()
		cmd := exec.CommandContext(ctx, binary, "--desktop")
		cmd.Dir = dir
		in, err := cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		defer in.Close()
		var out bytes.Buffer
		cmd.Stdout = &out
		if err = cmd.Start(); err != nil {
			t.Fatal(err)
		}
		if err = json.NewEncoder(in).Encode(map[string]any{"action": action, "consent": consent, "pin": fmt.Sprintf("%x", fp), "kind": rec.ID, "imageId": rec.Digest, "settings": map[string]any{"address": l.cfg.RPC, "cpu": 1, "ram": 512, "tasks": 1, "runtime_cache_mib": 1024}}); err != nil {
			t.Fatal(err)
		}
		if err = cmd.Wait(); err != nil {
			t.Fatal(action, err)
		}
		if strings.Contains(out.String(), "execution started") || strings.Contains(out.String(), cfg.Token) {
			t.Fatal("unexpected side effect")
		}
		return out.String()
	}
	if !strings.Contains(pipe("enroll", false), "enrolled") {
		t.Fatal("not enrolled")
	}
	if err = l.request("POST", "/v1/approval-requests", fmt.Sprintf(`{"category":"scientific","config":%s}`, a.Bytes()), 201, &rec); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(pipe("runtime-inbox", false), rec.Digest) {
		t.Fatal("missing proposal")
	}
	if !strings.Contains(pipe("runtime-reject", true), `"status":"rejected"`) {
		t.Fatal("decision not reflected")
	}
}
