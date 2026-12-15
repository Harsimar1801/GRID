package checkpoint

import (
	"fmt"
	"strings"
	"testing"

	"grid.local/grid/internal/partition"
	"grid.local/grid/internal/workload/predefined"
)

func TestCheckpointBinding(t *testing.T) {
	cfg := []byte(`{"kind":"text.lines"}`)
	p := partition.Part{ID: "abc", SHA256: strings.Repeat("1", 64), Records: 2, Size: 4, BatchRecords: 1, BatchEnds: []int64{2, 4}}
	c, err := predefined.Decode(cfg)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := predefined.Run(t.Context(), c, strings.NewReader("x\n"))
	if err != nil {
		t.Fatal(err)
	}
	b := Batch{Version: Version, Ordinal: 1, Output: raw}
	snap, err := NewSnapshot("task", "attempt", p, cfg, b, raw)
	if err != nil {
		t.Fatal(err)
	}
	manifest, digest := snap.Encode()
	s, ok := Decode(manifest, digest, raw)
	if !ok || !s.Valid("task", "attempt", p, cfg) {
		t.Fatal("valid checkpoint rejected")
	}
	if s.Valid("other", "attempt", p, cfg) || s.Valid("task", "other", p, cfg) || s.Valid("task", "attempt", p, []byte(`{"kind":"text.stats"}`)) {
		t.Fatal("identity mismatch accepted")
	}
	p.SHA256 = strings.Repeat("2", 64)
	if s.Valid("task", "attempt", p, cfg) {
		t.Fatal("input mismatch accepted")
	}
	digest[0] ^= 1
	if _, ok := Decode(manifest, digest, raw); ok {
		t.Fatal("bad checksum")
	}
}

// Compare one 1,000-record partition to cumulative checkpoint publication.
// Excludes Docker, networking, SQL and actual input execution.
func BenchmarkCheckpoint(b *testing.B) {
	cfg := []byte(`{"kind":"jsonl.extract","fields":["value"]}`)
	c, err := predefined.Decode(cfg)
	if err != nil {
		b.Fatal(err)
	}
	for _, interval := range []int{500, 100, 50} {
		b.Run(fmt.Sprintf("records_%d", interval), func(b *testing.B) {
			input := strings.Repeat("{\"value\":\"example\"}\n", interval)
			raw, err := predefined.Run(b.Context(), c, strings.NewReader(input))
			if err != nil {
				b.Fatal(err)
			}
			p := partition.Part{ID: strings.Repeat("a", 64), SHA256: strings.Repeat("b", 64), Records: 1000, BatchRecords: int64(interval)}
			for i := 1; i <= 1000/interval; i++ {
				p.BatchEnds = append(p.BatchEnds, int64(i*len(input)))
			}
			p.Size = p.BatchEnds[len(p.BatchEnds)-1]
			b.ReportAllocs()
			var written int
			for b.Loop() {
				written = 0
				var prefix []byte
				for i := 1; i <= len(p.BatchEnds); i++ {
					output, err := predefined.MergeBatch(b.Context(), c, prefix, raw, 0)
					if err != nil {
						b.Fatal(err)
					}
					if i == len(p.BatchEnds) {
						break
					}
					snap, err := NewSnapshot("task", "attempt", p, cfg, Batch{Version: Version, Ordinal: i, Output: raw}, output)
					if err != nil {
						b.Fatal(err)
					}
					m, d := snap.Encode()
					written += len(m) + len(d) + len(output)
					restored, ok := Decode(m, d, output)
					if !ok || !restored.Valid("task", "attempt", p, cfg) {
						b.Fatal("invalid generation")
					}
					prefix = restored.Output
				}
			}
			b.ReportMetric(float64(written), "checkpoint-B/op")
		})
	}
}
