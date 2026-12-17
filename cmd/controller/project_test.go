package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	pb "grid.local/grid/gen/grid/v1"
	"grid.local/grid/internal/project"
	"grid.local/grid/internal/sandbox"
	"grid.local/grid/internal/scheduler"
	"grid.local/grid/internal/transport"
	"grid.local/grid/internal/workload/predefined"
)

func TestSignedProject(t *testing.T) {
	image := os.Getenv("GRID_TEST_IMAGE_ID")
	if image == "" {
		t.Skip("set GRID_TEST_IMAGE_ID to the trusted local image")
	}
	cfg := storageConfig(t)
	cfg.Scheduling = scheduler.Defaults()
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	manifest, _ := json.Marshal(project.Manifest{Runtime: project.Runtime, Image: image, Column: "amount", Workers: []string{"isolated"}})
	raw, err := project.Sign(manifest, key.Seed())
	if err != nil {
		t.Fatal(err)
	}
	cfg.Project, err = project.Verify(raw, hex.EncodeToString(pub))
	if err != nil {
		t.Fatal(err)
	}
	b := benchCluster{live: start(t, cfg), db: credentialStore(t, cfg)}
	defer b.clean(t)
	path := b.upload(t, benchCase{Format: "csv", Files: []benchFile{{"values.csv", []byte("amount\n2\n4\n")}}})
	req := fmt.Sprintf(`{"runtime":"grid.cpu.v1","dataset_id":"%s","project_sha256":"%s"}`, strings.TrimPrefix(path, "/v1/datasets/"), cfg.Project.ID())
	const endpoint = "/v1/workloads"
	anon := b.live
	anon.cfg.Token = "wrong"
	if err := anon.request("POST", endpoint, req, 401, nil); err != nil {
		t.Fatal(err)
	}
	if err := b.request("POST", endpoint, strings.Replace(req, cfg.Project.ID(), "unapproved", 1), 403, nil); err != nil {
		t.Fatal(err)
	}
	if err := b.request("POST", endpoint, req[:len(req)-1]+`,"operation":{"kind":"text.lines"}}`, 400, nil); err != nil {
		t.Fatal(err)
	}
	var job struct {
		ID string `json:"job_id"`
	}
	spec := fmt.Sprintf(`{"version":1,"category":"dataset","runtime":{"adapter":{"name":"grid.cpu","version":1},"project_sha256":"%s"},"inputs":[{"kind":"dataset","ref":"%s"}]}`,
		cfg.Project.ID(), strings.TrimPrefix(path, "/v1/datasets/"))
	if err := b.request("POST", "/v1/workloads/specifications", spec, 201, &job); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	if _, err = b.db.Pool.Exec(ctx, "UPDATE jobs SET project_sha256=repeat('0',64) WHERE id=$1", job.ID); err == nil {
		t.Fatal("mutable project")
	}
	conn, err := transport.DialWorker(issue(t, b.cfg, "other", true))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	client := pb.NewGridServiceClient(conn)
	reg, err := client.RegisterWorker(ctx, registration("other"))
	if err != nil {
		t.Fatal(err)
	}
	offer := &pb.ClaimRequest{SupportsFencing: true, WorkerId: "other", SessionId: reg.SessionId, CpuSlots: 1, MemoryMib: 128, PredefinedOperations: true, CheckpointVersion: 1, ProjectSha256: cfg.Project.ID()}
	reply, err := client.Claim(ctx, offer)
	if err != nil || reply.Assignment != nil {
		t.Fatal("unlisted claimant", err)
	}
	// An unlisted worker can still process a normal managed dataset.
	legacy := fmt.Sprintf(`{"runtime":"dataset.predefined.v1","dataset_id":"%s","operation":{"kind":"csv.aggregate","column":"amount"}}`, strings.TrimPrefix(path, "/v1/datasets/"))
	var second struct {
		ID string `json:"job_id"`
	}
	if err := b.request("POST", endpoint, legacy, 201, &second); err != nil {
		t.Fatal(err)
	}
	reply, err = client.Claim(ctx, offer)
	if err != nil || reply.GetAssignment().GetAdapter() != predefined.Name || reply.Assignment.ProjectSha256 != "" {
		t.Fatal("legacy assignment", err)
	}
	if err := b.request("POST", "/v1/jobs/"+second.ID+"/cancel", "", 204, nil); err != nil {
		t.Fatal(err)
	}
	executor, err := sandbox.NewProfile(ctx, image, 1, 64, 1, t.TempDir(), "isolated")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := executor.Close(); err != nil {
			t.Error(err)
		}
	})
	approved, err := project.Verify(raw, hex.EncodeToString(pub))
	if err != nil {
		t.Fatal(err)
	}
	runApprovedWorker(t, b.live, executor, 30*time.Second, approved)
	base := "/v1/jobs/" + job.ID
	for {
		var progress struct{ State string }
		if err = b.request("GET", base, "", 200, &progress); err != nil {
			t.Fatal(err)
		}
		if progress.State == "succeeded" {
			break
		}
		if progress.State == "failed" || ctx.Err() != nil {
			t.Fatal("job", progress.State, ctx.Err())
		}
		time.Sleep(100 * time.Millisecond)
	}
	var summary predefined.Summary
	if err = b.request("GET", base+"/artifact", "", 200, &summary); err != nil || summary.Sum != "6" || summary.Count != 2 {
		t.Fatal(summary, err)
	}
	var logs struct{ Attempts []struct{ Outcome string } }
	if err = b.request("GET", "/v1/console/activity?job="+job.ID, "", 200, &logs); err != nil || len(logs.Attempts) != 1 || logs.Attempts[0].Outcome != "success" {
		t.Fatal(logs, err)
	}
	var runtimes []struct {
		Runtime   string
		Reporting int `json:"reporting_workers"`
	}
	if err = b.request("GET", "/v1/runtimes", "", 200, &runtimes); err != nil || len(runtimes) != 2 || runtimes[1].Runtime != project.Runtime || runtimes[1].Reporting != 1 {
		t.Fatal(runtimes, err)
	}
}
