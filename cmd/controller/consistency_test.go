package main

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	pb "grid.local/grid/gen/grid/v1"
	"grid.local/grid/internal/execution"
)

// Two independent controllers and TLS connections share just one database.
func TestFencingSessionSplitBrain(t *testing.T) {
	cfg := isolated(t)
	a, b := start(t, cfg), start(t, cfg)
	ctx := t.Context()
	cert := issue(t, a.cfg, "node", true)
	old := workerClient(t, cert)
	cert.RPC = b.cfg.RPC
	replacement := workerClient(t, cert)
	reg, err := old.RegisterWorker(ctx, registration("node"))
	if err != nil {
		t.Fatal(err)
	}
	job, err := a.rpc.Submit(ctx, &pb.SubmitRequest{InputKeys: []string{"datasets/one"}})
	if err != nil {
		t.Fatal(err)
	}
	offer := &pb.ClaimRequest{WorkerId: "node", SessionId: reg.SessionId, CpuSlots: 1, MemoryMib: 128}
	_, err = old.Claim(ctx, offer)
	requireCode(t, err, codes.FailedPrecondition)
	offer.SupportsFencing = true
	reply, err := old.Claim(ctx, offer)
	if err != nil || reply.GetAssignment().GetFencingToken() != 1 {
		t.Fatal("claim", err)
	}
	l := reply.Assignment
	r := &pb.ReportRequest{TaskId: l.TaskId, LeaseId: l.LeaseId, AttemptId: l.AttemptId, FencingToken: 1, Outcome: &pb.ReportRequest_Started{Started: true}}
	if _, err := replacement.Report(ctx, r); err != nil {
		t.Fatal("same session reconnect", err)
	}
	r.FencingToken = 0
	_, err = old.Report(ctx, r)
	requireCode(t, err, codes.InvalidArgument)
	r.FencingToken = 2
	_, err = old.Report(ctx, r)
	requireCode(t, err, codes.FailedPrecondition)
	r.FencingToken = 1
	r.AttemptId = uuid.NewString()
	_, err = old.Report(ctx, r)
	requireCode(t, err, codes.FailedPrecondition)
	r.AttemptId = l.AttemptId
	fresh, err := replacement.RegisterWorker(ctx, registration("node"))
	if err != nil || fresh.SessionId == reg.SessionId {
		t.Fatal("session replacement", err)
	}
	_, err = old.Report(ctx, r)
	requireCode(t, err, codes.FailedPrecondition)
	r.Outcome = &pb.ReportRequest_Lines{Lines: 42}
	for _, client := range []pb.GridServiceClient{old, replacement} {
		_, err = client.Report(ctx, r)
		requireCode(t, err, codes.FailedPrecondition)
		stream, err := client.FetchInput(ctx, &pb.FetchInputRequest{TaskId: l.TaskId, LeaseId: l.LeaseId, AttemptId: l.AttemptId, FencingToken: 1})
		if err == nil {
			_, err = stream.Recv()
		}
		requireCode(t, err, codes.FailedPrecondition)
	}
	offer.SessionId = fresh.SessionId
	retry, err := replacement.Claim(ctx, offer)
	if err != nil || retry.GetAssignment() != nil {
		t.Fatal("premature reassignment", err)
	}
	db := credentialStore(t, cfg)
	result, err := db.Inspect(ctx, job.JobId)
	if err != nil || result.State != execution.Running || result.Completed != 0 {
		t.Fatal(result, err)
	}
}

func TestIdempotencyAcrossAPIsAndRestart(t *testing.T) {
	cfg := isolated(t)
	l := start(t, cfg)
	submit := func(key string, want int) string {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), "POST", "http://"+l.cfg.HTTP+"/v1/jobs", strings.NewReader(`{"input_keys":["datasets/a"]}`))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+l.cfg.Token)
		req.Header.Set("Idempotency-Key", key)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		defer io.Copy(io.Discard, resp.Body)
		if resp.StatusCode != want {
			t.Fatal(resp.StatusCode)
		}
		if want != 201 {
			return ""
		}
		var out struct {
			ID string `json:"job_id"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || out.ID == "" {
			t.Fatal(err)
		}
		return out.ID
	}
	submit(strings.Repeat("a", 129), 400)
	id := submit("one", 201)
	l.stop()
	l = start(t, cfg)
	replay, err := l.rpc.Submit(t.Context(), &pb.SubmitRequest{InputKeys: []string{"datasets/a"}, IdempotencyKey: "one"})
	if err != nil || replay.JobId != id {
		t.Fatal("different replay", err)
	}
	_, err = l.rpc.Submit(t.Context(), &pb.SubmitRequest{InputKeys: []string{"datasets/a"}, IdempotencyKey: "one", Priority: 9})
	requireCode(t, err, codes.AlreadyExists)
	_, err = l.rpc.Submit(t.Context(), &pb.SubmitRequest{InputKeys: []string{"datasets/b"}, IdempotencyKey: "two"})
	if err != nil {
		t.Fatal(err)
	}
	submit("two", 409)
}
