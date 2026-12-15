package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "grid.local/grid/gen/grid/v1"
	"grid.local/grid/internal/config"
	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/pki"
	"grid.local/grid/internal/postgres"
	"grid.local/grid/internal/transport"
)

func TestCancelledStartup(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := run(ctx, config.Config{}, false, nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestDrainInFlightHTTP(t *testing.T) {
	for _, force := range []bool{false, true} {
		t.Run(fmt.Sprintf("force=%t", force), func(t *testing.T) {
			entered := make(chan struct{})
			release := make(chan struct{})
			web := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				close(entered)
				select {
				case <-r.Context().Done():
					return
				case <-release:
					w.WriteHeader(204)
				}
			})}
			trackUnstartedHTTP(web)
			listener, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer web.Close()
			go web.Serve(listener)
			response := make(chan int, 1)
			go func() {
				r, err := http.Get("http://" + listener.Addr().String())
				if err != nil {
					response <- 0
					return
				}
				r.Body.Close()
				response <- r.StatusCode
			}()
			select {
			case <-entered:
			case <-time.After(3 * time.Second):
				t.Fatal("request did not start")
			}
			timeout := 3 * time.Second
			if force {
				timeout = 100 * time.Millisecond
			}
			draining := make(chan struct{})
			web.RegisterOnShutdown(func() { close(draining) })
			done := make(chan error, 1)
			go func() { done <- drain(web, grpc.NewServer(), timeout) }()
			<-draining
			if !force {
				close(release)
			}
			err = <-done
			if force && !errors.Is(err, context.DeadlineExceeded) {
				t.Fatal(err)
			}
			if !force && err != nil {
				t.Fatal(err)
			}
			select {
			case code := <-response:
				if !force && code != 204 {
					t.Fatal(code)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("request not drained")
			}
		})
	}
}

func TestDrainSpeculativeConnection(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	web := &http.Server{ReadHeaderTimeout: 3 * time.Second}
	trackUnstartedHTTP(web)
	observed := make(chan struct{}, 1)
	update := web.ConnState
	web.ConnState = func(c net.Conn, state http.ConnState) {
		update(c, state)
		if state == http.StateNew {
			observed <- struct{}{}
		}
	}
	go web.Serve(listener)
	defer web.Close()
	conn, err := net.Dial("tcp", listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	select {
	case <-observed:
	case <-time.After(2 * time.Second):
		t.Fatal("connection not accepted")
	}
	if err := drain(web, grpc.NewServer(), time.Second); err != nil {
		t.Fatal(err)
	}
}

func isolated(t *testing.T) config.Config {
	t.Helper()
	dsn := os.Getenv("GRID_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set GRID_TEST_DATABASE_URL")
	}
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal("invalid test database URL")
	}
	pool, err := pgxpool.New(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	name := "controller_" + uuid.NewString()[:8]
	if _, err := pool.Exec(t.Context(), "CREATE SCHEMA "+name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := pool.Exec(context.Background(), "DROP SCHEMA "+name+" CASCADE"); err != nil {
			t.Error(err)
		}
	})
	q := u.Query()
	q.Set("search_path", name)
	u.RawQuery = q.Encode()
	dir := t.TempDir()
	if err := pki.Init(dir); err != nil {
		t.Fatal(err)
	}
	return config.Config{TLSDir: dir, Database: u.String(), RPC: "127.0.0.1:0", HTTP: "127.0.0.1:0", Token: "controller-test-only", LeaseSeconds: 60, ShutdownTimeout: 3 * time.Second}
}

func credentialStore(t *testing.T, c config.Config) postgres.Store {
	t.Helper()
	pool, err := pgxpool.New(t.Context(), c.Database)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return postgres.Store{Pool: pool}
}

func issue(t *testing.T, c config.Config, id string, approve bool) config.Config {
	t.Helper()
	dir := t.TempDir() + "/worker"
	fingerprint, err := pki.Issue(c.TLSDir, dir, id)
	if err != nil {
		t.Fatal(err)
	}
	if approve {
		if err := credentialStore(t, c).Approve(t.Context(), id, fingerprint); err != nil {
			t.Fatal(err)
		}
	}
	c.TLSDir = dir
	c.Token = ""
	return c
}

func workerClient(t *testing.T, c config.Config) pb.GridServiceClient {
	t.Helper()
	conn, err := transport.DialWorker(c)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	return pb.NewGridServiceClient(conn)
}

func TestBindFailureReleasesListeners(t *testing.T) {
	c := isolated(t)
	busy, err := net.Listen("tcp", c.HTTP)
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	c.HTTP = busy.Addr().String()
	free, err := net.Listen("tcp", c.RPC)
	if err != nil {
		t.Fatal(err)
	}
	c.RPC = free.Addr().String()
	free.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := run(ctx, c, false, nil); err == nil || err.Error() != "bind HTTP failed" {
		t.Fatal(err)
	}
	again, err := net.Listen("tcp", c.RPC)
	if err != nil {
		t.Fatal(err)
	}
	again.Close()
}

type live struct {
	cfg  config.Config
	rpc  pb.GridServiceClient
	stop func()
}

func start(t *testing.T, c config.Config) live {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	started := make(chan endpoints, 1)
	done := make(chan error, 1)
	go func() { done <- run(ctx, c, false, func(e endpoints) { started <- e }) }()
	select {
	case e := <-started:
		c.RPC, c.HTTP = e.RPC, e.HTTP
	case err := <-done:
		cancel()
		t.Fatal("startup", err)
	case <-time.After(20 * time.Second):
		cancel()
		t.Fatal("startup timeout")
	}
	stop := sync.OnceFunc(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(6 * time.Second):
			t.Error("shutdown timeout")
		}
	})
	t.Cleanup(stop)
	conn, err := transport.Dial(c)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	return live{c, pb.NewGridServiceClient(conn), stop}
}

func (l live) request(method, path, body string, want int, out any) error {
	req, err := http.NewRequest(method, "http://"+l.cfg.HTTP+path, strings.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+l.cfg.Token)
	req.Header.Set("Content-Type", "application/json")
	r, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	defer r.Body.Close()
	data, err := io.ReadAll(r.Body)
	if err != nil {
		return err
	}
	if r.StatusCode != want {
		return fmt.Errorf("%s returned %d %s", path, r.StatusCode, data)
	}
	if strings.Contains(string(data), "session_id") || strings.Contains(string(data), "lease_id") {
		return errors.New("private fields returned")
	}
	if out != nil {
		return json.Unmarshal(data, out)
	}
	return nil
}

func TestRestartPreservesExecution(t *testing.T) {
	c := isolated(t)
	ctx := t.Context()
	l := start(t, c)
	get := func(path string, out any) {
		t.Helper()
		if err := l.request("GET", path, "", 200, out); err != nil {
			t.Fatal(err)
		}
	}
	get("/healthz", nil)
	get("/readyz", nil)
	var cluster execution.Cluster
	get("/v1/cluster", &cluster)
	bundle := issue(t, l.cfg, "desk", true)
	agent := workerClient(t, bundle)
	reg, err := agent.RegisterWorker(ctx, &pb.RegisterWorkerRequest{WorkerId: "desk", CpuSlots: 1, MemoryMib: 128})
	if err != nil || reg.ClusterId != cluster.ID || reg.SessionId == "" {
		t.Fatal("registration", err)
	}
	var job struct {
		ID string `json:"job_id"`
	}
	if err := l.request("POST", "/v1/jobs", `{"input_keys":["datasets/a","datasets/b","datasets/c"]}`, 201, &job); err != nil {
		t.Fatal(err)
	}
	claim := func() *pb.Assignment {
		t.Helper()
		out, err := agent.Claim(ctx, &pb.ClaimRequest{SupportsFencing: true, WorkerId: "desk", SessionId: reg.SessionId, CpuSlots: 1, MemoryMib: 128})
		if err != nil || out.Assignment == nil {
			t.Fatal("claim failed", err)
		}
		return out.Assignment
	}
	report := func(a *pb.Assignment) error {
		_, err := agent.Report(ctx, &pb.ReportRequest{TaskId: a.TaskId, LeaseId: a.LeaseId, AttemptId: a.AttemptId, FencingToken: a.FencingToken, Outcome: &pb.ReportRequest_Lines{Lines: 7}})
		return err
	}
	if err := report(claim()); err != nil {
		t.Fatal(err)
	}
	active := claim()
	if active.AttemptId == "" || active.AttemptId == active.LeaseId {
		t.Fatal("invalid attempt identity")
	}
	for range 2 {
		if _, err := agent.Report(ctx, &pb.ReportRequest{TaskId: active.TaskId, LeaseId: active.LeaseId, AttemptId: active.AttemptId, FencingToken: active.FencingToken, Outcome: &pb.ReportRequest_Started{Started: true}}); err != nil {
			t.Fatal(err)
		}
	}
	l.stop()
	// Reuse the same addresses and database with a fresh connection pool.
	l = start(t, l.cfg)
	agent = workerClient(t, bundle)
	var after execution.Cluster
	get("/v1/cluster", &after)
	if after.ID != cluster.ID {
		t.Fatal("identity changed")
	}
	var workers []execution.Worker
	get("/v1/workers", &workers)
	if len(workers) != 1 || workers[0].ID != "desk" || workers[0].LeftAt != nil {
		t.Fatal(workers)
	}
	var task execution.Task
	get("/v1/tasks/"+active.TaskId, &task)
	if task.State != execution.Running || task.Attempts != 1 || task.ExpiresAt == nil || task.AttemptID == nil || *task.AttemptID != active.AttemptId {
		t.Fatal(task)
	}
	if err := report(active); err != nil {
		t.Fatal(err)
	}
	last := claim()
	path := "/v1/jobs/" + job.ID
	for range 2 {
		if err := l.request("POST", path+"/cancel", "", 204, nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := report(last); status.Code(err) != codes.FailedPrecondition {
		t.Fatal(err)
	}
	l.stop()
	l = start(t, l.cfg)
	var total execution.Job
	get(path, &total)
	if total.State != execution.Cancelled || total.Lines != 14 || total.Completed != 2 {
		t.Fatal(total)
	}
	var tasks []execution.Task
	get(path+"/tasks", &tasks)
	if len(tasks) != 3 {
		t.Fatal(tasks)
	}
	get("/v1/tasks/"+last.TaskId, &task)
	if task.State != execution.Cancelled || task.WorkerID != nil || task.ExpiresAt != nil {
		t.Fatal(task)
	}
	if err := l.request("GET", "/v1/tasks/"+uuid.NewString(), "", 404, nil); err != nil {
		t.Fatal(err)
	}
}

func TestConcurrentSubmissions(t *testing.T) {
	l := start(t, isolated(t))
	const n = 20
	ids := make(chan string, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			if i%2 == 0 {
				var j struct {
					ID string `json:"job_id"`
				}
				if err := l.request("POST", "/v1/jobs", `{"input_keys":["datasets/a"]}`, 201, &j); err != nil {
					t.Error(err)
					return
				}
				ids <- j.ID
			} else {
				j, err := l.rpc.Submit(t.Context(), &pb.SubmitRequest{InputKeys: []string{"datasets/a"}})
				if err != nil {
					t.Error(err)
					return
				}
				ids <- j.JobId
			}
		})
	}
	wg.Wait()
	close(ids)
	seen := map[string]bool{}
	for id := range ids {
		seen[id] = true
	}
	var jobs []execution.Job
	if err := l.request("GET", "/v1/jobs", "", 200, &jobs); err != nil {
		t.Fatal(err)
	}
	if len(seen) != n || len(jobs) != n {
		t.Fatal(len(seen), len(jobs))
	}
	for _, j := range jobs {
		if !seen[j.ID] || j.State != execution.Queued || j.Partitions != 1 {
			t.Fatal(j)
		}
	}
}
