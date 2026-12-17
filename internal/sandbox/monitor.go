package sandbox

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/base64"
	"strconv"
	"strings"

	"grid.local/grid/internal/monitor"
)

//go:embed monitor_runner.py
var monitorRunner string

type stageKey struct{}
type StageReporter func(context.Context, string) error

// Synchronous attempt boundaries are independent of the lossy log queue.
func WithStageReporter(ctx context.Context, report StageReporter) context.Context {
	return context.WithValue(ctx, stageKey{}, report)
}

func enterRuntimeStage(ctx context.Context, stage string) error {
	if report, ok := ctx.Value(stageKey{}).(StageReporter); ok {
		return report(ctx, stage)
	}
	return ctx.Err()
}

// Only decode bounded runner frames. The Docker CLI, interpreter errors,
// command lines and binary results are never copied to the event sink.
type runnerFeed struct {
	checkpoint    func(uint32, uint32) error
	checkpointErr error
	ctx           context.Context
	stage         string
	frame         []byte
	skip          bool
	lines         [2]bytes.Buffer
	total         [2]int
	count         int
	truncated     bool
}

func follow(ctx context.Context, stage string) *runnerFeed {
	monitor.Status(ctx, stage, "running")
	return &runnerFeed{ctx: ctx, stage: stage}
}

func (f *runnerFeed) Write(b []byte) (int, error) {
	n := len(b)
	for len(b) > 0 && f.count < 4096 {
		i := bytes.IndexByte(b, '\n')
		size := len(b)
		if i >= 0 {
			size = i
		}
		if len(f.frame)+size > 2200 {
			f.skip = true
		}
		if !f.skip {
			f.frame = append(f.frame, b[:size]...)
		}
		if i < 0 {
			break
		}
		if !f.skip {
			f.parse(string(f.frame))
		}
		f.count++
		f.frame = f.frame[:0]
		f.skip = false
		b = b[i+1:]
	}
	return n, nil
}

func (f *runnerFeed) parse(line string) {
	if line == "GRID dependencies ready" {
		monitor.Dependency(f.ctx, "Verified Java dependency digests")
		return
	}
	fields := strings.Fields(line)
	if len(fields) < 3 || fields[0] != "GRID" {
		return
	}
	if fields[1] == "prefix" && f.checkpoint != nil && f.checkpointErr == nil && len(fields) == 4 {
		n, a := strconv.ParseUint(fields[2], 10, 32)
		h, b := strconv.ParseUint(fields[3], 10, 32)
		if a != nil || b != nil {
			f.checkpointErr = ErrLaunch
			return
		}
		f.checkpointErr = f.checkpoint(uint32(n), uint32(h))
		return
	}
	if fields[1] == "usage" && len(fields) == 5 {
		cpu, a := strconv.ParseUint(fields[2], 10, 64)
		mem, b := strconv.ParseUint(fields[3], 10, 64)
		elapsed, c := strconv.ParseUint(fields[4], 10, 64)
		s := monitor.Sample{Kind: "usage", Stage: f.stage, CPU: cpu, Memory: mem, Elapsed: elapsed}
		if a == nil && b == nil && c == nil && (monitor.Update{Sequence: 1, Samples: []monitor.Sample{s}}).Valid() {
			monitor.Emit(f.ctx, s)
		}
		return
	}
	if len(fields) != 3 || fields[1] != "stdout" && fields[1] != "stderr" {
		return
	}
	channel := 0
	if fields[1] == "stderr" {
		channel = 1
	}
	data, err := base64.StdEncoding.DecodeString(fields[2])
	if err != nil || len(data) > 1536 {
		return
	}
	for _, c := range data {
		if f.total[channel] >= 8192 {
			f.truncated = true
			return
		}
		f.total[channel]++
		if c == '\n' {
			f.flush(channel)
		} else {
			f.lines[channel].WriteByte(c)
		}
	}
}

func (f *runnerFeed) flush(i int) {
	line := strings.TrimSuffix(f.lines[i].String(), "\r")
	f.lines[i].Reset()
	monitor.Emit(f.ctx, monitor.Sample{Kind: [2]string{"stdout", "stderr"}[i], Stage: f.stage, Text: monitor.Redact(line)})
}

func (f *runnerFeed) finish() {
	for i := range f.lines {
		if f.lines[i].Len() > 0 && f.total[i] < 8192 {
			f.flush(i)
		} else if f.lines[i].Len() > 0 {
			f.truncated = true
		}
	}
	if f.truncated || f.count >= 4096 {
		monitor.Status(f.ctx, f.stage, "output_truncated")
	}
}

// Apply the same redaction to new receipts. Preserve artifact bytes.
func safeLog(raw []byte, args ...string) []byte {
	lines := strings.Split(string(raw), "\n")
	for i, line := range lines {
		lines[i] = monitor.Redact(strings.TrimSuffix(line, "\r"), args...)
	}
	if len(raw) == 8192 && lines[len(lines)-1] != "" {
		lines[len(lines)-1] = "[truncated]"
	}
	result := strings.Join(lines, "\n")
	if len(result) > len(raw) {
		return []byte("[redacted]")
	}
	return []byte(result)
}

func stageExit(ctx context.Context, stage string, code int) {
	if code < 0 || code > 255 {
		return
	}
	v := int32(code)
	monitor.Emit(ctx, monitor.Sample{Kind: "exit", Stage: stage, Exit: &v})
}
