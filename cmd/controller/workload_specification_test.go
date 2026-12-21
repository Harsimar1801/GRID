package main

import (
	"encoding/json"
	"strings"
	"testing"

	"grid.local/grid/internal/workload"
	"grid.local/grid/internal/workload/predefined"
)

func TestWorkloadSpecificationAPI(t *testing.T) {
	cfg := storageConfig(t)
	c := benchCluster{live: start(t, cfg), db: credentialStore(t, cfg)}
	defer c.clean(t)
	path := c.upload(t, benchCase{Format: "csv", Files: []benchFile{{"values.csv", []byte("amount\n2\n4\n")}}})
	spec := workload.Specification{
		Version: 1, Category: workload.DatasetProcessing, Runtime: workload.RuntimeRequirements{Adapter: workload.AdapterVersion{Name: "dataset.predefined", Version: 1}},
		Resources: workload.Resources{MinCPUPercent: 50, MinRAMMiB: 128},
		Inputs:    []workload.InputArtifact{{Kind: workload.ManagedDataset, Ref: strings.TrimPrefix(path, "/v1/datasets/")}},
		Execution: workload.ExecutionConfig{Operation: json.RawMessage(`{"kind":"csv.aggregate","column":"amount"}`)},
		Retry:     workload.RetryPolicy{MaxAttempts: 4, BaseDelaySeconds: 3}, Priority: 15,
	}
	encode := func(v workload.Specification) string {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	const endpoint = "/v1/workloads/specifications"
	anon := c.live
	anon.cfg.Token = "wrong"
	if err := anon.request("POST", endpoint, encode(spec), 401, nil); err != nil {
		t.Fatal(err)
	}
	var listing struct {
		Categories []workload.Category
		Adapters   []struct {
			Adapter workload.AdapterVersion
			Enabled bool
		}
	}
	if err := c.request("GET", "/v1/workload-adapters", "", 200, &listing); err != nil || len(listing.Categories) != 8 || len(listing.Adapters) != 11 {
		t.Fatal(listing, err)
	}
	seen := make(map[string]bool)
	for _, d := range listing.Adapters {
		name := d.Adapter.Name
		if seen[name] || d.Enabled != (name == "dataset.lines" || name == "dataset.predefined") {
			t.Fatal("unexpected adapter availability", d)
		}
		seen[name] = true
	}
	if !seen["grid.render"] || !seen["dataset.lines"] || !seen["dataset.predefined"] {
		t.Fatal("missing adapter", listing)
	}
	for _, category := range workload.Categories()[1:] {
		invalid := spec
		invalid.Category = category
		if err := c.request("POST", endpoint, encode(invalid), 422, nil); err != nil {
			t.Fatal(err)
		}
	}
	invalid := spec
	invalid.Runtime.Adapter.Version = 2
	if err := c.request("POST", endpoint, encode(invalid), 422, nil); err != nil {
		t.Fatal(err)
	}
	invalid = spec
	invalid.Runtime.Adapter.Name = "grid.cpu"
	invalid.Runtime.ProjectSHA256 = strings.Repeat("0", 64)
	if err := c.request("POST", endpoint, encode(invalid), 403, nil); err != nil {
		t.Fatal(err)
	}
	invalid = spec
	invalid.Resources.MinCPUPercent = 1
	if err := c.request("POST", endpoint, encode(invalid), 400, nil); err != nil {
		t.Fatal(err)
	}
	invalid = spec
	invalid.Execution.Operation = json.RawMessage(`{"kind":"shell","command":"example"}`)
	if err := c.request("POST", endpoint, encode(invalid), 400, nil); err != nil {
		t.Fatal(err)
	}
	invalid = spec
	invalid.Retry.MaxAttempts = 11
	if err := c.request("POST", endpoint, encode(invalid), 400, nil); err != nil {
		t.Fatal(err)
	}
	if err := c.request("POST", endpoint, strings.Replace(encode(spec), `"timeout":{}`, `"timeout":{"seconds":15}`, 1), 400, nil); err != nil {
		t.Fatal(err)
	}
	var job struct {
		ID string `json:"job_id"`
	}
	if err := c.request("POST", endpoint, encode(spec), 201, &job); err != nil {
		t.Fatal(err)
	}
	var got workload.Specification
	if err := c.request("GET", "/v1/jobs/"+job.ID+"/workload", "", 200, &got); err != nil {
		t.Fatal(err)
	}
	op, err := predefined.Decode(got.Execution.Operation)
	if err != nil || op.Kind != "csv.aggregate" || got.Version != 1 || got.Resources != spec.Resources || got.Priority != 15 ||
		got.Retry != spec.Retry || got.Runtime.Compatibility.Environment != workload.LinuxContainer ||
		got.Timeout.Mode != workload.WorkerLeaseTimeout || got.Recovery == nil || got.Recovery.Mode != workload.PartitionRetry {
		t.Fatal(got, err)
	}
	if err := c.request("GET", "/v1/jobs/"+job.ID, "", 200, nil); err != nil {
		t.Fatal(err)
	}
	if err := c.request("POST", path+"/jobs", `{"operation":{"kind":"csv.aggregate","column":"amount"}}`, 201, &job); err != nil {
		t.Fatal(err)
	}
	if err := c.request("GET", "/v1/jobs/"+job.ID+"/workload", "", 200, &got); err != nil || got.Retry.MaxAttempts != 3 {
		t.Fatal(got, err)
	}
	// The pre-existing CSV filter accepts any bounded string, including NUL.
	if err := c.request("POST", path+"/jobs", `{"operation":{"kind":"csv.filter","filter":{"field":"amount","compare":"eq","value":"\u0000"}}}`, 201, &job); err != nil {
		t.Fatal(err)
	}
	if err := c.request("GET", "/v1/jobs/"+job.ID+"/workload", "", 200, &got); err != nil {
		t.Fatal(err)
	}
	filter, err := predefined.Decode(got.Execution.Operation)
	if err != nil || filter.Filter == nil || filter.Filter.Value != "\x00" {
		t.Fatal(filter, err)
	}
	invalid = spec
	invalid.Inputs = []workload.InputArtifact{{Kind: workload.DatasetObject, Ref: "../../file"}}
	invalid.Runtime.Adapter.Name = "dataset.lines"
	invalid.Execution = workload.ExecutionConfig{}
	if err := c.request("POST", endpoint, encode(invalid), 400, nil); err != nil {
		t.Fatal(err)
	}
	invalid.Inputs[0].Ref = "datasets/old.txt"
	if err := c.request("POST", endpoint, encode(invalid), 201, &job); err != nil {
		t.Fatal(err)
	}
	if err := c.request("GET", "/v1/jobs/"+job.ID+"/workload", "", 200, &got); err != nil || got.Outputs[0].Kind != workload.LineCount {
		t.Fatal(got, err)
	}
}
