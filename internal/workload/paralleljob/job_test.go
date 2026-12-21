package paralleljob

import (
	"encoding/json"
	"reflect"
	"testing"

	"grid.local/grid/internal/projectbundle"
	"grid.local/grid/internal/workload/pythonjob"
)

func TestPhase66ArtifactOutputs(t *testing.T) {
	graph := &projectbundle.Parallel{Aggregation: "collect", Tasks: []projectbundle.Task{
		{ID: "left", Attempts: 1, Output: "value.txt"},
		{ID: "right", Attempts: 1, Output: "stdout"},
	}}
	results := []pythonjob.Result{
		{Adapter: pythonjob.Name, Stdout: []byte("diagnostic"), Stderr: []byte{}, Artifacts: []pythonjob.Artifact{{Name: "value.txt", Data: []byte("42\n")}}},
		{Adapter: pythonjob.Name, Stdout: []byte("-4\n"), Stderr: []byte{}, Artifacts: []pythonjob.Artifact{}},
	}
	read := func(i int) ([]byte, error) { return json.Marshal(results[i]) }
	raw, err := Aggregate(graph, pythonjob.Name, read)
	result, ok := ParseResult(raw)
	if err != nil || !ok || !reflect.DeepEqual(result.Values, []int64{42, -4}) {
		t.Fatal(string(raw), err)
	}
	results[0].Artifacts[0].Data = []byte("1 2")
	if _, err := Aggregate(graph, pythonjob.Name, read); err == nil {
		t.Fatal("accepted invalid artifact data")
	}
	results[0].Artifacts[0].Name = "other.txt"
	if _, err := Aggregate(graph, pythonjob.Name, read); err == nil {
		t.Fatal("accepted missing declared artifact")
	}
	graph.Tasks[0].Output = "../value.txt"
	if graph.Valid() {
		t.Fatal("accepted external path")
	}
}
