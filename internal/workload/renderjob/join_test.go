package renderjob

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"
)

func TestFrameJoinCoverage(t *testing.T) {
	a := &Approval{Worker: "renderer", Image: "sha256:" + strings.Repeat("a", 64), Version: "3.4.1", Scene: Scene,
		Frames: 5, Batch: 2, Width: 16, Height: 16, Samples: 1, CPU: 100, RAM: 512, Seconds: 30}
	var parts [][]byte
	for i := range a.Ranges() {
		first, end, _ := a.Range(i, a.Ranges())
		archive, err := Pack(first, end, a.Width, a.Height, func(n int) ([]byte, error) {
			img := image.NewRGBA(image.Rect(0, 0, 16, 16))
			img.Set(0, 0, color.RGBA{R: uint8(n), A: 255})
			var buf bytes.Buffer
			e := png.Encode(&buf, img)
			return buf.Bytes(), e
		})
		if err != nil {
			t.Fatal(err)
		}
		part, err := a.Result(i, a.Ranges(), archive)
		if err != nil {
			t.Fatal(err)
		}
		parts = append(parts, part)
	}
	r, err := a.Join(3, func(i int) ([]byte, error) { return parts[i], nil })
	if err != nil || r.First != 1 || r.End != 6 {
		t.Fatal(r.First, r.End, err)
	}
	if _, err = a.Join(3, func(i int) ([]byte, error) {
		if i == 2 {
			return nil, ErrInvalid
		}
		return parts[i], nil
	}); err == nil {
		t.Fatal("missing range accepted")
	}
	if _, err = a.Join(3, func(i int) ([]byte, error) { return parts[0], nil }); err == nil {
		t.Fatal("duplicate range accepted")
	}
	if _, err = a.Join(3, func(i int) ([]byte, error) { return parts[2-i], nil }); err == nil {
		t.Fatal("swapped ranges accepted")
	}
	if GPUDevice("all") || GPUDevice("0,1") || !GPUDevice("GPU-01234567-0123-4567-89ab-0123456789ab") {
		t.Fatal("GPU allowlist")
	}
}
