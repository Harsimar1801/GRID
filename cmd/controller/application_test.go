package main

import (
	"context"
	"net/http"
	"os"
	"testing"
	"time"

	"grid.local/grid/internal/sandbox"
	"grid.local/grid/internal/scheduler"
	"grid.local/grid/internal/workload/predefined"
)

// Two independently enrolled agents, synthetic telemetry and real sandboxed
// operations on one machine. Hold both workers after checkpoint publication
// to prove simultaneous ownership independently of Docker startup timing.
func TestApplicationTree(t *testing.T) {
	image := os.Getenv("GRID_TEST_IMAGE_ID")
	if image == "" {
		t.Skip("set GRID_TEST_IMAGE_ID to a reviewed local dataset image")
	}
	cfg := storageConfig(t)
	cfg.Scheduling = scheduler.Defaults()
	cfg.LeaseSeconds = 20
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Second)
	defer cancel()
	var engines []*sandbox.Docker
	for range 2 {
		engine, err := sandbox.New(ctx, image, 1, 128, 1)
		if err != nil || !engine.SupportsPredefined() {
			t.Fatal("dataset runtime", err)
		}
		engines = append(engines, engine)
	}
	b := benchCluster{live: start(t, cfg), db: credentialStore(t, cfg)}
	defer b.clean(t)
	path := b.upload(t, benchCase{Format: "csv", Files: []benchFile{{"values.csv", []byte("value\n1\n2\n3\n4\n5\n6\n7\n8\n")}}}) + "/applications"
	res, err := http.Post("http://"+b.cfg.HTTP+path, "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 401 {
		t.Fatal("unauthorized", res.StatusCode)
	}
	for _, input := range []string{`{"kind":"custom"}`, `{"kind":"grid.sum.v1","parents":[1]}`, `{"kind":"grid.sum.v1","fan_in":17}`} {
		if err := b.request("POST", path, input, 400, nil); err != nil {
			t.Fatal(err)
		}
	}
	var job struct {
		ID string `json:"job_id"`
	}
	if err := b.request("POST", path, `{"kind":"grid.sum.v1","max_records":2,"checkpoint_records":1,"policy":{"max_attempts":3},"join_attempts":2}`, 201, &job); err != nil {
		t.Fatal(err)
	}
	api := "/v1/jobs/" + job.ID
	var agents []*benchNode
	for _, profile := range benchNodes(t, b.live, 0, engines, false) {
		n := &benchNode{benchProfile: profile, gateAt: 1, hit: make(chan string, 1), release: make(chan struct{})}
		n.launch(t, ctx)
		defer n.shutdown(t)
		agents = append(agents, n)
	}
	var lost string
	for i, n := range agents {
		select {
		case id := <-n.hit:
			if i == 0 {
				lost = id
			} else if id == lost {
				t.Fatal("duplicate concurrent task")
			}
		case <-ctx.Done():
			t.Fatal("no overlap", ctx.Err())
		}
	}
	var active int
	if err := b.db.Pool.QueryRow(ctx, "SELECT count(distinct worker_id) FROM tasks WHERE job_id=$1 AND state='running' AND cardinality(dag_parents)=0", job.ID).Scan(&active); err != nil || active != 2 {
		t.Fatal("no concurrent execution", active, err)
	}
	agents[0].shutdown(t)
	close(agents[1].release)
	for {
		var view struct {
			State, Sum       string
			Completed, Total int
		}
		if err := b.request("GET", api+"/application", "", 200, &view); err != nil {
			t.Fatal(err)
		}
		if view.State == "succeeded" {
			if view.Completed != 7 || view.Total != 7 || view.Sum != "36" {
				t.Fatal(view)
			}
			break
		}
		if view.State == "failed" || view.State == "cancelled" || ctx.Err() != nil {
			t.Fatal(view, ctx.Err())
		}
		time.Sleep(200 * time.Millisecond)
	}
	var ok bool
	if err := b.db.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM task_attempts WHERE task_id=$1 AND worker_id=$2 AND ordinal=2 AND restored_batches=1 AND outcome='success')
 AND NOT EXISTS(SELECT FROM tasks child JOIN tasks parent ON parent.job_id=child.job_id AND parent.input_ordinal=ANY(child.dag_parents)
 JOIN task_attempts a ON a.task_id=child.id JOIN task_attempts p ON p.id=parent.attempt_id
 WHERE child.job_id=$3 AND (p.outcome<>'success' OR p.ended_at>a.leased_at))`, lost, agents[1].id, job.ID).Scan(&ok); err != nil || !ok {
		t.Fatal("ordering or checkpoint restoration", err)
	}
	var output struct{ Data predefined.Summary }
	if err := b.request("GET", api+"/result", "", 200, &output); err != nil || output.Data.Count != 8 || output.Data.Sum != "36" || output.Data.Mean != "9/2" {
		t.Fatal(output, err)
	}
}
