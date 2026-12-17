package main

import (
	"bufio"
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/workload/buildjob"
)

func TestMonitorRestartAndOperatorCancel(t *testing.T) {
	cfg := isolated(t)
	first := start(t, cfg)
	db := credentialStore(t, cfg)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	a := &buildjob.Approval{Worker: "local", Package: strings.Repeat("a", 64), Image: "sha256:" + strings.Repeat("b", 64), Profile: "node", CPU: 50, RAM: 512, Seconds: 20, Version: "18"}
	job, err := db.SubmitBuild(ctx, a, execution.Policy{})
	if err != nil {
		t.Fatal(err)
	}
	tasks, err := db.Tasks(ctx, job)
	if err != nil || len(tasks) != 1 {
		t.Fatal(err)
	}
	open := func(l live, cursor string) io.ReadCloser {
		t.Helper()
		req, e := http.NewRequestWithContext(ctx, "GET", "http://"+l.cfg.HTTP+"/v1/jobs/"+job+"/tasks/"+tasks[0].ID+"/events", nil)
		if e != nil {
			t.Fatal(e)
		}
		req.Header.Set("Authorization", "Bearer "+l.cfg.Token)
		req.Header.Set("Last-Event-ID", cursor)
		res, e := http.DefaultClient.Do(req)
		if e != nil {
			t.Fatal(e)
		}
		if res.StatusCode != 200 {
			res.Body.Close()
			t.Fatal(res.StatusCode)
		}
		return res.Body
	}
	stream := open(first, "0")
	reader := bufio.NewReader(stream)
	if line, e := reader.ReadString('\n'); e != nil || line != "id: 1\n" {
		t.Fatal(line, e)
	}
	// A live reader must not pin graceful shutdown.
	first.stop()
	stream.Close()
	second := start(t, cfg)
	resumed := open(second, "1")
	defer resumed.Close()
	if err = second.request("POST", "/v1/jobs/"+job+"/cancel", "", 204, nil); err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(resumed)
	body := string(raw)
	if err != nil || strings.Count(body, "event: execution\n") != 1 || !strings.Contains(body, "id: 2\nevent: execution") || !strings.Contains(body, "cancelled") || !strings.Contains(body, "event: end") {
		t.Fatal("missing cancellation after reconnect", err, body)
	}
}
