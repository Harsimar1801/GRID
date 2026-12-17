package videojob

import (
	"crypto/sha256"
	"fmt"
	"os"
	"strings"
	"testing"
)

func TestVideoConfigAndArtifactIntegrity(t *testing.T) {
	a := Approval{Worker: "owner", Input: strings.Repeat("a", 64), Image: "sha256:" + strings.Repeat("b", 64), Version: "5.1", CPU: 100, RAM: 512, Seconds: 30, Operation: Operation{Kind: Resize, Width: 160, Height: 90}}
	if round, err := Parse(a.Bytes()); err != nil || round.ID() != a.ID() {
		t.Fatal(err)
	}
	for _, o := range []Operation{
		{Kind: Convert, Format: "https://example.invalid"}, {Kind: Resize, Width: 161, Height: 90}, {Kind: Resize, Width: 1920, Height: 1920}, {Kind: Compress, CRF: 17},
		{Kind: Audio, Width: 10}, {Kind: Thumbnail, AtMS: -1}, {Kind: Frames, Every: 0, Count: 2}, {Kind: Frames, Every: 1, Count: 61},
	} {
		a.Operation = o
		if _, err := Parse(a.Bytes()); err == nil {
			t.Fatal("accepted invalid operation", o)
		}
	}
	for _, raw := range []string{`{"operation":{"command":"ffmpeg"}}`, `{"operation":{"kind":"convert","Kind":"audio"}}`} {
		var a Approval
		if decode([]byte(raw), &a) {
			t.Fatal("accepted unsupported or ambiguous field")
		}
	}
	f, err := os.CreateTemp(t.TempDir(), "artifact")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	data := []byte("\x00\x00\x00\x18ftypisom\x00\x00\x00\x00")
	if _, err = f.Write(data); err != nil {
		t.Fatal(err)
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(data))
	if err = VerifyFile(f, int64(len(data)), digest, "video.mp4"); err != nil {
		t.Fatal(err)
	}
	if _, err = f.WriteAt([]byte("a"), 15); err != nil {
		t.Fatal(err)
	}
	if err = VerifyFile(f, int64(len(data)), digest, "video.mp4"); err == nil {
		t.Fatal("accepted tampering")
	}
}
