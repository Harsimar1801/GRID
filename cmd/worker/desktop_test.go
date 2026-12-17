package main

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"

	"grid.local/grid/internal/pki"
	"grid.local/grid/internal/runtimeprofile"
	"grid.local/grid/internal/sandbox"
	"grid.local/grid/internal/transport"
	"grid.local/grid/internal/workload/sciencejob"
)

func TestDesktopWireSettings(t *testing.T) {
	t.Chdir(t.TempDir())
	defer slog.SetDefault(slog.Default())
	for _, tc := range []struct {
		body string
		ok   bool
	}{
		{`{"action":"runtime-status","consent":false,"category":"","kind":"","imageId":"","pin":"","settings":{"address":"127.0.0.1:55051","image":"","cpu":1,"ram":512,"tasks":1,"charging":false,"minimum":0,"drain":0,"runtime_cache_mib":2048}}`, true},
		{`{"action":"runtime-status","settings":{"runtime_cache_mib":65537}}`, false},
		{`{"action":"runtime-status","consent":false,"Consent":true}`, false},
		{`{"action":"runtime-status","settings":{"unknown":1}}`, false},
	} {
		var out bytes.Buffer
		live, closePipe := io.Pipe()
		ok := desktop(io.MultiReader(strings.NewReader(tc.body+"\n"), live), &out)
		closePipe.Close()
		live.Close()
		if ok != tc.ok || ok && !strings.Contains(out.String(), `"limit_bytes":2147483648`) {
			t.Errorf("unexpected desktop reply, success=%v, expected=%v, reply=%q", ok, tc.ok, out.String())
		}
	}
}

func TestDesktopConsentAndIdentity(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("GRID_PARTICIPATE", "true")
	t.Setenv("GRID_EXECUTION_IMAGE_ID", "unexpected")
	if err := pki.Init("authority"); err != nil {
		t.Fatal(err)
	}
	if _, err := pki.Issue("authority", "bundle", "test-worker"); err != nil {
		t.Fatal(err)
	}
	var r desktopRequest
	r.Action = "enroll"
	s := &r.Settings
	s.Address = "localhost:55051"
	s.CPU = 2
	s.RAM = 256
	s.Tasks = 3
	s.Minimum = 15
	s.Drain = 20
	s.Charging = true
	s.Image = "pinned"
	cfg, pin, err := desktopConfig(r)
	if err != nil || cfg.ExecutionImageID != "" || cfg.Offer.WorkerID != "test-worker" || cfg.Token != "" {
		t.Fatal("unexpected enrollment configuration", err)
	}
	r.Action = "start"
	r.Pin = pin
	if _, _, err = desktopConfig(r); err == nil {
		t.Fatal("accepted without consent")
	}
	r.Consent = true
	r.Pin = "different"
	if _, _, err = desktopConfig(r); err == nil {
		t.Fatal("accepted changed certificate")
	}
	r.Pin = pin
	cfg, _, err = desktopConfig(r)
	if err != nil || cfg.Offer.MemoryMiB != 256 || cfg.Offer.CPU != 2 || cfg.MaxConcurrentTasks != 3 || cfg.Power.MinPercent != 15 || cfg.Power.DrainPercent != 20 || !cfg.Power.ChargingOnly || cfg.ExecutionImageID != "pinned" {
		t.Fatal("profile not applied", err)
	}
	s.Drain = 1
	if _, _, err = desktopConfig(r); err == nil {
		t.Fatal("bad power configuration accepted")
	}
	if err := os.Rename("bundle", "prior"); err != nil {
		t.Fatal(err)
	}
	if _, err := pki.Issue("authority", "bundle", "test-worker"); err != nil {
		t.Fatal(err)
	}
	if conn, err := transport.DialWorker(cfg); err == nil {
		conn.Close()
		t.Fatal("accepted credential replacement between consent and dial")
	}
}

func TestDesktopRuntimeCategoryIsOptIn(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := pki.Init("authority"); err != nil {
		t.Fatal(err)
	}
	if _, err := pki.Issue("authority", "bundle", "test-worker"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir("runtimes", 0700); err != nil {
		t.Fatal(err)
	}
	image := "sha256:" + strings.Repeat("a", 64)
	registry := `{"version":1,"profiles":[{"kind":"scientific","image_id":"` + image + `"}]}`
	if err := os.WriteFile(desktopRegistry, []byte(registry), 0600); err != nil {
		t.Fatal(err)
	}
	approval := sciencejob.Approval{Worker: "test-worker", Image: image, Version: "2.3.5+scipy1.16.3", CPU: 50, RAM: 512, Seconds: 15,
		Operation: sciencejob.Operation{Statistics: &sciencejob.Statistics{Values: []float64{1, 2}}}}
	if err := os.WriteFile("runtimes/scientific.json", approval.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	r := desktopRequest{Action: "enroll", Category: "scientific"}
	r.Settings.Address = "127.0.0.1:55051"
	r.Settings.Image = image
	r.Settings.CPU, r.Settings.RAM, r.Settings.Tasks = 1, 512, 1
	r.Settings.RuntimeCacheMiB = 2048
	enroll, pin, err := desktopConfig(r)
	if err != nil || enroll.ScientificApproval != nil {
		t.Fatal(err)
	}
	r.Action, r.Pin, r.Consent = "start", pin, true
	cfg, _, err := desktopConfig(r)
	if err != nil || cfg.ScientificApproval.ID() != approval.ID() || cfg.RuntimeCacheBytes != 2<<30 {
		t.Fatal("approval not loaded", err)
	}
	r.Category = "gpu"
	if _, _, err := desktopConfig(r); err == nil {
		t.Fatal("GPU authorization accepted")
	}
	r.Category = ""
	if cfg, _, err := desktopConfig(r); err != nil || cfg.ScientificApproval != nil || len(cfg.RuntimeProfiles.Profiles()) != 0 {
		t.Fatal("default was not dataset-only", err)
	}
	prepare := desktopRequest{Action: "runtime-prepare", Kind: "scientific", ImageID: image}
	if err := runDesktopRuntime(context.Background(), prepare); err == nil || !strings.Contains(err.Error(), "Confirm") {
		t.Fatal("preparation did not require consent", err)
	}
	prepare.Consent = true
	prepare.ImageID = "sha256:" + strings.Repeat("b", 64)
	if err := runDesktopRuntime(context.Background(), prepare); err == nil || !strings.Contains(err.Error(), "allowlist") {
		t.Fatal("invalid pin reached preparation", err)
	}
}

func TestDesktopRuntimeDocker(t *testing.T) {
	image := os.Getenv("GRID_TEST_RUNTIME_PYTHON_IMAGE")
	if image == "" {
		t.Skip("set a reviewed local Python image ID")
	}
	t.Chdir(t.TempDir())
	if err := os.Mkdir("runtimes", 0700); err != nil {
		t.Fatal(err)
	}
	raw := `{"version":1,"profiles":[{"kind":"python","image_id":"` + image + `"}]}`
	if err := os.WriteFile(desktopRegistry, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	req := desktopRequest{Action: "runtime-prepare", Kind: "python", ImageID: image, Consent: true}
	req.Settings.RuntimeCacheMiB = 2048
	registry, err := runtimeprofile.LoadRegistry(desktopRegistry)
	if err != nil {
		t.Fatal(err)
	}
	cache, err := sandbox.NewRuntimeCache(".", registry, 2<<30)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := cache.Clean(t.Context(), runtimeprofile.Python); err != nil {
			t.Error(err)
		}
	}()
	if err := runDesktopRuntime(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	ready := cache.Discover(t.Context())
	if ready.Used == 0 || ready.Profiles[0].Status != runtimeprofile.Ready || ready.Profiles[0].Version == "" {
		t.Fatal("runtime did not become ready")
	}
	req.Action = "runtime-clean"
	if err := runDesktopRuntime(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	if clean := cache.Discover(t.Context()); clean.Used != 0 || clean.Profiles[0].Status != runtimeprofile.Unprepared {
		t.Fatal("runtime cache was not cleaned")
	}
}
