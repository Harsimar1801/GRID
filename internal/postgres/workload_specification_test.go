package postgres

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5"
	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/workload"
	"grid.local/grid/internal/workload/dataset"
)

func TestWorkloadSpecificationUpgrade(t *testing.T) {
	db := emptySchema(t)
	ctx := t.Context()
	files, err := scripts.ReadDir("migrations")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, "CREATE TABLE grid_migrations(name text PRIMARY KEY,checksum text NOT NULL)"); err != nil {
		t.Fatal(err)
	}
	for _, entry := range files {
		name := entry.Name()
		if name >= "020" {
			break
		}
		body, err := scripts.ReadFile("migrations/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = db.Exec(ctx, string(body)); err != nil {
			t.Fatal(name, err)
		}
		if _, err = db.Exec(ctx, "INSERT INTO grid_migrations VALUES($1,$2)", name, fmt.Sprintf("%x", sha256.Sum256(body))); err != nil {
			t.Fatal(err)
		}
	}
	keys := []string{"datasets/old"}
	policy := execution.Policy{IdempotencyKey: "pre-020", MaxAttempts: 5}
	var old string
	err = pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		var err error
		old, _, err = reserveSubmission(ctx, tx, policy, struct {
			Adapter string
			Keys    []string
		}{dataset.Name, keys})
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, "INSERT INTO jobs(id,adapter,max_attempts) VALUES($1,$2,$3)", old, dataset.Name, policy.MaxAttempts); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, "INSERT INTO tasks(job_id,input_key) VALUES($1,$2)", old, keys[0])
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err = Migrate(ctx, db); err != nil {
			t.Fatal(err)
		}
	}
	s := Store{db}
	parts, err := (dataset.Lines{}).Plan(keys)
	if err != nil {
		t.Fatal(err)
	}
	if replay, err := s.SubmitWithPolicy(ctx, parts, policy); err != nil || replay != old {
		t.Fatal(replay, err)
	}
	fresh, err := s.SubmitWithPolicy(ctx, parts, execution.Policy{MaxAttempts: 5})
	if err != nil {
		t.Fatal(err)
	}
	before, err := s.WorkloadSpecification(ctx, old)
	if err != nil {
		t.Fatal(err)
	}
	after, err := s.WorkloadSpecification(ctx, fresh)
	if err != nil {
		t.Fatal(err)
	}
	a, _ := json.Marshal(before)
	b, _ := json.Marshal(after)
	if string(a) != string(b) || before.Version != 1 || before.Inputs[0].Ref != keys[0] || before.Outputs[0].Kind != workload.LineCount || before.Retry.MaxAttempts != 5 {
		t.Fatal(string(a), string(b))
	}
	for _, id := range []string{old, fresh} {
		var stored bool
		if err = db.QueryRow(ctx, "SELECT workload_spec IS NOT NULL FROM jobs WHERE id=$1", id).Scan(&stored); err != nil || stored != (id == fresh) {
			t.Fatal(id, stored, err)
		}
	}
	if _, err = db.Exec(ctx, "UPDATE jobs SET workload_spec=NULL WHERE id=$1", fresh); err == nil {
		t.Fatal("changed specification")
	}
	if _, err = db.Exec(ctx, "UPDATE jobs SET priority=50 WHERE id=$1", fresh); err == nil {
		t.Fatal("mutable admitted policy")
	}
	if l, err := s.Acquire(ctx, registered(t, s, "worker"), 60); err != nil || l == nil || l.Partition.Adapter != dataset.Name {
		t.Fatal("legacy claim", err)
	}
}
