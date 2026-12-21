package runtimeprofile

import (
	"regexp"
	"strings"
	"testing"
)

func TestPhase67DigestEquivalence(t *testing.T) {
	re := regexp.MustCompile(`^sha256:[a-f0-9]{64}$`)
	id := "sha256:" + strings.Repeat("af07", 16)
	for i := range len(id) {
		for b := range 256 {
			s := id[:i] + string([]byte{byte(b)}) + id[i+1:]
			if ValidImageID(s) != re.MatchString(s) {
				t.Fatal(i, b)
			}
		}
	}
	if ValidImageID(id+"0") || ValidImageID(id[1:]) {
		t.Fatal("invalid length")
	}
}
