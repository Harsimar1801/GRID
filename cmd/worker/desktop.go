package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"grid.local/grid/internal/config"
	"grid.local/grid/internal/controljson"
	"grid.local/grid/internal/pairing"
	"grid.local/grid/internal/pki"
	"grid.local/grid/internal/runtimeprofile"
	"grid.local/grid/internal/sandbox"
)

// Desktop mode receives one bounded command through an inherited anonymous
// pipe. The native owner closes the pipe on stop, exit or loss of the parent.
type desktopRequest struct {
	reviewDir string
	Action    string
	Code      string
	Consent   bool
	Pin       string
	Category  string
	Kind      string
	ImageID   string
	Settings  struct {
		Address, Image                  string
		CPU, RAM, Tasks, Minimum, Drain int
		Charging                        bool
		ShareGPU                        bool  `json:"share_gpu"`
		RuntimeCacheMiB                 int64 `json:"runtime_cache_mib"`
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
		if req.Category != "" {
			keys, ok := desktopCategories[req.Category]
			if !ok {
				return zero, "", errors.New("Unsupported workload category.")
			}
			dir := req.reviewDir
			if dir == "" {
				dir = "runtimes"
			}
			values["GRID_WORKER_RUNTIME_REGISTRY"] = filepath.Join(dir, "profiles.json")
			values["GRID_RUNTIME_CACHE_BYTES"] = strconv.FormatInt(s.RuntimeCacheMiB<<20, 10)
			values["GRID_WORKER_"+keys+"_APPROVAL"] = filepath.Join(dir, req.Category+".json")
			switch req.Category {
			case "python", "native", "java", "build":
				values["GRID_WORKER_"+keys+"_BUNDLE"] = filepath.Join(dir, req.Category+".zip")
			}
		}
	}
	c, err := config.WorkerSettings(values)
	if err != nil || c.Offer.WorkerID == "" {
		return zero, "", errors.New("Check controller address, worker ID, contribution limits and the selected category's local approval and runtime registry.")
	}
	c.HideGPU = !s.ShareGPU
	c.WorkerStateDir = "."
	c.WorkerFingerprint = pin
	return c, pin, nil
}

func desktop(in io.Reader, out io.Writer) bool {
	slog.SetDefault(slog.New(slog.NewJSONHandler(out, &slog.HandlerOptions{Level: slog.LevelDebug})))
	input := bufio.NewReaderSize(in, 4096)
	line, err := input.ReadSlice('\n')
	var req desktopRequest
	dec := json.NewDecoder(bytes.NewReader(line))
	dec.DisallowUnknownFields()
	if err != nil || !controljson.Unique(line) || dec.Decode(&req) != nil {
		return false
	}
	if req.Settings.RuntimeCacheMiB < 0 || req.Settings.RuntimeCacheMiB > runtimeprofile.MaxBytes>>20 {
		slog.Error("desktop error", "reason", "Runtime storage limit must be between 0 and 65536 MiB.")
		return false
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _, _ = input.ReadByte(); cancel() }()
	if req.Action == "setup-pair" {
		if !req.Consent {
			return false
		}
		join, stop := context.WithTimeout(ctx, 12*time.Second)
		err := pairing.Claim(join, req.Settings.Address, req.Code, "bundle")
		stop()
		if err != nil {
			slog.Error("desktop error", "reason", err.Error())
			return false
		}
		req.Action = "enroll"
	} else if strings.HasPrefix(req.Action, "setup-") {
		if err := setup(ctx, req); err != nil {
			slog.Error("desktop error", "reason", err.Error())
			return false
		}
		return true
	}
	if req.Action == "start" && req.Kind != "" || req.Action == "runtime-inbox" || req.Action == "runtime-admit" || req.Action == "runtime-approve" || req.Action == "runtime-reject" || req.Action == "runtime-revoke" {
		dir := ""
		if req.Action == "start" {
			dir, err = os.MkdirTemp("", "grid-consent-*")
			if err != nil {
				return false
			}
			defer os.RemoveAll(dir)
		}
		if err = desktopReview(ctx, &req, out, dir); err != nil {
			slog.Error("desktop error", "reason", err.Error())
			return false
		}
		if req.Action != "start" {
			return true
		}
	}
	switch req.Action {
	case "runtime-status", "runtime-prepare", "runtime-clean":
		return desktopRuntime(ctx, req)
	}
	cfg, pin, err := desktopConfig(req)
	if err != nil {
		slog.Error("desktop error", "reason", err.Error())
		return false
	}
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

const desktopRegistry = "runtimes/profiles.json"

var desktopCategories = map[string]string{
	"python": "PYTHON", "native": "NATIVE", "java": "JAVA",
	"build": "BUILD", "video": "VIDEO", "scientific": "SCIENTIFIC",
}

func desktopRuntime(ctx context.Context, req desktopRequest) bool {
	ctx, stop := context.WithTimeout(ctx, 45*time.Second)
	defer stop()
	err := runDesktopRuntime(ctx, req)
	if err != nil {
		slog.Error("desktop error", "reason", err.Error())
	}
	return err == nil
}

func runDesktopRuntime(ctx context.Context, req desktopRequest) error {
	mutation := req.Action != "runtime-status"
	kind := runtimeprofile.Kind(req.Kind)
	if mutation && (!req.Consent || !kind.Valid()) {
		return errors.New("Confirm the selected runtime operation first.")
	}
	path := desktopRegistry
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		path = ""
	}
	registry, err := runtimeprofile.LoadRegistry(path)
	if err != nil {
		return err
	}
	cache, err := sandbox.NewRuntimeCache(".", registry, req.Settings.RuntimeCacheMiB<<20)
	if err != nil {
		return errors.New("Cannot open the local runtime cache.")
	}
	switch req.Action {
	case "runtime-prepare":
		profile, ok := registry.Find(kind)
		if !ok || profile.ImageID != req.ImageID {
			return errors.New("Review the current image ID in the local allowlist before preparing it.")
		}
		_, err = cache.Prepare(ctx, kind, req.ImageID)
	case "runtime-clean":
		err = cache.Clean(ctx, kind)
	}
	if ctx.Err() == nil {
		slog.Info("desktop runtime inventory", "inventory", cache.Discover(ctx))
	}
	for _, known := range []error{sandbox.ErrRuntimeImageMissing, sandbox.ErrRuntimeImageMismatch, sandbox.ErrRuntimeQuota, sandbox.ErrRuntime, sandbox.ErrRuntimeCache, sandbox.ErrCleanup} {
		if errors.Is(err, known) {
			return known
		}
	}
	if err != nil {
		return errors.New("Runtime operation failed. Check local Docker, image compatibility and cache permissions.")
	}
	return nil
}
