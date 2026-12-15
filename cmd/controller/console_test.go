package main

import (
	"bufio"
	"context"
	pb "grid.local/grid/gen/grid/v1"
	"net/http"
	"testing"
	"time"
)

func TestConsoleAccessAndEvents(t *testing.T) {
	l := start(t, isolated(t))
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	call := func(method, path, origin string, auth bool, want int) *http.Response {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, method, "http://"+l.cfg.HTTP+"/v1/console/"+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		if auth {
			req.Header.Set("Authorization", "Bearer "+l.cfg.Token)
		}
		req.Header.Set("Origin", origin)
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		if r.StatusCode != want {
			t.Fatalf("expected %d, got %d", want, r.StatusCode)
		}
		if want != 403 && r.Header.Get("Access-Control-Allow-Origin") != origin {
			t.Fatal("incorrect allowed origin")
		}
		return r
	}
	const local = "http://127.0.0.1:3000"
	call("OPTIONS", "overview", local, false, 204).Body.Close()
	call("GET", "overview", "https://example.org", true, 403).Body.Close()
	call("GET", "events", local, false, 401).Body.Close()
	call("GET", "overview", local, true, 200).Body.Close()
	stream := call("GET", "events", local, true, 200)
	defer stream.Body.Close()
	reader := bufio.NewReader(stream.Body)
	read := func() {
		t.Helper()
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				t.Fatal(err)
			}
			if line == "data: refresh\n" {
				return
			}
		}
	}
	read()
	if _, err := l.rpc.Submit(ctx, &pb.SubmitRequest{InputKeys: []string{"datasets/console"}}); err != nil {
		t.Fatal(err)
	}
	read()
}
