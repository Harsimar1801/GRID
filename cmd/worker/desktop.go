package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"grid.local/grid/internal/config"
	"grid.local/grid/internal/pki"
	"grid.local/grid/internal/sandbox"
)

// Desktop mode receives one bounded command through an inherited anonymous
// pipe. The native owner closes the pipe on stop, exit or loss of the parent.
type desktopRequest struct {
	Action   string
	Consent  bool
	Pin      string
	Settings struct {
		Address, Image                  string
		CPU, RAM, Tasks, Minimum, Drain int
		Charging                        bool
	}
}

func desktopConfig(req desktopRequest) (config.Config, string, error) {
	var zero config.Config
	s := req.Settings
	if req.Action != "enroll" && (req.Action != "start" || !req.Consent || s.Image == "") {
		return zero, "", errors.New("Participation requires consent and a pinned image.")
	}
	pair, err := pki.Pair("bundle", "worker")
	if err != nil {
		return zero, "", errors.New("Install the issued worker certificate and key in the bundle folder.")
	}
	cert, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return zero, "", errors.New("Invalid worker certificate.")
	}
	roots, err := pki.Roots("bundle")
	if err != nil {
		return zero, "", errors.New("Install the issued CA certificate in the bundle folder.")
	}
	if _, err := cert.Verify(x509.VerifyOptions{Roots: roots, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}); err != nil {
		return zero, "", errors.New("Worker certificate expired or untrusted. Request a new bundle.")
	}
	digest := sha256.Sum256(cert.Raw)
	pin := hex.EncodeToString(digest[:])
	if req.Action == "start" && pin != req.Pin {
		return zero, "", errors.New("Worker certificate changed. Enroll again.")
	}
	values := map[string]string{
		"GRID_PARTICIPATE": "true", "GRID_TLS_DIR": "bundle", "GRID_RPC_ADDR": s.Address,
		"GRID_WORKER_ID": cert.Subject.CommonName, "GRID_CPU_SLOTS": strconv.Itoa(s.CPU),
		"GRID_MEMORY_MIB": strconv.Itoa(s.RAM), "GRID_MAX_CONCURRENT_TASKS": strconv.Itoa(s.Tasks),
		"GRID_CHARGING_ONLY": strconv.FormatBool(s.Charging), "GRID_MIN_BATTERY_PERCENT": strconv.Itoa(s.Minimum),
		"GRID_BATTERY_DRAIN_PERCENT": strconv.Itoa(s.Drain), "GRID_WORKER_PAUSE_FILE": "paused",
		"GRID_TELEMETRY_INTERVAL": "15s",
	}
	if req.Action == "start" {
		values["GRID_EXECUTION_IMAGE_ID"] = s.Image
	}
	c, err := config.WorkerSettings(values)
	if err != nil || c.Offer.WorkerID == "" {
		return zero, "", errors.New("Check controller address, worker ID and contribution limits.")
	}
	c.WorkerStateDir = "."
	c.WorkerFingerprint = pin
	return c, pin, nil
}

func desktop(in io.Reader, out io.Writer) bool {
	slog.SetDefault(slog.New(slog.NewJSONHandler(out, &slog.HandlerOptions{Level: slog.LevelDebug})))
	input := bufio.NewReaderSize(in, 4096)
	line, err := input.ReadSlice('\n')
	var req desktopRequest
	if err != nil || json.Unmarshal(line, &req) != nil {
		return false
	}
	cfg, pin, err := desktopConfig(req)
	if err != nil {
		slog.Error("desktop error", "reason", err.Error())
		return false
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _, _ = input.ReadByte(); cancel() }()
	var registered func()
	ok := false
	if req.Action == "enroll" {
		deadline, stop := context.WithTimeout(ctx, 15*time.Second)
		defer stop()
		ctx = deadline
		registered = func() {
			slog.Info("enrolled", "worker_id", cfg.Offer.WorkerID, "fingerprint", pin)
			ok = true
			cancel()
		}
	}
	if err = runAgent(ctx, cfg, registered); err != nil {
		reason := "Check the controller address and issued bundle."
		for _, known := range []error{sandbox.ErrRuntime, sandbox.ErrImage, sandbox.ErrLimits, sandbox.ErrLaunch, sandbox.ErrCleanup} {
			if errors.Is(err, known) {
				reason = strings.ReplaceAll(known.Error(), "GRID_EXECUTION_IMAGE_ID", "the pinned image")
				break
			}
		}
		slog.Error("desktop error", "reason", reason)
		return false
	}
	return ok || req.Action == "start" && ctx.Err() != nil
}
