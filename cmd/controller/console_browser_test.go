package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"grid.local/grid/internal/ingest"
	"grid.local/grid/internal/sandbox"
	"grid.local/grid/internal/scheduler"
	"grid.local/grid/internal/storage"
)

// The browser reaches the real controller through the same loopback origin
// as an operator. All jobs and uploads belong to the test's own schema.
func TestConsoleBrowser(t *testing.T) {
	if os.Getenv("GRID_TEST_WEB") != "true" {
		t.Skip("set GRID_TEST_WEB to run the browser against the real cluster")
	}
	image := os.Getenv("GRID_TEST_IMAGE_ID")
	if image == "" {
		t.Fatal("set GRID_TEST_IMAGE_ID for this browser integration test")
	}
	cfg := storageConfig(t)
	cfg.HTTP = "127.0.0.1:55052"
	cfg.Scheduling = scheduler.Defaults()
	objects, err := storage.Connect(cfg.Objects)
	if err != nil {
		t.Fatal(err)
	}
	catalog := credentialStore(t, cfg)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		rows, err := catalog.Pool.Query(ctx, "SELECT dataset_id::text,id::text FROM dataset_files")
		if err != nil {
			t.Error(err)
			return
		}
		defer rows.Close()
		for rows.Next() {
			var dataset, file string
			if err := rows.Scan(&dataset, &file); err != nil {
				t.Error(err)
				return
			}
			if err := objects.Delete(ctx, ingest.Key(dataset, file)); err != nil {
				t.Error(err)
			}
		}
		if err := rows.Err(); err != nil {
			t.Error(err)
		}
	})
	live := start(t, cfg)
	ctx, cancel := context.WithTimeout(t.Context(), 80*time.Second)
	defer cancel()
	executor, err := sandbox.New(ctx, image, 1, 64, 1)
	if err != nil {
		t.Fatal(err)
	}
	if !executor.SupportsPredefined() {
		t.Fatal("test image lacks predefined operations")
	}
	runWorker(t, live, executor, 30*time.Second)
	for {
		workers, err := catalog.Workers(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(workers) > 0 {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("worker did not register")
		case <-time.After(100 * time.Millisecond):
		}
	}
	browser := exec.CommandContext(ctx, "node", "node_modules/@playwright/test/cli.js", "test", "--config", "apps/web/playwright.config.ts")
	browser.Dir = filepath.Join("..", "..")
	browser.Env = append(os.Environ(), "GRID_TEST_WEB_TOKEN="+cfg.Token)
	browser.Stdout = os.Stdout
	browser.Stderr = os.Stderr
	if err := browser.Run(); err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			t.Fatal("browser timed out")
		}
		t.Fatal(err)
	}
}
