// Package monitor contains untrusted, write-only runtime observations.
// Authorization and lifecycle transitions are independent of observation.
package monitor

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	MaxText    = 1024
	MaxSamples = 8
	MaxBatches = 1024
	PageSize   = 32
)

type Sample struct {
	Kind    string `json:"kind"`
	Stage   string `json:"stage"`
	Text    string `json:"text,omitempty"`
	Exit    *int32 `json:"exit_code,omitempty"`
	CPU     uint64 `json:"cpu_usec,omitempty"`
	Memory  uint64 `json:"memory_bytes,omitempty"`
	Elapsed uint64 `json:"elapsed_usec,omitempty"`
}

type Update struct {
	Sequence uint32
	Samples  []Sample
}

type Page struct {
	State string
	Head  int64
	Rows  []json.RawMessage
}

func (u Update) Valid() bool {
	if u.Sequence == 0 || u.Sequence > MaxBatches || len(u.Samples) == 0 || len(u.Samples) > MaxSamples {
		return false
	}
	for _, s := range u.Samples {
		switch s.Stage {
		case "prepare", "compile", "build", "run", "upload":
		default:
			return false
		}
		if s.Kind != "usage" && (s.CPU != 0 || s.Memory != 0 || s.Elapsed != 0) || s.Kind != "exit" && s.Exit != nil {
			return false
		}
		switch s.Kind {
		case "usage":
			if s.Elapsed == 0 || s.Elapsed > 4_000_000_000 || s.CPU > 8_000_000_000 || s.Memory > 64<<30 || s.Text != "" {
				return false
			}
		case "exit":
			if s.Exit == nil || *s.Exit < 0 || *s.Exit > 255 || s.Text != "" {
				return false
			}
		case "stdout", "stderr":
			if len(s.Text) > MaxText || !utf8.ValidString(s.Text) || strings.ContainsAny(s.Text, "\r\n\x00") {
				return false
			}
		case "dependency":
			if s.Stage != "prepare" {
				return false
			}
			switch s.Text {
			case "Verified offline Python dependency receipt", "Verified Java dependency digests", "Validated offline build manifest and prepared image":
			default:
				return false
			}
		case "status":
			switch s.Text {
			case "starting", "checking_dependencies", "dependencies_ready", "cache_hit", "preparing", "running", "uploading", "output_truncated":
			default:
				return false
			}
		default:
			return false
		}
	}
	return true
}

// Suppress the entire line, including quoted values with spaces. Only
// complete records reach this boundary, never arbitrary transport chunks.
var sensitive = regexp.MustCompile("(?i)(password|passwd|pwd|secret|authorization|bearer|api[-_ ]?key|access[-_ ]?key|token|cookie|private[-_ ]?key|credentials?|connection[-_ ]?string|[a-z][a-z0-9+.-]*://|grid_[a-z0-9_]+|[a-z0-9_]+\\s*=|[a-z0-9+/_-]{32})")

func Redact(line string, values ...string) string {
	if len(line) > MaxText || !utf8.ValidString(line) || sensitive.MatchString(line) || strings.IndexFunc(line, func(r rune) bool { return unicode.IsControl(r) && r != '\t' || unicode.Is(unicode.Cf, r) }) >= 0 {
		return "[redacted]"
	}
	for _, v := range values {
		if v != "" && strings.Contains(line, v) {
			return "[redacted]"
		}
		if _, val, ok := strings.Cut(v, "="); ok && val != "" && strings.Contains(line, val) {
			return "[redacted]"
		}
	}
	return line
}

type key struct{}
type Sink func(Sample)

func Observe(ctx context.Context, sink Sink) context.Context {
	return context.WithValue(ctx, key{}, sink)
}
func Emit(ctx context.Context, s Sample) {
	if fn, ok := ctx.Value(key{}).(Sink); ok {
		fn(s)
	}
}
func Dependency(ctx context.Context, text string) {
	Emit(ctx, Sample{Kind: "dependency", Stage: "prepare", Text: text})
	Status(ctx, "prepare", "dependencies_ready")
}
func Status(ctx context.Context, stage, text string) {
	Emit(ctx, Sample{Kind: "status", Stage: stage, Text: text})
}
