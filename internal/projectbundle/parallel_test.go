package projectbundle

import (
	"archive/zip"
	"bytes"
	"testing"
)

func TestPhase66ManifestGraph(t *testing.T) {
	check := func(graph string, want bool) {
		t.Helper()
		var data bytes.Buffer
		z := zip.NewWriter(&data)
		for name, body := range map[string]string{
			"main.py":   "print(1)",
			"grid.json": `{"version":1,"runtime":"python","entry_point":"main.py","inputs":[],"dependencies":[],"parallel":` + graph + `}`,
		} {
			w, err := z.Create(name)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = w.Write([]byte(body)); err != nil {
				t.Fatal(err)
			}
		}
		if err := z.Close(); err != nil {
			t.Fatal(err)
		}
		m, err := Inspect(bytes.NewReader(data.Bytes()), int64(data.Len()))
		if want != (err == nil) {
			t.Fatal(graph, err)
		}
		if want && len(m.Parallel.Predecessors(3)) != 1 {
			t.Fatal(m.Parallel)
		}
	}
	check(`{"aggregation":"collect","tasks":[{"id":"a","max_attempts":1},{"id":"b","max_attempts":2},{"id":"c","needs":["a","b"],"max_attempts":1}]}`, true)
	for _, invalid := range []string{
		`{"aggregation":"shell","tasks":[{"id":"a","max_attempts":1},{"id":"b","max_attempts":1}]}`,
		`{"aggregation":"sum","tasks":[{"id":"a","needs":["b"],"max_attempts":1},{"id":"b","needs":["a"],"max_attempts":1}]}`,
		`{"aggregation":"sum","tasks":[{"id":"a","max_attempts":1},{"id":"b","max_attempts":1},{"id":"c","needs":["a","a"],"max_attempts":1}]}`,
		`{"aggregation":"sum","tasks":[{"id":"a","max_attempts":1},{"id":"../b","max_attempts":1}]}`,
		`{"aggregation":"sum","tasks":[{"id":"a","max_attempts":4},{"id":"b","max_attempts":1}]}`,
	} {
		check(invalid, false)
	}
}
