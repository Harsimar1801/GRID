package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"time"

	"grid.local/grid/internal/config"
	"grid.local/grid/internal/runtimeprofile"
	"grid.local/grid/internal/sandbox"
)

func runtimeCommand(ctx context.Context, c config.Config, args []string) error {
	cache, err := sandbox.NewRuntimeCache(c.WorkerStateDir, c.RuntimeProfiles, c.RuntimeCacheBytes)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	switch {
	case len(args) == 1 && args[0] == "status":
		return json.NewEncoder(os.Stdout).Encode(cache.Discover(ctx))
	case len(args) == 4 && args[0] == "prepare" && args[2] == "--approve":
		cap, err := cache.Prepare(ctx, runtimeprofile.Kind(args[1]), args[3])
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(cap)
	case len(args) == 6 && args[0] == "verify" && args[2] == "--approve" && args[4] == "--approve-code":
		if err := cache.VerifyIsolation(ctx, runtimeprofile.Kind(args[1]), args[3], args[5]); err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(map[string]bool{"isolation_verified": true})
	case len(args) == 6 && args[0] == "dependencies" && args[2] == "--approve-package" && args[4] == "--approve-image":
		file, err := os.Open(args[1])
		if err != nil {
			return errors.New("cannot open local project ZIP")
		}
		defer file.Close()
		info, err := file.Stat()
		if err != nil || !info.Mode().IsRegular() {
			return errors.New("expected a regular project ZIP file")
		}
		report, prepErr := cache.PrepareDependencies(ctx, file, args[3], args[5])
		return errors.Join(json.NewEncoder(os.Stdout).Encode(report), prepErr)
	case len(args) == 2 && args[0] == "clean":
		return cache.Clean(ctx, runtimeprofile.Kind(args[1]))
	default:
		return errors.New("usage: worker runtime status | prepare KIND --approve IMAGE_ID | verify python --approve IMAGE_ID --approve-code PROGRAM_SHA256 | dependencies ZIP --approve-package SHA256 --approve-image IMAGE_ID | clean KIND")
	}
}
