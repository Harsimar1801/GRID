package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"grid.local/grid/internal/config"
)

func main() {
	c, err := config.Load("controller")
	if err != nil {
		slog.Error("configuration", "error", err)
		os.Exit(1)
	}
	if len(os.Args) > 2 || len(os.Args) == 2 && os.Args[1] != "migrate" && os.Args[1] != "verify-results" && os.Args[1] != "--desktop" {
		slog.Error("usage: controller [migrate|verify-results]")
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if len(os.Args) == 2 && os.Args[1] == "verify-results" {
		err = verifyResults(ctx, c.Database)
	} else if len(os.Args) == 2 && os.Args[1] == "--desktop" {
		err = desktopController(ctx, c)
	} else {
		err = run(ctx, c, len(os.Args) == 2, nil)
	}
	if err != nil {
		slog.Error("controller failure", "reason", err)
		os.Exit(1)
	}
}
