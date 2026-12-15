package main

import (
	"context"
	"errors"
	"io"
	"log/slog"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"grid.local/grid/internal/postgres"
	"grid.local/grid/internal/workload/predefined"
)

// verifyResults is an offline check for historical receipts. Never change
// accepted results, claim work, migrate the schema or expose raw outputs.
func verifyResults(ctx context.Context, database string) error {
	cfg, err := pgxpool.ParseConfig(database)
	if err != nil {
		return errors.New("invalid database configuration")
	}
	cfg.ConnConfig.RuntimeParams["default_transaction_read_only"] = "on"
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return errors.New("cannot open verification pool")
	}
	defer pool.Close()
	store := postgres.Store{Pool: pool}
	after := "00000000-0000-0000-0000-000000000000"
	checked, bad := 0, 0
	for {
		rows, err := pool.Query(ctx, `SELECT id::text FROM jobs WHERE id>$1 AND state='succeeded' AND operation_config IS NOT NULL ORDER BY id LIMIT 50`, after)
		if err != nil {
			return errors.New("cannot list managed successes")
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return errors.New("cannot read managed successes")
		}
		if len(ids) == 0 {
			break
		}
		for _, id := range ids {
			after = id
			c, stream, err := store.OperationResults(ctx, id)
			if err == nil {
				err = predefined.WriteArtifact(ctx, c, stream, io.Discard)
			}
			checked++
			if err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				slog.Error("artifact verification failed", "job_id", id)
				bad++
			}
		}
	}
	slog.Info("managed artifact check", "checked", checked, "failed", bad)
	if bad > 0 {
		return errors.New("artifact verification incomplete or invalid")
	}
	return nil
}
