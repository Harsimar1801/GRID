package ingest

import (
	"errors"
	"io"
	"strings"
	"testing"
)

type failingValidationReader struct{}

func (failingValidationReader) Read(p []byte) (int, error) {
	return copy(p, "valid input"), io.ErrUnexpectedEOF
}

func TestBufferedUTF8Validation(t *testing.T) {
	for _, tc := range []struct {
		name, input string
		invalid     bool
	}{
		{"ascii-controls-allowed", "a\r\nb\tc", false},
		{"literal-replacement-rune", "a\uFFFD", false},
		{"split-rune", strings.Repeat("a", 4095) + "😀", false},
		{"split-control", strings.Repeat("a", 4095) + "\u0085", true},
		{"split-truncated-rune", strings.Repeat("a", 4095) + "\xf0\x9f", true},
		{"invalid-third-byte", strings.Repeat("a", 4094) + "\xf0\x9f\x20\x80", true},
		{"ascii-del", "x\x7f", true},
		{"ascii-nul", "x\x00", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := validateUTF8(strings.NewReader(tc.input))
			if tc.invalid && !errors.Is(err, ErrInvalid) || !tc.invalid && err != nil {
				t.Fatalf("unexpected validation result: %v", err)
			}
		})
	}
	if err := validateUTF8(failingValidationReader{}); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatal(err)
	}
}
