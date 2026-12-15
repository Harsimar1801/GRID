package controller

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/workload/dataset"
)

type probeStore struct {
	Repository
	err error
}

func (p probeStore) Cluster(context.Context) (execution.Cluster, error) {
	return execution.Cluster{}, p.err
}
func (p probeStore) Recent(context.Context) ([]execution.Job, error) { return []execution.Job{}, p.err }

type completedStore struct{ Repository }

func (completedStore) Recent(context.Context) ([]execution.Job, error) {
	return []execution.Job{{ID: "job", State: execution.Succeeded, Partitions: 1, Completed: 1, Lines: 739}}, nil
}

func TestPublicFeedExcludesResults(t *testing.T) {
	h := (&Server{Jobs: completedStore{}}).HTTP("test", func() bool { return true })
	for _, tc := range []struct {
		path, token string
		code        int
		result      bool
	}{
		{"/jobs", "", 200, false}, {"/v1/jobs", "", 401, false}, {"/v1/jobs", "test", 200, true},
		{"/v1/datasets", "", 401, false}, {"/v1/jobs/job/artifact", "", 401, false},
		{"/v1/tasks/task/checkpoint", "", 401, false}, {"/v1/console/events", "", 401, false},
	} {
		req := httptest.NewRequest("GET", tc.path, nil)
		if tc.token != "" {
			req.Header.Set("Authorization", "Bearer "+tc.token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != tc.code {
			t.Fatal(tc.path, w.Code)
		}
		if tc.code == 200 {
			var data []map[string]any
			if json.Unmarshal(w.Body.Bytes(), &data) != nil || len(data) != 1 || data[0]["completed"] != float64(1) {
				t.Fatal("missing progress")
			}
			lines, ok := data[0]["lines"]
			if ok != tc.result || ok && lines != float64(739) || !ok && len(data[0]) != 4 {
				t.Fatal("wrong disclosure", tc.path)
			}
		}
	}
}

func TestProbes(t *testing.T) {
	for _, tc := range []struct {
		serving, db bool
		want        int
	}{{true, true, 200}, {false, true, 503}, {true, false, 503}} {
		db := probeStore{}
		if !tc.db {
			db.err = errors.New("private database details")
		}
		handler := (&Server{Jobs: db}).HTTP("test", func() bool { return tc.serving })
		for path, expected := range map[string]int{"/healthz": 200, "/readyz": tc.want} {
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
			if w.Code != expected || strings.Contains(w.Body.String(), "private") {
				t.Errorf("%s %d %s", path, w.Code, w.Body)
			}
		}
	}
}

func TestJSONErrors(t *testing.T) {
	srv := &Server{Adapter: dataset.Lines{}, Jobs: probeStore{err: errors.New("secret DSN")}}
	handler := srv.HTTP("test", func() bool { return true })
	for _, tc := range []struct {
		method, path, body, token, code string
		want                            int
	}{
		{"GET", "/v1/jobs", "", "", "Unauthenticated", 401},
		{"GET", "/v1/jobs", "", "wrong", "Unauthenticated", 401},
		{"GET", "/v1/jobs", "", "test", "Internal", 500},
		{"GET", "/v1/tasks/oops", "", "test", "InvalidArgument", 400},
		{"POST", "/v1/jobs", "{}{}", "test", "InvalidArgument", 400},
		{"POST", "/v1/jobs", `{"input_keys":["datasets/test"],"command":"bad"}`, "test", "InvalidArgument", 400},
		{"POST", "/v1/jobs", `{"input_keys":["../path"]}`, "test", "InvalidArgument", 400},
		{"POST", "/v1/jobs", `{"input_keys":["` + strings.Repeat("a", 513<<10) + `"]}`, "test", "ResourceExhausted", 413},
		{"PUT", "/v1/jobs", "", "test", "MethodNotAllowed", 405},
		{"GET", "/unknown", "", "test", "NotFound", 404},
		{"GET", "/jobs", "", "", "PermissionDenied", 403},
	} {
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		if tc.token != "" {
			req.Header.Set("Authorization", "Bearer "+tc.token)
		}
		if tc.path == "/jobs" {
			req.Header.Set("Origin", "https://invalid.example")
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		var msg struct {
			Error apiError `json:"error"`
		}
		if w.Code != tc.want || w.Header().Get("Content-Type") != "application/json" || json.Unmarshal(w.Body.Bytes(), &msg) != nil || msg.Error.Code != tc.code || msg.Error.Message == "" || strings.Contains(w.Body.String(), "secret") {
			t.Errorf("%s %s: %d %s", tc.method, tc.path, w.Code, w.Body)
		}
		if tc.want == http.StatusMethodNotAllowed && w.Header().Get("Allow") == "" {
			t.Error("missing Allow")
		}
	}
}
