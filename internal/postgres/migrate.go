package postgres

import (
	"context"
	"crypto/sha256"
	"embed"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed migrations/*.sql
var scripts embed.FS

// Migrate serializes concurrent starts and refuses edits to applied migrations.
func Migrate(ctx context.Context, pool *pgxpool.Pool) error {
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(40721321);
   CREATE TABLE IF NOT EXISTS grid_migrations(name text PRIMARY KEY, checksum text NOT NULL, applied_at timestamptz DEFAULT now())`); err != nil {
			return err
		}
		entries, err := scripts.ReadDir("migrations")
		if err != nil {
			return err
		}
		for _, entry := range entries {
			name := entry.Name()
			body, err := scripts.ReadFile("migrations/" + name)
			if err != nil {
				return err
			}
			sum := fmt.Sprintf("%x", sha256.Sum256(body))
			tag, err := tx.Exec(ctx, "INSERT INTO grid_migrations(name,checksum) VALUES($1,$2) ON CONFLICT DO NOTHING", name, sum)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				var old string
				if err := tx.QueryRow(ctx, "SELECT checksum FROM grid_migrations WHERE name=$1", name).Scan(&old); err != nil {
					return err
				}
				if old != sum {
					return fmt.Errorf("migration modified: %s", name)
				}
				continue
			}
			if _, err := tx.Exec(ctx, string(body)); err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
		}
		return nil
	})
}
