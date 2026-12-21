package postgres

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"grid.local/grid/internal/partition"
	"grid.local/grid/internal/workload/predefined"
)

// Simulate an installation with immutable success receipts predating 009.
func TestUpgradeCompletedResults(t *testing.T) {
	db := emptySchema(t)
	ctx := t.Context()
	files, err := scripts.ReadDir("migrations")
	if err != nil {
		t.Fatal(err)
	}
	apply := func(name string) {
		t.Helper()
		sql, err := scripts.ReadFile("migrations/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, string(sql)); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range files {
		if f.Name() >= "009" {
			break
		}
		apply(f.Name())
	}
	if _, err := db.Exec(ctx, "INSERT INTO workers(id,cluster_id,unregistered_at) SELECT 'test',id,now() FROM cluster"); err != nil {
		t.Fatal(err)
	}
	var job string
	config := predefined.Config{Kind: "csv.sort", Sort: &predefined.SortOptions{Column: "n", Numeric: true}}
	raw, err := json.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `INSERT INTO jobs(adapter,state,dataset_id,operation_config)
 VALUES('dataset.predefined.v1','succeeded',gen_random_uuid(),$1) RETURNING id`, raw).Scan(&job); err != nil {
		t.Fatal(err)
	}
	// Insert in reverse completion order. Equal numeric keys retain source order.
	inputs := []string{"n,x\n2,a\n1,b\n", "n,x\n1,c\n"}
	for i := 1; i >= 0; i-- {
		result, err := predefined.Run(ctx, config, strings.NewReader(inputs[i]))
		if err != nil {
			t.Fatal(err)
		}
		part := partition.Part{ID: []string{"left", "right"}[i], First: int64(2 * i), Records: int64(2 - i), Size: int64(len(inputs[i]))}
		manifest, err := json.Marshal(part)
		if err != nil {
			t.Fatal(err)
		}
		_, err = db.Exec(ctx, `WITH t AS (
 INSERT INTO tasks(job_id,input_key,input_manifest,input_ordinal,state,attempts,result,attempt_id)
 VALUES($1,$2,$3::jsonb,$4,'completed',1,0,gen_random_uuid()) RETURNING id,attempt_id)
 INSERT INTO task_attempts(id,task_id,ordinal,worker_id,lease_id,expires_at,ended_at,outcome,result,structured_result)
 SELECT attempt_id,id,1,'test',gen_random_uuid(),now(),now(),'success',0,$5 FROM t`, job, part.ID, manifest, i, result)
		if err != nil {
			t.Fatal(err)
		}
	}
	// Exercise the original receipt backfill and carry the same completed
	// rows forward to the schema used by the current result reader.
	for _, f := range files {
		if f.Name() >= "009" {
			apply(f.Name())
		}
	}
	for range 2 {
		cfg, stream, err := (Store{db}).OperationResults(ctx, job)
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		if err := predefined.WriteArtifact(ctx, cfg, stream, &out); err != nil || out.String() != "n,x\n1,b\n1,c\n2,a\n" {
			t.Fatal(out.String(), err)
		}
	}
}
