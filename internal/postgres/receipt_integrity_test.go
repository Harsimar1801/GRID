package postgres

import (
	"strings"
	"testing"

	"grid.local/grid/internal/checkpoint"
	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/partition"
	"grid.local/grid/internal/workload/predefined"
)

func TestReceiptManifestAndSiblingIntegrity(t *testing.T) {
	ctx := t.Context()
	for _, damage := range []string{"order", "digest", "header", "required-column", "filter-column"} {
		t.Run(damage, func(t *testing.T) {
			s := database(t)
			var id string
			if err := s.Pool.QueryRow(ctx, "INSERT INTO datasets VALUES(gen_random_uuid(),'input','csv','ready',now()) RETURNING id").Scan(&id); err != nil {
				t.Fatal(err)
			}
			cfg := []byte(`{"kind":"csv.transform","csv_edits":[{"column":"a","action":"trim"}]}`)
			if damage == "filter-column" {
				cfg = []byte(`{"kind":"csv.filter","filter":{"field":"a","compare":"eq","value":"1"}}`)
			}
			config, err := predefined.Decode(cfg)
			if err != nil {
				t.Fatal(err)
			}
			body := func(header string) []byte {
				raw, err := predefined.Run(ctx, config, strings.NewReader(header+"\n1,2\n"))
				if err != nil {
					t.Fatal(err)
				}
				return raw
			}
			job, err := s.SubmitOperation(ctx, partition.Manifest{DatasetID: id, Parts: []partition.Part{{ID: "left", Records: 1, Size: 8}, {ID: "right", Records: 1, Size: 8, First: 1}}}, cfg, execution.Policy{})
			if err != nil {
				t.Fatal(err)
			}
			next := func(worker string) checkpoint.Report {
				o := registered(t, s, worker)
				o.PredefinedOperations = true
				l, err := s.Acquire(ctx, o, 60)
				if err != nil || l == nil {
					t.Fatal(err)
				}
				return checkpoint.Report{TaskID: l.TaskID, AttemptID: l.AttemptID, LeaseID: l.ID, FencingToken: l.FencingToken, Value: new(int64), Structured: body("a,b")}
			}
			first := next("first")
			if damage == "required-column" || damage == "filter-column" {
				first.Structured = []byte(strings.Replace(string(first.Structured), `["a","b"]`, `["c","b"]`, 1))
				if s.Record(ctx, first) == nil {
					t.Fatal("accepted a table without the configured operation column")
				}
				first.Structured = body("a,b")
			}
			if err := s.Record(ctx, first); err != nil {
				t.Fatal(err)
			}
			second := next("second")
			switch damage {
			case "order":
				execFixture(t, s, "UPDATE result_manifests SET partitions=ARRAY['right','left']")
			case "digest":
				execFixture(t, s, "UPDATE result_receipts SET digest=sha256('broken'::bytea)")
			case "header":
				second.Structured = body("a,c")
			case "required-column", "filter-column":
				if err := s.Record(ctx, second); err != nil {
					t.Fatal(err)
				}
				return
			}
			if s.Record(ctx, second) == nil {
				t.Fatal("accepted inconsistent receipt")
			}
			if j, err := s.Inspect(ctx, job); err != nil || j.State != execution.Running || j.Completed != 1 {
				t.Fatal(j, err)
			}
			if damage == "header" {
				second.Structured = body("a,b")
				if err := s.Record(ctx, second); err != nil {
					t.Fatal(err)
				}
				if j, err := s.Inspect(ctx, job); err != nil || j.State != execution.Succeeded || j.Completed != 2 {
					t.Fatal(j, err)
				}
			}
		})
	}
}
