package sandbox

import (
	"encoding/base64"
	"grid.local/grid/internal/monitor"
	"strings"
	"testing"
)

func TestMonitorRunnerFraming(t *testing.T) {
	var got []monitor.Sample
	ctx := monitor.Observe(t.Context(), func(s monitor.Sample) { got = append(got, s) })
	w := follow(ctx, "compile")
	frame := func(k, v string) string {
		return "GRID " + k + " " + base64.StdEncoding.EncodeToString([]byte(v)) + "\n"
	}
	// Split an argument across records and split UTF-8 inside an encoded frame.
	raw := "ignored host diagnostics\n" + strings.Repeat("x", 3000) + "\n" + frame("stdout", "pass") + frame("stderr", "error: bad type\n") + frame("stdout", "word=private\nπ\n") + frame("stderr", "tail") + "GRID usage 0 1024 500\n"
	for _, b := range []byte(raw) {
		_, _ = w.Write([]byte{b})
	}
	w.finish()
	if len(got) != 6 || got[1].Text != "error: bad type" || got[1].Kind != "stderr" || got[2].Text != "[redacted]" || got[3].Text != "π" || got[4].Memory != 1024 || got[5].Text != "tail" || got[5].Stage != "compile" {
		t.Fatal(got)
	}
	for _, line := range []string{"Authorization: Bearer private", "a user: postgres://host", "--value=private", "GRID_INPUT", "private", "x\x1b[31m", "a\u202eb"} {
		if strings.Contains(string(safeLog([]byte(line), "private")), line) {
			t.Fatal("unredacted log")
		}
	}
}

func TestMonitorRunnerBound(t *testing.T) {
	var entries []monitor.Sample
	ctx := monitor.Observe(t.Context(), func(s monitor.Sample) { entries = append(entries, s) })
	w := follow(ctx, "run")
	for range 24 {
		w.parse("GRID stdout " + base64.StdEncoding.EncodeToString([]byte(strings.Repeat("a", 1024))))
	}
	w.finish()
	if len(entries) != 2 || entries[1].Text != "output_truncated" {
		t.Fatal("partial record escaped")
	}
}
