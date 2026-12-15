package partition

import (
	"bytes"
	"strings"
	"testing"
)

func TestStreamCoalescesOnlyAdjacentCSVRanges(t *testing.T) {
	src, d := fixture("csv", "name\nfirst\nsecond\n")
	m, err := (Engine{}).Plan(t.Context(), src, d, Options{TargetBytes: 1, Header: true})
	if err != nil || len(m.Parts) != 2 || len(m.Parts[0].Spans) != 2 {
		t.Fatal(m, err)
	}
	for i, want := range []string{"name\nfirst\n", "name\nsecond\n"} {
		s := &measuredSource{source: src}
		var out bytes.Buffer
		if err := m.Parts[i].Stream(t.Context(), s, d.ID, &out); err != nil ||
			out.String() != want || s.bytes != int64(len(want)) || s.opens != i+1 {
			t.Fatalf("part %d output=%q bytes=%d range requests=%d err=%v", i, &out, s.bytes, s.opens, err)
		}
	}
	s := &measuredSource{source: source{}}
	for key, value := range src {
		s.source[key] = strings.Replace(value, "first", "wrong", 1)
	}
	var out bytes.Buffer
	if err := m.Parts[0].Stream(t.Context(), s, d.ID, &out); err == nil {
		t.Fatal("a corrupt coalesced request passed the partition checksum")
	}
}
