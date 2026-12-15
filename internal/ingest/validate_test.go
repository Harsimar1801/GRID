package ingest

import (
	"strings"
	"testing"
)

func TestCSVRecordBudget(t *testing.T) {
	if err := validate("csv", "large.csv", strings.NewReader(strings.Repeat("a,b\n", 400000))); err != nil {
		t.Fatal(err)
	}
	if err := validate("csv", "large.csv", strings.NewReader(strings.Repeat("x", RecordLimit+1))); err == nil {
		t.Fatal("oversized record accepted")
	}
}
