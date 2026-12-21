package paralleljob

import (
	"bytes"
	"encoding/json"
	"testing"

	"grid.local/grid/internal/projectbundle"
	"grid.local/grid/internal/workload/pythonjob"
)

func phase67Receipt() []byte {
	raw, _ := json.Marshal(pythonjob.Result{Adapter: pythonjob.Name, Stdout: []byte("12\n"), Stderr: []byte("internal log"), Artifacts: []pythonjob.Artifact{{Name: "report.txt", Data: bytes.Repeat([]byte("x"), 65536)}}})
	return raw
}

func BenchmarkPhase67EdgeLegacy(b *testing.B) {
	raw := phase67Receipt()
	for b.Loop() {
		if v, e := Value(pythonjob.Name, raw, "stdout"); e != nil || v != 12 {
			b.Fatal(v, e)
		}
	}
	b.ReportMetric(float64(len(raw)), "B/edge")
}

func projectionPlan() *projectbundle.Parallel {
	return &projectbundle.Parallel{Aggregation: "sum", Tasks: []projectbundle.Task{{ID: "one", Attempts: 1}, {ID: "two", Attempts: 1}}}
}
func BenchmarkPhase67EdgeProjected(b *testing.B) {
	raw := phase67Receipt()
	p := projectionPlan()
	var wire []byte
	for b.Loop() {
		var err error
		wire, err = Project(p, 0, pythonjob.Name, raw)
		if err != nil {
			b.Fatal(err)
		}
		if v, e := scalar(wire); e != nil || v != 12 {
			b.Fatal(v, e)
		}
	}
	b.ReportMetric(float64(len(wire)), "B/edge")
}
func TestPhase67ScalarEdge(t *testing.T) {
	p := projectionPlan()
	raw := phase67Receipt()
	wire, e := Project(p, 0, pythonjob.Name, raw)
	if e != nil || string(wire) != "12" {
		t.Fatal("unexpected projection", e)
	}
	for _, v := range []string{"-0", "1.2", "12\n", "+12", "1000000000001", "", string(raw)} {
		if _, e := scalar([]byte(v)); e == nil {
			t.Fatal("accepted noncanonical edge")
		}
	}
	if _, e := Project(p, 2, pythonjob.Name, raw); e == nil {
		t.Fatal("sink exposed")
	}
	if _, e := Project(p, 0, pythonjob.Name, []byte("12")); e == nil {
		t.Fatal("unverified input accepted")
	}
	values, e := GatherScalars(p, 2, func(i int) ([]byte, error) { return wire, nil })
	if e != nil {
		t.Fatal(e)
	}
	reduced, e := Reduce(p, values)
	if e != nil || string(reduced) != "{\"aggregation\":\"sum\",\"sum\":24}" {
		t.Fatal(string(reduced), e)
	}
	if _, e := Reduce(p, values[:1]); e == nil {
		t.Fatal("missing input")
	}
}
