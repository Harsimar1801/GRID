package main

import (
	"context"
	"testing"
	"time"

	"grid.local/grid/internal/artifact"
	"grid.local/grid/internal/postgres"
)

func registerArtifactCleanup(t *testing.T, db postgres.Store, objects artifact.Objects) {
	t.Helper()
	t.Cleanup(func() {
		ctx, stop := context.WithTimeout(context.Background(), 30*time.Second)
		defer stop()
		_, err := db.Pool.Exec(ctx, "UPDATE artifact_publications SET staging_until=now(),expires_at=CASE WHEN expires_at IS NOT NULL THEN now() END")
		if err != nil {
			t.Error(err)
			return
		}
		for {
			removed, err := db.PurgeArtifacts(ctx, objects)
			if err != nil {
				t.Error(err)
				return
			}
			if !removed {
				return
			}
		}
	})
}
