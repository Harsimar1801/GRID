package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	pb "grid.local/grid/gen/grid/v1"
	"grid.local/grid/internal/eta"
	"grid.local/grid/internal/sandbox"
	"grid.local/grid/internal/storage"
)

func TestETAControllerHistory(t *testing.T) {
	cfg := isolated(t)
	l := start(t, cfg)
	job, err := l.rpc.Submit(t.Context(), &pb.SubmitRequest{InputKeys: []string{"datasets/sample"}})
	if err != nil {
		t.Fatal(err)
	}
	path := "/v1/jobs/" + job.JobId + "/eta"
	missing := "/v1/jobs/" + uuid.NewString() + "/eta"
	unauthorized := l
	unauthorized.cfg.Token = "invalid"
	if err := unauthorized.request("GET", path+"/history", "", 401, nil); err != nil {
		t.Fatal(err)
	}
	for route, code := range map[string]int{path + "/history?after=-1": 400, missing: 404, missing + "/history": 404} {
		if err := l.request("GET", route, "", code, nil); err != nil {
			t.Fatal(err)
		}
	}
	var e eta.Estimate
	if err := l.request("GET", path, "", 200, &e); err != nil || e.Remaining != nil || e.Confidence != "unavailable" {
		t.Fatal(err, e)
	}
	await := func(state string) []eta.Sample {
		t.Helper()
		for deadline := time.Now().Add(8 * time.Second); time.Now().Before(deadline); {
			var h []eta.Sample
			if err := l.request("GET", path+"/history", "", 200, &h); err != nil {
				t.Fatal(err)
			}
			if len(h) > 0 && h[len(h)-1].State == state {
				return h
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Fatal("missing automatic sample", state)
		return nil
	}
	before := await("queued")
	l.stop()
	l = start(t, cfg)
	if err := l.request("POST", "/v1/jobs/"+job.JobId+"/cancel", "", 204, nil); err != nil {
		t.Fatal(err)
	}
	after := await("cancelled")
	if after[0].ID != before[0].ID || after[len(after)-1].Remaining != nil {
		t.Fatal(after)
	}
}

// Compare a live forecast with database-clock wall time on a real sandbox.
// Timing depends on Docker load. Only deterministic simulations enforce accuracy.
func TestETADockerComparison(t *testing.T) {
	image := os.Getenv("GRID_TEST_IMAGE_ID")
	if image == "" {
		t.Skip("requires GRID_TEST_IMAGE_ID")
	}
	cfg := storageConfig(t)
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	objects, err := storage.Connect(cfg.Objects)
	if err != nil {
		t.Fatal(err)
	}
	if err = objects.Prepare(ctx); err != nil {
		t.Fatal(err)
	}
	executor, err := sandbox.New(ctx, image, 1, 64, 1)
	if err != nil {
		t.Fatal(err)
	}
	keys := make([]string, 8)
	content := strings.Repeat("sample\n", 20000)
	for i := range keys {
		key := fmt.Sprintf("datasets/eta-%s-%d", uuid.NewString(), i)
		if err := objects.Put(ctx, key, strings.NewReader(content), int64(len(content))); err != nil {
			t.Fatal(err)
		}
		defer objects.Delete(t.Context(), key)
		keys[i] = key
	}
	l := start(t, cfg)
	job, err := l.rpc.Submit(ctx, &pb.SubmitRequest{InputKeys: keys})
	if err != nil {
		t.Fatal(err)
	}
	runWorker(t, l, executor, 45*time.Second)
	var prediction *eta.Estimate
	for ctx.Err() == nil {
		var e eta.Estimate
		if err := l.request("GET", "/v1/jobs/"+job.JobId+"/eta", "", 200, &e); err != nil {
			t.Fatal(err)
		}
		switch e.State {
		case "failed", "cancelled":
			t.Fatal(e)
		case "succeeded":
			if prediction == nil {
				t.Fatal("no measured forecast")
			}
			actual := e.Elapsed - prediction.Elapsed
			if actual <= 0 || *prediction.Execution <= 0 {
				t.Fatal(actual, prediction)
			}
			t.Logf("Docker, %d historical tasks: predicted %ds [%d, %d], actual %.3fs", prediction.MinSamples, *prediction.Execution, *prediction.Lower, *prediction.Upper, actual)
			return
		}
		if prediction == nil && e.Execution != nil {
			prediction = &e
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal(ctx.Err())
}
