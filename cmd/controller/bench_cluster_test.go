package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"testing"
	"time"

	"grid.local/grid/internal/eta"
	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/hardware"
	"grid.local/grid/internal/ingest"
	"grid.local/grid/internal/postgres"
	"grid.local/grid/internal/storage"
)

type benchCluster struct {
	live
	db      postgres.Store
	host    hardware.Reader
	stagger time.Duration
}

func (b *benchCluster) upload(t *testing.T, c benchCase) string {
	var data bytes.Buffer
	w := multipart.NewWriter(&data)
	for _, f := range c.Files {
		part, err := w.CreateFormFile("file", f.Name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = part.Write(f.Data); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(t.Context(), "POST", "http://"+b.cfg.HTTP+"/v1/datasets?name=benchmark&format="+c.Format, &data)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+b.cfg.Token)
	req.Header.Set("Content-Type", w.FormDataContentType())
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var dataset struct{ ID string }
	if res.StatusCode != 201 || json.NewDecoder(res.Body).Decode(&dataset) != nil || dataset.ID == "" {
		t.Fatal("dataset upload", res.StatusCode)
	}
	return "/v1/datasets/" + dataset.ID
}

// Only objects referenced by this test's disposable schema can be removed.
func (b *benchCluster) clean(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	objects, err := storage.Connect(b.cfg.Objects)
	if err != nil {
		t.Error(err)
		return
	}
	rows, err := b.db.Pool.Query(ctx, "SELECT dataset_id::text,id::text FROM dataset_files")
	if err != nil {
		t.Error(err)
		return
	}
	defer rows.Close()
	for rows.Next() {
		var dataset, id string
		if err := rows.Scan(&dataset, &id); err != nil {
			t.Error(err)
			return
		}
		if err := objects.Delete(ctx, ingest.Key(dataset, id)); err != nil {
			t.Error(err)
		}
	}
	if rows.Err() != nil {
		t.Error(rows.Err())
	}
}

func (b *benchCluster) download(t *testing.T, ctx context.Context, job string, c benchCase, r *benchResult, submitted time.Time) {
	start := time.Now()
	req, err := http.NewRequestWithContext(ctx, "GET", "http://"+b.cfg.HTTP+"/v1/jobs/"+job+"/artifact", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+b.cfg.Token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, int64(len(c.Reference)+1)))
	finished := time.Now()
	r.ArtifactS = finished.Sub(start).Seconds()
	r.WallS = finished.Sub(submitted).Seconds()
	if err != nil || res.StatusCode != 200 || res.ContentLength != int64(len(data)) {
		t.Fatal("artifact", res.StatusCode, err)
	}
	if err = c.verify(data, res.Header.Get("X-Checksum-SHA256")); err != nil {
		t.Fatal(err)
	}
	r.ArtifactSHA256 = digest(data)
	r.OutputBytes = len(data)
}

// Block the test client only after an intermediate publication has committed.
// The real worker, controller and recovery loop decide what happens next.
func (b *benchCluster) inject(t *testing.T, ctx context.Context, scenario string, nodes []*benchNode) {
	n := nodes[0]
	switch scenario {
	case "shutdown":
		n.shutdown(t)
		nodes[1].launch(t, ctx)
	case "reconnect":
		n.shutdown(t)
		n.launch(t, ctx)
	case "join":
		nodes[1].launch(t, ctx)
	case "network":
		if err := n.link.interrupt(true); err != nil {
			t.Fatal(err)
		}
		time.Sleep(1200 * time.Millisecond)
		if err := n.link.interrupt(false); err != nil {
			t.Fatal(err)
		}
	case "battery":
		n.low.Store(true)
		for deadline := time.Now().Add(5 * time.Second); ; {
			var reason string
			if err := b.db.Pool.QueryRow(ctx, "SELECT reason FROM worker_health WHERE id=$1", n.id).Scan(&reason); err != nil {
				t.Fatal(err)
			}
			if reason == "power_policy" {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("low battery did not drain worker")
			}
			time.Sleep(20 * time.Millisecond)
		}
		nodes[1].launch(t, ctx)
	case "restart":
		cfg := b.cfg
		b.stop()
		b.live = start(t, cfg)
	default:
		t.Fatal("unknown fault")
	}
	close(n.release)
}

func (b *benchCluster) audit(t *testing.T, job, hit string, injected time.Time, nodes []*benchNode, r *benchResult) {
	ctx := t.Context()
	db := b.db.Pool
	if err := db.QueryRow(ctx, `SELECT extract(epoch FROM updated_at-created_at)::float8,
 (SELECT count(*) FROM console_events WHERE job_id=$1 AND event='checkpoint') FROM jobs WHERE id=$1`, job).Scan(&r.ExecutionS, &r.CheckpointWrites); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `SELECT count(*),count(a.transfer_seconds),coalesce(sum(a.transfer_bytes),0),1000*sum(a.transfer_seconds),sum(a.restored_batches),1000*sum(a.restore_seconds)
 FROM task_attempts a JOIN tasks t ON t.id=a.task_id WHERE t.job_id=$1`, job).Scan(&r.Attempts, &r.Transfers, &r.TransferBytes, &r.TransferMS, &r.RestoredBatches, &r.RestoreMS); err != nil {
		t.Fatal(err)
	}
	// Count overlapping successful attempts, excluding abandoned leases.
	if err := db.QueryRow(ctx, `WITH active AS (
 SELECT started_at,ended_at FROM task_attempts a JOIN tasks t ON t.id=a.task_id
 WHERE t.job_id=$1 AND a.outcome='success' AND started_at IS NOT NULL)
 SELECT max((SELECT count(*) FROM active b WHERE b.started_at<=a.started_at AND b.ended_at>a.started_at)) FROM active a`, job).Scan(&r.PeakActive); err != nil {
		t.Fatal(err)
	}
	var successes int
	var calls int64
	r.SuccessfulPartitions = map[string]int{}
	for _, n := range nodes {
		var completed int
		if err := db.QueryRow(ctx, `SELECT count(*) FROM task_attempts a JOIN tasks t ON t.id=a.task_id WHERE t.job_id=$1 AND a.worker_id=$2 AND a.outcome='success'`, job, n.id).Scan(&completed); err != nil {
			t.Fatal(err)
		}
		successes += completed
		r.Profiles = append(r.Profiles, benchLimit{n.id, n.memory, n.benchmark, n.delay.Milliseconds()})
		r.SuccessfulPartitions[n.id] = completed
		if completed > 0 {
			r.Contributors++
		}
		r.Registrations += int(n.registered.Load())
		r.SuccessfulClaims += int(n.claims.Load())
		r.ClaimMS += float64(n.claimTime.Load()) / 1e6
		r.CheckpointMS += float64(n.checkpointTime.Load()) / 1e6
		calls += n.checkpointCalls.Load()
	}
	if successes != r.Partitions || r.PeakActive < 1 || r.PeakActive > r.Contributors || r.SuccessfulClaims != r.Attempts {
		t.Fatal("invalid attempt accounting", successes, r.PeakActive, r.Contributors, r.SuccessfulClaims, r.Attempts)
	}
	if int(calls) != r.CheckpointWrites || r.CheckpointEvery > 0 && r.CheckpointWrites != r.Partitions {
		t.Fatal("unexpected checkpoint count", calls, r.CheckpointWrites, r.Partitions)
	}
	if r.FaultAtS == nil {
		return
	}
	if hit == "" {
		t.Fatal("fault was not injected")
	}
	if r.Scenario == "join" {
		return
	}
	var first, last, outcome, failure string
	var restored int
	if err := db.QueryRow(ctx, `SELECT a.worker_id,z.worker_id,a.outcome,coalesce(a.failure_class,''),z.restored_batches,
 extract(epoch FROM z.leased_at-$2::timestamptz)::float8
 FROM task_attempts a JOIN task_attempts z ON z.task_id=a.task_id AND z.ordinal=a.ordinal+1
 WHERE a.task_id=$1 AND a.ordinal=1 AND z.outcome='success'`, hit, injected).Scan(&first, &last, &outcome, &failure, &restored, &r.RecoveryS); err != nil {
		t.Fatal("missing successful replacement", err)
	}
	different := r.Scenario == "shutdown" || r.Scenario == "battery"
	if first != nodes[0].id || (first != last) != different || restored != 1 || *r.RecoveryS < 0 || r.Registrations < 2 {
		t.Fatal("invalid recovery evidence", first, last, restored, r.Registrations)
	}
	if r.Scenario == "battery" {
		if failure != "power_policy" {
			t.Fatal("battery yield not recorded", failure)
		}
	} else if outcome != "expired" {
		t.Fatal("expected lease recovery", outcome)
	}
}

func (b *benchCluster) run(t *testing.T, c benchCase, nodes []*benchNode, scenario string, trial, parts int, fault bool) benchResult {
	return b.runRequest(t, c, nodes, scenario, trial, parts, fault, "")
}

func (b *benchCluster) runRequest(t *testing.T, c benchCase, nodes []*benchNode, scenario string, trial, parts int, fault bool, body string) benchResult {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 150*time.Second)
	defer cancel()
	r := benchResult{Scenario: scenario, Operation: c.Kind, Trial: trial, ConfiguredAgents: len(nodes), Partitions: parts, Records: c.Records, ReferenceSHA256: digest(c.Reference)}
	r.InputSHA256, r.InputBytes = c.input()
	path := b.upload(t, c)
	if scenario == "checkpoint" || fault {
		r.CheckpointEvery = benchRows / 2
	}
	if fault {
		nodes[0].gateAt = 1
		if scenario == "join" {
			nodes[0].gateAt = int64(parts / 2)
		}
	}
	defer func() {
		for _, n := range nodes {
			n.shutdown(t)
		}
	}()
	if body == "" {
		body = c.body(r.CheckpointEvery)
	}
	r.Request = json.RawMessage(body)
	r.LeaseSeconds = b.cfg.LeaseSeconds
	var job struct {
		ID string `json:"job_id"`
	}
	b.host.Sample(ctx)
	start := time.Now()
	if err := b.request("POST", path+"/jobs", body, 201, &job); err != nil {
		t.Fatal(err)
	}
	for i, n := range nodes {
		if !fault || i == 0 {
			// Phase the initial polls to avoid benchmarking only a synchronized
			// SKIP LOCKED collision and the fixed idle polling interval.
			if i > 0 {
				time.Sleep(b.stagger)
			}
			n.launch(t, ctx)
		}
	}
	var hit string
	var injected, next time.Time
	var cpu float64
	sample := func() {
		p := b.host.Sample(ctx)
		if p.CpuUtilizationPercent != nil {
			cpu += p.GetCpuUtilizationPercent()
			r.HostSamples++
		}
		if p.RamAvailableBytes != nil && p.GetRamTotalBytes() > 0 {
			percent := 100 * (1 - float64(p.GetRamAvailableBytes())/float64(p.GetRamTotalBytes()))
			if r.HostPeakRAMPercent == nil || *r.HostPeakRAMPercent < percent {
				r.HostPeakRAMPercent = point(percent)
			}
		}
	}
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
loop:
	for {
		select {
		case <-ctx.Done():
			t.Fatal("trial deadline", scenario, c.Kind)
		case hit = <-nodes[0].hit:
			if err := b.db.Pool.QueryRow(ctx, "SELECT clock_timestamp()").Scan(&injected); err != nil {
				t.Fatal(err)
			}
			r.FaultAtS = point(time.Since(start).Seconds())
			b.inject(t, ctx, scenario, nodes)
		case <-tick.C:
			sample()
			state, err := b.db.Inspect(ctx, job.ID)
			if err != nil {
				t.Fatal(err)
			}
			if int(state.Partitions) != parts {
				t.Fatal("unexpected partition count", state.Partitions)
			}
			switch state.State {
			case execution.Succeeded:
				if state.Partitions != state.Completed {
					t.Fatal("missing result")
				}
				break loop
			case execution.Failed, execution.Cancelled:
				t.Fatal("job did not succeed", state.State)
			}
			if time.Now().After(next) {
				var e eta.Estimate
				if err := b.request("GET", "/v1/jobs/"+job.ID+"/eta", "", 200, &e); err != nil {
					t.Fatal(err)
				}
				if e.State == "running" {
					r.Forecasts = append(r.Forecasts, benchForecast{ElapsedS: e.Elapsed, ExecutionS: e.Execution, LowerS: e.Lower, UpperS: e.Upper, Confidence: e.Confidence})
				}
				next = time.Now().Add(400 * time.Millisecond)
			}
		}
	}
	b.download(t, ctx, job.ID, c, &r, start)
	sample()
	if r.HostSamples > 0 {
		r.HostMeanCPUPercent = point(cpu / float64(r.HostSamples))
	}
	r.RecordsPerS = float64(c.Records) / r.WallS
	r.MiBPerS = float64(r.InputBytes) / (1 << 20) / r.WallS
	for _, n := range nodes {
		n.shutdown(t)
	}
	if fault && hit == "" {
		t.Fatal("missed injection")
	}
	b.audit(t, job.ID, hit, injected, nodes, &r)
	if err := r.checkEvidence(); err != nil {
		t.Fatal("invalid execution evidence", scenario, err)
	}
	if err := b.request("DELETE", path, "", 204, nil); err != nil {
		t.Fatal(err)
	}
	return r
}
