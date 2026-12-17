package controller

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"grid.local/grid/internal/monitor"
)

type historyFixture struct{ Repository }

func (historyFixture) ExecutionPage(_ context.Context, _, _ string, after int64) (monitor.Page, error) {
	p := monitor.Page{State: "cancelled", Head: 9}
	if after < 9 {
		p.Rows = []json.RawMessage{json.RawMessage(`{"seq":9,"state":"cancelled","kind":"state"}`)}
	}
	return p, nil
}

func TestMonitorConcurrentReplayGap(t *testing.T) {
	s := &Server{Jobs: historyFixture{}}
	server := httptest.NewServer(s.HTTP("test", func() bool { return true }))
	defer server.Close()
	path := server.URL + "/v1/jobs/" + uuid.NewString() + "/tasks/" + uuid.NewString() + "/events"
	client := &http.Client{Timeout: 4 * time.Second}
	var wg sync.WaitGroup
	for i := range 12 {
		wg.Go(func() {
			req, e := http.NewRequest("GET", path, nil)
			if e != nil {
				t.Error(e)
				return
			}
			req.Header.Set("Authorization", "Bearer test")
			req.Header.Set("Last-Event-ID", []string{"4", "8", "9"}[i%3])
			res, e := client.Do(req)
			if e != nil {
				t.Error(e)
				return
			}
			defer res.Body.Close()
			b, e := io.ReadAll(res.Body)
			body := string(b)
			if e != nil || res.StatusCode != 200 || res.Header.Get("Cache-Control") != "no-store" || res.Header.Get("Content-Type") != "text/event-stream" ||
				strings.Contains(body, "event: gap") != (i%3 == 0) || strings.Contains(body, "event: execution") != (i%3 != 2) || !strings.Contains(body, "event: end\n") ||
				!strings.Contains(body, "cancelled") {
				t.Errorf("bad replay for reader %d: %v %s", i, e, body)
			}
		})
	}
	wg.Wait()
}
