package main

import (
	"context"
	"net/http/httptest"
	"testing"
	"testing/fstest"
	"time"

	"grid.local/grid/internal/config"
	"grid.local/grid/internal/postgres"
)

func TestDesktopDashboardBoundary(t *testing.T) {
	h := dashboard(fstest.MapFS{"index.html": {Data: []byte("home")}, "_next/app.js": {Data: []byte("script")}})
	for _, tc := range []struct {
		method, host, path string
		status             int
	}{
		{"GET", dashboardAddress, "/", 200}, {"HEAD", dashboardAddress, "/_next/app.js", 200},
		{"GET", "elsewhere", "/", 404}, {"GET", dashboardAddress, "/_next/", 404},
		{"GET", dashboardAddress, "/../.env", 404}, {"POST", dashboardAddress, "/", 404},
	} {
		r := httptest.NewRequest(tc.method, "http://"+tc.host+tc.path, nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.status || tc.path == "/" && tc.status == 200 && w.Body.String() != "home" {
			t.Errorf("%v: %v", tc, w.Code)
		}
	}
}

type replies chan string

func (c replies) Write(b []byte) (int, error) { c <- string(b); return len(b), nil }

func TestDesktopControlRejectsInvalidCommands(t *testing.T) {
	ctx, end := context.WithTimeout(context.Background(), time.Second*3)
	defer end()
	input := make(chan string, 4)
	output := make(replies, 4)
	go manage(ctx, config.Config{}, postgres.Store{}, input, output)
	for _, cmd := range []string{"invite ../test", "revoke id extra", "unexpected id", "invite "} {
		input <- cmd
		select {
		case s := <-output:
			if s != "refused\n" {
				t.Fatal("invalid command accepted")
			}
		case <-ctx.Done():
			t.Fatal("control timeout")
		}
	}
}
