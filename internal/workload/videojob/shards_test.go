package videojob

import (
	"bytes"
	"os"
	"testing"
)

func TestMP4PlanningMetadata(t *testing.T) {
	input, err := os.ReadFile("../../../examples/video/sample.mp4")
	if err != nil {
		t.Fatal(err)
	}
	m, err := InspectMP4(bytes.NewReader(input), int64(len(input)))
	if err != nil || m.Codec != "h264" || m.Audio != "aac" || m.Frames != 36 || m.Width != 320 || m.Height != 180 || m.Timescale/m.Interval != 12 {
		t.Fatal(m, err)
	}
	for _, bad := range [][]byte{input[:60], []byte("untrusted"), append([]byte{0xff, 0xff, 0xff, 0xff}, input[4:]...)} {
		if _, err := InspectMP4(bytes.NewReader(bad), int64(len(bad))); err == nil {
			t.Fatal("accepted malformed tables")
		}
	}
}
func TestSegmentCompleteness(t *testing.T) {
	var parts []Result
	for i := 0; i < 3; i++ {
		seg := Segment{Shard: Shard{Index: i, Count: 3}, Total: 37, RateNum: 12, RateDen: 1, Codec: "h264"}
		from, to := seg.Range(seg.Total)
		seg.First = from
		parts = append(parts, Result{Segment: &seg, Frames: to - from, Width: 320, Height: 180})
	}
	if !ValidSegments(parts, 3, nil) {
		t.Fatal("valid disjoint coverage rejected")
	}
	if ValidSegments(parts[:2], 3, nil) {
		t.Fatal("missing segment accepted")
	}
	duplicate := []Result{parts[0], parts[0], parts[2]}
	if ValidSegments(duplicate, 3, nil) {
		t.Fatal("duplicate segment accepted")
	}
	parts[1].Segment.RateNum = 25
	if ValidSegments(parts, 3, nil) {
		t.Fatal("inconsistent timeline accepted")
	}
}
func TestAdaptiveVideoSegments(t *testing.T) {
	fast := Worker{CPU: 1, Memory: 512, Network: 8 << 20, RTT: 0.01}
	slow := Worker{CPU: 0.1, Memory: 512, Network: 8 << 20, RTT: 0.01}
	remote := Worker{CPU: 1, Memory: 512, Network: 128 << 10, RTT: 0.25}
	for _, tc := range []struct {
		size    int64
		workers []Worker
		want    int
	}{
		{1 << 20, []Worker{fast, fast}, 2}, {10, []Worker{fast, fast}, 1},
		{1 << 20, []Worker{fast, slow}, 1}, {1 << 20, []Worker{fast, remote}, 1},
		{1 << 20, []Worker{fast}, 1}, {32 << 20, []Worker{fast, fast}, 1},
	} {
		if got := ChooseSegments(tc.size, tc.workers, 100, 512); got != tc.want {
			t.Fatal(tc, got)
		}
	}
}
