package sandbox

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"testing"

	"grid.local/grid/internal/runtimeprofile"
	"grid.local/grid/internal/workload/videojob"
)

func TestVideoShardDocker(t *testing.T) {
	image := os.Getenv("GRID_TEST_VIDEO_IMAGE")
	if image == "" {
		t.Skip("set GRID_TEST_VIDEO_IMAGE")
	}
	ctx := t.Context()
	registry, err := runtimeprofile.NewRegistry([]runtimeprofile.Profile{{Kind: runtimeprofile.FFmpeg, ImageID: image}})
	if err != nil {
		t.Fatal(err)
	}
	cache, err := NewRuntimeCache(t.TempDir(), registry, 2<<30)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := cache.Clean(context.WithoutCancel(ctx), runtimeprofile.FFmpeg); err != nil {
			t.Error(err)
		}
	}()
	cap, err := cache.Prepare(ctx, runtimeprofile.FFmpeg, image)
	if err != nil {
		t.Fatal(err)
	}
	input, err := os.ReadFile("../../examples/video/sample.mp4")
	if err != nil {
		t.Fatal(err)
	}
	for _, op := range []videojob.Operation{{Kind: videojob.Resize, Width: 160, Height: 90}, {Kind: videojob.Compress, CRF: 34}} {
		t.Run(string(op.Kind), func(t *testing.T) {
			approval := &videojob.Approval{Worker: "test", Input: fmt.Sprintf("%x", sha256.Sum256(input)), Image: image, Version: cap.Version, Operation: op, CPU: 100, RAM: 512, Seconds: 35, Distributed: true}
			v := Video{Cache: cache, Approval: approval}
			var segments [2][]byte
			fetch := func(_ context.Context, dst io.Writer) error { _, e := dst.Write(input); return e }
			dependency := func(_ context.Context, ordinal uint32, dst io.Writer) error {
				_, e := dst.Write(segments[ordinal])
				return e
			}
			for i := 0; i <= 2; i++ {
				last := 0
				shard := &videojob.Shard{Index: i, Count: 2}
				err := v.ExecuteShard(ctx, shard, dependency, fetch, func(_ context.Context, n int) error { last = n; return nil },
					func(_ context.Context, raw []byte, src io.Reader) error {
						r, e := approval.Verify(raw)
						if e != nil || !videojob.MatchesShard(r, shard) || r.DurationMS != 3000 || r.Audio != shard.Assembly() {
							t.Fatalf("shard %v result %+v err %v", shard, r, e)
						}
						data, e := io.ReadAll(src)
						if e != nil || r.SHA256 != fmt.Sprintf("%x", sha256.Sum256(data)) {
							t.Fatal("digest", e)
						}
						if !shard.Assembly() {
							segments[i] = data
						}
						if shard.Assembly() && r.Frames != 36 {
							t.Fatal("final frame count", r.Frames)
						}
						if op.Kind == videojob.Compress && shard.Assembly() && len(data) >= len(input) {
							t.Fatal("fixture did not shrink")
						}
						return nil
					})
				if err != nil {
					t.Fatalf("shard %d at %d%%: %v", i, last, err)
				}
			}
			// An assembly with a duplicated first segment in place of a later
			// segment is blocked at the database receipt boundary. A truncated
			// segment must also fail when the sandbox sees its bytes.
			segments[1] = bytes.Clone(segments[1][:64])
			if err := v.ExecuteShard(ctx, &videojob.Shard{Index: 2, Count: 2}, dependency, fetch, func(context.Context, int) error { return nil },
				func(context.Context, []byte, io.Reader) error { t.Error("published invalid media"); return nil }); err == nil {
				t.Fatal("accepted truncated segment")
			}
		})
	}
}
