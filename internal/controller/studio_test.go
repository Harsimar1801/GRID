package controller

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"grid.local/grid/internal/ingest"
	"grid.local/grid/internal/workload/pythonjob"
)

type studioFixture struct{ Repository }

func TestAmbiguousWorkloadPolicy(t *testing.T) {
	h := (&Server{Datasets: &ingest.Service{}}).HTTP("operator", func() bool { return true })
	for route, body := range map[string]string{
		"/v1/workloads":                `{"runtime":"grid.python.v1","dataset_id":"aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa","policy":{"side_effect_free":false,"SIDE_EFFECT_FREE":true,"max_attempts":2}}`,
		"/v1/workloads/specifications": `{"version":1,"category":"python","retry":{"side_effect_free":false,"side_effect_free":true}}`,
	} {
		r := httptest.NewRequest("POST", route, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer operator")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 400 {
			t.Errorf("%s: expected rejection before adapter resolution, got %d", route, w.Code)
		}
	}
}

func (studioFixture) RuntimeCounts(context.Context, string, time.Duration) (int, int, error) {
	return 0, 0, nil
}

func TestStudioApprovalProjection(t *testing.T) {
	p := &pythonjob.Approval{Worker: "private-owner", Package: strings.Repeat("a", 64), Input: strings.Repeat("b", 64), Image: "sha256:" + strings.Repeat("c", 64), Version: "3.13", CPU: 50, RAM: 128, Seconds: 30, Args: []string{"private-argument"}}
	s := &Server{Jobs: studioFixture{}, PythonApproval: p}
	handler := s.HTTP("operator", func() bool { return true })
	for _, auth := range []bool{false, true} {
		req := httptest.NewRequest("GET", "/v1/runtimes", nil)
		if auth {
			req.Header.Set("Authorization", "Bearer operator")
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if !auth {
			if w.Code != 401 || strings.Contains(w.Body.String(), p.Package) {
				t.Fatal("unauthorized approval disclosure")
			}
			continue
		}
		var rows []map[string]any
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &rows) != nil || len(rows) != 2 {
			t.Fatal("missing operator projection")
		}
		r := rows[1]
		if r["package_sha256"] != p.Package || r["input_sha256"] != p.Input || r["project_sha256"] != p.ID() || r["cpu_percent"] != float64(p.CPU) || r["ram_mib"] != float64(p.RAM) || r["timeout_seconds"] != float64(p.Seconds) {
			t.Fatal("incorrect approval metadata")
		}
		if strings.Contains(w.Body.String(), "private-") || r["args"] != nil || r["worker"] != nil {
			t.Fatal("private approval fields leaked")
		}
	}
}
