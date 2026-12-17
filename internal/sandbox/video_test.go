package sandbox

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"image/png"
	"io"
	"os"
	"testing"

	"grid.local/grid/internal/runtimeprofile"
	"grid.local/grid/internal/workload/videojob"
)

func TestVideoDocker(t *testing.T) {
	image := os.Getenv("GRID_TEST_VIDEO_IMAGE")
	if image == "" {
		t.Skip("requires approved FFmpeg image")
	}
	reg, err := runtimeprofile.NewRegistry([]runtimeprofile.Profile{{Kind: runtimeprofile.FFmpeg, ImageID: image}})
	if err != nil {
		t.Fatal(err)
	}
	cache, err := NewRuntimeCache(t.TempDir(), reg, 2<<30)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := cache.Clean(t.Context(), runtimeprofile.FFmpeg); err != nil {
			t.Error(err)
		}
	}()
	cap, err := cache.Prepare(t.Context(), runtimeprofile.FFmpeg, image)
	if err != nil {
		t.Fatal(err)
	}
	input, err := os.ReadFile("../../examples/video/sample.mp4")
	if err != nil {
		t.Fatal(err)
	}
	a := &videojob.Approval{Worker: "video-owner", Image: image, Version: cap.Version, CPU: 100, RAM: 512, Seconds: 35, Input: fmt.Sprintf("%x", sha256.Sum256(input))}
	if a.Input != "e17a19e5f0880191ee7e939fbf7a587a4ad0897edf77adb06ae8b193a11e42ee" {
		t.Fatal("fixture changed")
	}
	v := Video{Cache: cache, Approval: a}
	fetch := func(ctx context.Context, w io.Writer) error { _, err := w.Write(input); return err }
	var thumbnail []byte
	for _, op := range []videojob.Operation{
		{Kind: videojob.Convert, Format: "mkv"}, {Kind: videojob.Convert, Format: "webm"},
		{Kind: videojob.Resize, Width: 160, Height: 90}, {Kind: videojob.Compress, CRF: 34},
		{Kind: videojob.Audio}, {Kind: videojob.Thumbnail, AtMS: 1000}, {Kind: videojob.Frames, Count: 3, Every: 12},
	} {
		t.Run(string(op.Kind)+op.Format, func(t *testing.T) {
			a.Operation = op
			if !v.Ready(t.Context()) {
				t.Fatal("not prepared")
			}
			var data []byte
			var r videojob.Result
			last := 0
			err := v.Execute(t.Context(), fetch, func(ctx context.Context, n int) error {
				if n <= last || n >= 100 {
					t.Fatal("nonmonotonic progress", last, n)
				}
				last = n
				return nil
			}, func(ctx context.Context, raw []byte, src io.Reader) error {
				var err error
				r, err = a.Verify(raw)
				if err != nil {
					return err
				}
				data, err = io.ReadAll(src)
				return err
			})
			if err != nil {
				t.Fatalf("execute after %d%%: %v", last, err)
			}
			if last != 98 || r.DurationMS != 3000 || r.Size != int64(len(data)) || r.SHA256 != fmt.Sprintf("%x", sha256.Sum256(data)) {
				t.Fatal("incorrect result", r)
			}
			t.Logf("%s version=%s frames=%d size=%d resolution=%dx%d audio=%v", r.Name, a.Version, r.Frames, r.Size, r.Width, r.Height, r.Audio)
			switch op.Kind {
			case videojob.Thumbnail:
				img, err := png.Decode(bytes.NewReader(data))
				if err != nil || img.Bounds().Dx() != 320 || img.Bounds().Dy() != 180 {
					t.Fatal("invalid thumbnail", err)
				}
				thumbnail = data
			case videojob.Frames:
				z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
				if err != nil || len(z.File) != 3 {
					t.Fatal(err)
				}
				for i, frame := range z.File {
					f, err := frame.Open()
					if err != nil {
						t.Fatal(err)
					}
					raw, err := io.ReadAll(f)
					f.Close()
					if err != nil || frame.Name != fmt.Sprintf("frame-%04d.png", i+1) {
						t.Fatal("frame integrity", err)
					}
					if _, err = png.Decode(bytes.NewReader(raw)); err != nil {
						t.Fatal(err)
					}
					if i == 1 && thumbnail != nil && !bytes.Equal(raw, thumbnail) {
						t.Fatal("frame 12 disagrees with 1s thumbnail")
					}
				}
			case videojob.Audio:
				if !r.Audio || r.Frames != 0 || !bytes.Contains(data, []byte("mp4a")) {
					t.Fatal("expected AAC")
				}
			default:
				if !r.Audio || r.Frames != 36 || op.Kind != videojob.Resize && (r.Width != 320 || r.Height != 180) {
					t.Fatal("lost frames, audio, or changed shape")
				}
				if op.Kind == videojob.Compress && len(data) >= len(input) {
					t.Fatal("sample did not shrink")
				}
				if op.Format == "webm" && !bytes.Contains(data, []byte("V_VP9")) {
					t.Fatal("expected VP9")
				}
			}
		})
	}
	reject := func(ctx context.Context, raw []byte, src io.Reader) error {
		t.Error("unexpected publication")
		return nil
	}
	progress := func(context.Context, int) error { return nil }
	a.Operation = videojob.Operation{Kind: videojob.Audio}
	a.Version = "999"
	if err = v.Execute(t.Context(), fetch, progress, reject); !errors.Is(err, ErrApproval) {
		t.Fatal("mismatched version", err)
	}
	a.Version = cap.Version
	a.Operation = videojob.Operation{Kind: videojob.Convert, Format: "webm"}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	err = v.Execute(ctx, fetch, func(_ context.Context, n int) error {
		if n >= 10 {
			cancel()
		}
		return nil
	}, reject)
	if !errors.Is(err, context.Canceled) || errors.Is(err, ErrCleanup) {
		t.Fatal("cancellation", err)
	}
	a.Seconds = 1
	a.CPU = 10
	if err = v.Execute(t.Context(), fetch, progress, reject); !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, ErrCleanup) {
		t.Fatal("deadline", err)
	}
	a.CPU = 100
	a.Seconds = 30
	input = input[:256]
	if err = v.Execute(t.Context(), fetch, progress, reject); !errors.Is(err, videojob.ErrInvalid) {
		t.Fatal("digest mismatch", err)
	}
	a.Input = fmt.Sprintf("%x", sha256.Sum256(input))
	if err = v.Execute(t.Context(), fetch, progress, reject); !errors.Is(err, videojob.ErrInvalid) {
		t.Fatal("truncated MP4", err)
	}
}
