package monitor

import (
	"strings"
	"testing"
)

func TestMonitorValidation(t *testing.T) {
	zero := int32(0)
	bad := int32(-1)
	for _, s := range []Sample{
		{Kind: "state", Stage: "run", Text: "completed"},
		{Kind: "dependency", Stage: "prepare", Text: "arbitrary"},
		{Kind: "status", Stage: "run", Text: "success"},
		{Kind: "stdout", Stage: "compile", Text: "x\nevent: end"},
		{Kind: "stderr", Stage: "build", Text: strings.Repeat("x", MaxText+1)},
		{Kind: "exit", Stage: "run", Exit: &bad},
		{Kind: "usage", Stage: "run", Elapsed: 1, Memory: 65 << 30},
		{Kind: "usage", Stage: "run", Elapsed: 1, Exit: &zero},
	} {
		if (Update{Sequence: 1, Samples: []Sample{s}}).Valid() {
			t.Fatalf("accepted invalid %s", s.Kind)
		}
	}
	s := Sample{Kind: "exit", Stage: "run", Exit: &zero}
	if !(Update{Sequence: 1, Samples: []Sample{s}}).Valid() {
		t.Fatal("exit zero is a real observation")
	}
	for _, n := range []uint32{0, MaxBatches + 1} {
		if (Update{Sequence: n, Samples: []Sample{s}}).Valid() {
			t.Fatal("bad sequence", n)
		}
	}
}
