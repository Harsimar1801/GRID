package sandbox

import (
	"bufio"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"grid.local/grid/internal/runtimeprofile"
	"grid.local/grid/internal/workload/videojob"
)

//go:embed video_runner.py
var videoRunner string

type Video struct {
	Cache    *RuntimeCache
	Approval *videojob.Approval
}

func videoName(tag string) string { return "grid-video-" + strings.TrimPrefix(tag, cacheTagPrefix) }
func (v *Video) Ready(ctx context.Context) bool {
	if v.Cache == nil || !v.Approval.Valid() {
		return false
	}
	return v.Cache.profileReady(ctx, runtimeprofile.FFmpeg, v.Approval.Image, v.Approval.Version)
}

type VideoProgress func(context.Context, int) error
type VideoCommit func(context.Context, []byte, io.Reader) error

func (v *Video) Execute(parent context.Context, fetch func(context.Context, io.Writer) error, progress VideoProgress, commit VideoCommit) (err error) {
	a := v.Approval
	if !a.Valid() || v.Cache == nil || fetch == nil || progress == nil || commit == nil {
		return ErrApproval
	}
	ctx, cancel := context.WithTimeout(parent, time.Duration(a.Seconds)*time.Second)
	defer cancel()
	if err = ctx.Err(); err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "grid-video-")
	if err != nil {
		return ErrLaunch
	}
	defer func() {
		if os.RemoveAll(dir) != nil {
			err = errors.Join(err, ErrCleanup)
		}
	}()
	if strings.ContainsAny(dir, ",\"\r\n") {
		return ErrLaunch
	}
	source := filepath.Join(dir, "source.mp4")
	input, err := os.OpenFile(source, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		return ErrLaunch
	}
	defer input.Close()
	dst := &videoWriter{f: input}
	if err = fetch(ctx, dst); err != nil {
		return err
	}
	if videojob.VerifyFile(input, dst.n, a.Input, "video.mp4") != nil {
		return videojob.ErrInvalid
	}
	if input.Close() != nil {
		return ErrLaunch
	}
	out, err := os.CreateTemp(dir, "output-*")
	if err != nil {
		return ErrLaunch
	}
	defer out.Close()
	raw, err := v.run(ctx, source, out, progress)
	if err != nil {
		return err
	}
	r, err := a.Verify(raw)
	if err != nil || videojob.VerifyFile(out, r.Size, r.SHA256, r.Name) != nil {
		return videojob.ErrInvalid
	}
	if err = progress(ctx, 98); err != nil {
		return err
	}
	return commit(ctx, raw, out)
}

type videoWriter struct {
	f *os.File
	n int64
}

func (w *videoWriter) Write(p []byte) (int, error) {
	if int64(len(p)) > videojob.MaxInput-w.n {
		return 0, videojob.ErrInvalid
	}
	n, err := w.f.Write(p)
	w.n += int64(n)
	return n, err
}

func (v *Video) run(ctx context.Context, source string, out io.Writer, progress VideoProgress) (raw []byte, err error) {
	a := v.Approval
	profile, ok := v.Cache.registry.Find(runtimeprofile.FFmpeg)
	if !ok || profile.ImageID != a.Image {
		return nil, ErrApproval
	}
	unlock, err := v.Cache.lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	records, used, err := v.Cache.receipts()
	if err != nil {
		return nil, err
	}
	rec := records[profile.Kind]
	if rec.Status != runtimeprofile.Ready || rec.Profile != profile || rec.Version != a.Version || used > v.Cache.limit {
		return nil, ErrApproval
	}
	engine, closeEngine, err := v.Cache.docker()
	if err != nil {
		return nil, err
	}
	defer closeEngine()
	img, err := engine.inspect(ctx, rec.Tag)
	if err != nil {
		return nil, err
	}
	if !verifiedRuntimeImage(img, profile) || img.Size != rec.Size {
		return nil, ErrRuntimeImageMismatch
	}
	d, ok := engine.(runtimeDocker)
	if !ok {
		return nil, ErrRuntime
	}
	if err = d.docker.checkLimits(ctx, d.config); err != nil {
		return nil, err
	}
	name := videoName(rec.Tag)
	defer func() {
		if !d.removeProbe(name) {
			err = errors.Join(err, ErrCleanup)
		}
		if errors.Is(err, ErrCleanup) {
			rec.Status, rec.Version = runtimeprofile.Failed, ""
			err = errors.Join(err, v.Cache.save(rec))
		}
	}()
	if !d.removeProbe(name) {
		return nil, ErrCleanup
	}
	request, _ := json.Marshal(map[string]any{"operation": a.Operation, "name": a.Operation.Filename(), "approval": a.ID()})
	args := append(isolationArgs(name, fmt.Sprintf("%d.%02d", a.CPU/100, a.CPU%100), fmt.Sprintf("%dm", a.RAM), "64"),
		"--rm", "--workdir=/media-work", "--tmpfs", "/media-work:rw,noexec,nosuid,nodev,size=80m,mode=0700,uid=65532,gid=65532",
		"--mount", "type=bind,source="+source+",target=/input/source.mp4,readonly",
		"--entrypoint=/usr/bin/env", a.Image, "-i", "PATH=/usr/local/bin:/usr/bin:/bin", "HOME=/tmp", "TMPDIR=/tmp", "OPENBLAS_NUM_THREADS=1",
		"python3", "-I", "-S", "-B", "-c", monitorRunner+"\n"+videoRunner, string(request))
	if err = d.createIsolated(ctx, args); err != nil {
		return nil, err
	}
	if err = enterRuntimeStage(ctx, "run"); err != nil {
		return nil, err
	}
	run, stop := context.WithCancel(ctx)
	defer stop()
	cmd := d.docker.command(run, d.config, "start", "--attach", name)
	feed := follow(ctx, "run")
	cmd.Stderr = feed
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, ErrLaunch
	}
	if cmd.Start() != nil {
		return nil, ErrLaunch
	}
	raw, err = readVideoStream(ctx, stdout, out, a, progress)
	if err != nil {
		stop()
		stdout.Close()
	}
	wait := cmd.Wait()
	feed.finish()
	if ctx.Err() == nil && cmd.ProcessState != nil {
		stageExit(ctx, "run", cmd.ProcessState.ExitCode())
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, err
	}
	if wait != nil {
		return nil, ErrLaunch
	}
	return raw, nil
}

func readVideoStream(ctx context.Context, src io.Reader, dst io.Writer, a *videojob.Approval, progress VideoProgress) ([]byte, error) {
	in := bufio.NewReaderSize(src, 4096)
	last := 0
	for {
		line, err := in.ReadSlice('\n')
		if err != nil {
			return nil, ErrLaunch
		}
		line = line[:len(line)-1]
		if string(line) == "INVALID" {
			return nil, videojob.ErrInvalid
		}
		if s, ok := strings.CutPrefix(string(line), "P "); ok {
			n, err := strconv.Atoi(s)
			if err != nil || n <= last || n > 95 {
				return nil, videojob.ErrInvalid
			}
			if err = progress(ctx, n); err != nil {
				return nil, err
			}
			last = n
			continue
		}
		r, err := a.Verify(line)
		if err != nil || last != 95 {
			return nil, videojob.ErrInvalid
		}
		raw := append([]byte(nil), line...)
		n, err := io.Copy(dst, io.LimitReader(in, r.Size+1))
		if err != nil || n != r.Size {
			return nil, videojob.ErrInvalid
		}
		return raw, nil
	}
}
