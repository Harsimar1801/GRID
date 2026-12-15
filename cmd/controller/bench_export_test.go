package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// The same files and request bodies are usable for a manual deployment.
func exportBenchFixtures(t *testing.T, dir string, cases []benchCase) {
	t.Helper()
	for _, c := range cases {
		root := filepath.Join(dir, "fixtures", c.Kind)
		if err := os.MkdirAll(filepath.Join(root, "inputs"), 0700); err != nil {
			t.Fatal(err)
		}
		write := func(name string, b []byte) {
			if err := os.WriteFile(filepath.Join(root, name), b, 0600); err != nil {
				t.Fatal(err)
			}
		}
		for _, f := range c.Files {
			write(filepath.Join("inputs", f.Name), f.Data)
		}
		write("reference.bin", c.Reference)
		write("reference.sha256", []byte(digest(c.Reference)+"  reference.bin\n"))
		write("job.json", []byte(c.body(0)+"\n"))
		if c.Kind == "text.words" {
			write("checkpoint.json", []byte(c.body(benchRows/2)+"\n"))
		}
	}
}
func (c benchCase) body(interval int) string {
	return fmt.Sprintf(`{"operation":%s,"max_records":%d,"checkpoint_records":%d,"policy":{"max_attempts":4,"retry_seconds":1}}`, c.Operation, benchRows, interval)
}
func TestBenchmarkExport(t *testing.T) {
	dir := t.TempDir()
	cases := benchFixtures(t, 4)
	exportBenchFixtures(t, dir, cases)
	for _, c := range cases {
		root := filepath.Join(dir, "fixtures", c.Kind)
		data, err := os.ReadFile(filepath.Join(root, "reference.bin"))
		if err != nil || c.verify(data, digest(c.Reference)) != nil {
			t.Fatal("invalid exported reference", c.Kind)
		}
		job, err := os.ReadFile(filepath.Join(root, "job.json"))
		if err != nil || !json.Valid(job) || string(job) != c.body(0)+"\n" {
			t.Fatal("invalid request")
		}
	}
}
