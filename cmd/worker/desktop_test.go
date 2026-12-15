package main

import (
	"os"
	"testing"

	"grid.local/grid/internal/pki"
	"grid.local/grid/internal/transport"
)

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
