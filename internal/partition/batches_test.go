package partition

import (
	"strings"
	"testing"
)

func TestCheckpointRecordOffsets(t *testing.T) {
	for _, tc := range []struct{ format, header, first, last string }{
		{"csv", "id,name\r\n", "1,\"a\r\nb\"\r\n", "2,é\n\n"},
		{"jsonl", "", "{\"x\":1}\r\n", "{\"x\":2}"},
		{"text", "", strings.Repeat("字", 25000) + "\n", "tail"},
	} {
		s, d := fixture(tc.format, tc.header+tc.first+tc.last)
		m, err := (Engine{}).Plan(t.Context(), s, d, Options{TargetBytes: 128 << 10, Header: tc.header != "", CheckpointRecords: 1})
		if err != nil || len(m.Parts) != 1 {
			t.Fatal(err)
		}
		p := m.Parts[0]
		if len(p.BatchEnds) != 2 || p.HeaderBytes != int64(len(tc.header)) || p.BatchEnds[0] != int64(len(tc.header+tc.first)) || p.BatchEnds[1] != p.Size {
			t.Fatal(p)
		}
	}
	src, images := fixture("images", "one", "two")
	m, err := (Engine{}).Plan(t.Context(), src, images, Options{TargetBytes: 100, CheckpointRecords: 1})
	if err != nil || len(m.Parts) != 1 || len(m.Parts[0].BatchEnds) != 0 {
		t.Fatal("images should restart per partition", err)
	}
}
