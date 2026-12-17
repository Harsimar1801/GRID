package postgres

import (
	"crypto/sha256"
	"fmt"
	"testing"
)

// Apply the historical scripts exactly once before running the actual upgrader.
func TestReviewSchemaUpgrade(t *testing.T) {
	db := emptySchema(t)
	ctx := t.Context()
	if _, err := db.Exec(ctx, "CREATE TABLE grid_migrations(name text PRIMARY KEY,checksum text NOT NULL,applied_at timestamptz DEFAULT now())"); err != nil {
		t.Fatal(err)
	}
	files, e := scripts.ReadDir("migrations")
	if e != nil {
		t.Fatal(e)
	}
	tx, e := db.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback(ctx)
	for _, f := range files {
		if f.Name() >= "031_" {
			break
		}
		sql, e := scripts.ReadFile("migrations/" + f.Name())
		if e != nil {
			t.Fatal(e)
		}
		if _, e = tx.Exec(ctx, string(sql)); e != nil {
			t.Fatal(f.Name(), e)
		}
		if _, e = tx.Exec(ctx, "INSERT INTO grid_migrations(name,checksum) VALUES($1,$2)", f.Name(), fmt.Sprintf("%x", sha256.Sum256(sql))); e != nil {
			t.Fatal(e)
		}
	}
	if e = tx.Commit(ctx); e != nil {
		t.Fatal(e)
	}
	store := Store{Pool: db}
	if e = store.Approve(ctx, "old-worker", make([]byte, 32)); e != nil {
		t.Fatal(e)
	}
	for range 2 {
		if e = Migrate(ctx, db); e != nil {
			t.Fatal(e)
		}
	}
	if e = store.Revoke(ctx, "old-worker"); e != nil {
		t.Fatal(e)
	}
	if rows, e := store.Reviews(ctx, true); e != nil || len(rows) != 0 {
		t.Fatal("unexpected grants after upgrade", e)
	}
}
