package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
)

func TestPhase66CLIParallelPaths(t *testing.T) {
	plan, err := parseCommand("workload submit", []string{"spec.json", "--parallel", "--idempotency-key", "phase66"})
	if err != nil || plan.path != "/v1/workloads/specifications?execution=parallel" || plan.key != "phase66" {
		t.Fatal(plan, err)
	}
	job := uuid.NewString()
	plan, err = parseCommand("workload status", []string{job, "--graph"})
	if err != nil || plan.path != "/v1/jobs/"+job+"/application" {
		t.Fatal(plan, err)
	}
	if _, err = parseCommand("workload submit", []string{"spec.json", "--idempotency-key="}); err == nil {
		t.Fatal("accepted empty key")
	}
}

func TestOperatorCommands(t *testing.T) {
	job, task := uuid.NewString(), uuid.NewString()
	root := "/v1/jobs/" + job
	base := root + "/tasks/" + task
	data := []byte("artifact\n")
	var reads atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer cli-fixture" {
			http.Error(w, "denied", 401)
			return
		}
		switch r.Method + " " + r.URL.Path {
		case "GET " + base + "/events":
			w.Header().Set("Content-Type", "text/event-stream")
			read := reads.Add(1)
			if read == 1 && r.Header.Get("Last-Event-ID") == "0" {
				fmt.Fprint(w, "id: 1\nevent: execution\ndata: {\"kind\":\"stdout\"}\n\n")
				return
			}
			if read == 2 && r.Header.Get("Last-Event-ID") == "1" {
				fmt.Fprint(w, "id: 3\nevent: gap\ndata: {\"from\":2,\"to\":3}\n\nid: 3\nevent: end\ndata: {\"state\":\"completed\"}\n\n")
				return
			}
			t.Error("unexpected cursor", r.Header.Get("Last-Event-ID"))
		case "GET " + base + "/artifacts/file", "GET " + base + "/artifacts/damaged", "GET " + root + "/artifact":
			w.Header().Set("Content-Length", strconv.Itoa(len(data)))
			w.Header().Set("X-Checksum-SHA256", fmt.Sprintf("%x", sha256.Sum256(data)))
			if strings.HasSuffix(r.URL.Path, "damaged") {
				fmt.Fprint(w, "corrupt!")
				return
			}
			w.Write(data)
		case "POST /v1/workloads/specifications":
			body, _ := io.ReadAll(r.Body)
			if r.Header.Get("Idempotency-Key") != "demo" || string(body) != `{"version":1}` {
				t.Error("incorrect submission request")
			}
			w.WriteHeader(201)
			fmt.Fprintf(w, `{"job_id":%q}`, job)
		case "POST " + root + "/cancel":
			w.WriteHeader(204)
		case "GET /v1/cluster", "GET /v1/console/overview", "GET /v1/workers", "GET /v1/runtime-profiles", "GET /v1/workers/alpha/runtimes", "GET " + root, "GET " + root + "/tasks", "GET " + base + "/artifacts":
			fmt.Fprintf(w, `{"path":%q}`, r.URL.Path)
		default:
			t.Error("unexpected request", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	dir := t.TempDir()
	var output bytes.Buffer
	a := app{strings.NewReader(""), &output, dir, func(string) string { return "cli-fixture" }}
	run := func(args ...string) string {
		t.Helper()
		output.Reset()
		if err := a.run(t.Context(), append([]string{"--profile", "lab"}, args...)); err != nil {
			t.Fatal(args, err)
		}
		return output.String()
	}
	run("profile", "set", server.URL)
	for _, args := range [][]string{
		{"profile", "show"}, {"auth", "status"}, {"cluster", "status"}, {"workers", "list"}, {"runtimes", "list"}, {"runtimes", "list", "alpha"},
		{"workload", "status", job}, {"workload", "status", job, "--tasks"}, {"workload", "cancel", job}, {"artifact", "list", job, task},
	} {
		if got := run(args...); !strings.HasPrefix(got, "{") {
			t.Fatal(args, got)
		}
	}
	spec := filepath.Join(dir, "spec.json")
	if err := os.WriteFile(spec, []byte(`{"version":1}`), 0600); err != nil {
		t.Fatal(err)
	}
	if got := run("workload", "submit", spec, "--idempotency-key", "demo"); !strings.Contains(got, job) {
		t.Fatal(got)
	}
	if got := run("workload", "logs", job, task, "--follow"); strings.Count(got, "\n") != 3 || !strings.Contains(got, `"event":"gap"`) {
		t.Fatal(got)
	}
	destination := filepath.Join(dir, "report")
	run("artifact", "download", job, task, "file", destination)
	run("artifact", "download-job", job, filepath.Join(dir, "merged"))
	if blob, err := os.ReadFile(destination); err != nil || !bytes.Equal(blob, data) {
		t.Fatal(err)
	}
	bad := filepath.Join(dir, "broken")
	for _, attempt := range [][]string{{"file", destination}, {"damaged", bad}} {
		err := a.run(t.Context(), []string{"--profile", "lab", "artifact", "download", job, task, attempt[0], attempt[1]})
		if err == nil {
			t.Fatal("unexpected download success", attempt)
		}
	}
	if _, err := os.Stat(bad); !os.IsNotExist(err) {
		t.Fatal("corrupt artifact appeared", err)
	}
}

func TestControllerSafety(t *testing.T) {
	var calls atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1) }))
	defer target.Close()
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, 302)
	}))
	defer source.Close()
	c, err := newController(profile{origin: source.URL}, "private")
	if err != nil {
		t.Fatal(err)
	}
	c.http.CloseIdleConnections()
	if _, err = c.json(t.Context(), http.MethodGet, "/v1/cluster", nil, nil); err == nil || calls.Load() != 0 {
		t.Fatal("redirect followed", err, calls.Load())
	}
	for _, raw := range []string{"http://192.168.1.2", "http://localhost", "https://user:secret@controller", "https://controller/api", "https://controller/?other"} {
		if _, err := controllerURL(raw); err == nil {
			t.Fatal("accepted", raw)
		}
	}
	if _, err := controllerURL("https://controller.example"); err != nil {
		t.Fatal(err)
	}
	if _, err = c.json(t.Context(), http.MethodGet, "/v1/cluster", nil, nil); strings.Contains(fmt.Sprint(err), "private") {
		t.Fatal("credential in error")
	}
}

func TestProjectPack(t *testing.T) {
	dir := t.TempDir()
	project := t.TempDir()
	for name, data := range map[string]string{"grid.json": `{"version":1,"runtime":"python","entry_point":"main.py","inputs":[],"dependencies":[]}`, "main.py": "print(42)\n"} {
		if err := os.WriteFile(filepath.Join(project, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	a := app{out: io.Discard}
	dst := filepath.Join(dir, "project.zip")
	args := []string{"project", "pack", project, dst}
	if err := a.run(t.Context(), args); err != nil {
		t.Fatal(err)
	}
	if err := a.run(t.Context(), args); !os.IsExist(err) {
		t.Fatal("existing ZIP was not protected", err)
	}
}

func TestArtifactResume(t *testing.T) {
	for _, mode := range []string{"resume", "changed", "ignored", "wrong offset", "revoked", "corrupted"} {
		t.Run(mode, func(t *testing.T) {
			data := []byte("verified artifact")
			hash := fmt.Sprintf("%x", sha256.Sum256(data))
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer fixture" {
					t.Error("authorization missing")
				}
				w.Header().Set("Accept-Ranges", "bytes")
				w.Header().Set("ETag", strconv.Quote(hash))
				w.Header().Set("X-Checksum-SHA256", hash)
				if calls.Add(1) == 1 {
					w.Header().Set("Content-Length", strconv.Itoa(len(data)))
					w.Write(data[:6])
					return
				}
				if r.Header.Get("Range") != "bytes=6-" || r.Header.Get("If-Range") != strconv.Quote(hash) {
					t.Error("wrong resume request")
				}
				w.Header().Set("Content-Range", fmt.Sprintf("bytes 6-%d/%d", len(data)-1, len(data)))
				switch mode {
				case "changed":
					w.Header().Set("ETag", strconv.Quote("different"))
				case "ignored":
					w.Write(data)
					return
				case "wrong offset":
					w.Header().Set("Content-Range", "bytes 5-15/17")
				case "revoked":
					w.WriteHeader(403)
					return
				}
				w.WriteHeader(206)
				body := bytes.Clone(data[6:])
				if mode == "corrupted" {
					body[0] ^= 1
				}
				w.Write(body)
			}))
			defer server.Close()
			client := controller{origin: server.URL, http: server.Client(), token: "fixture"}
			dest := filepath.Join(t.TempDir(), "download")
			_, err := client.download(t.Context(), "/file", dest)
			b, readErr := os.ReadFile(dest)
			if calls.Load() != 2 || mode == "resume" && (err != nil || !bytes.Equal(b, data)) || mode != "resume" && (err == nil || !os.IsNotExist(readErr)) {
				t.Fatal(err, readErr, calls.Load())
			}
		})
	}
}
