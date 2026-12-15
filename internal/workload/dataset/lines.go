// Package dataset contains the sole executable workload in prototype 1.
package dataset

import (
	"bytes"
	"context"
	"io"
	"regexp"
	"strings"

	"grid.local/grid/internal/workload"
)

const (
	Name      = "dataset.lines.v1"
	MaxInputs = 1024
	MaxBytes  = 256 << 20
)

var objectKey = regexp.MustCompile(`^datasets/[a-zA-Z0-9][a-zA-Z0-9/_.-]{0,239}$`)

type Lines struct{}

var _ workload.Adapter = Lines{}

func (Lines) Plan(keys []string) ([]workload.Partition, error) {
	if len(keys) < 1 || len(keys) > MaxInputs {
		return nil, workload.ErrInvalid
	}
	seen := make(map[string]bool, len(keys))
	parts := make([]workload.Partition, 0, len(keys))
	for _, key := range keys {
		if seen[key] || !objectKey.MatchString(key) || strings.Contains(key, "..") || strings.Contains(key, "//") || strings.HasSuffix(key, "/") {
			return nil, workload.ErrInvalid
		}
		seen[key] = true
		parts = append(parts, workload.Partition{Adapter: Name, Input: key})
	}
	return parts, nil
}

func (l Lines) Execute(ctx context.Context, src workload.Source, p workload.Partition) (workload.Result, error) {
	if _, err := l.Plan([]string{p.Input}); err != nil || p.Adapter != Name {
		return workload.Result{}, workload.ErrInvalid
	}
	r, err := src.Open(ctx, p.Input)
	if err != nil {
		return workload.Result{}, err
	}
	defer r.Close()
	return CountLines(ctx, r)
}

// CountLines is the streaming operation compiled into GRID's trusted image.
func CountLines(ctx context.Context, r io.Reader) (workload.Result, error) {
	return count(ctx, r, MaxBytes)
}

// Count LF delimiters and one last nonempty, unterminated record.
func count(ctx context.Context, r io.Reader, limit int64) (workload.Result, error) {
	buf := make([]byte, 64<<10)
	var lines int64
	var tail bool
	for {
		if err := ctx.Err(); err != nil {
			return workload.Result{}, err
		}
		n, err := r.Read(buf)
		if n > 0 {
			limit -= int64(n)
			if limit < 0 {
				return workload.Result{}, workload.ErrInvalid
			}
			lines += int64(bytes.Count(buf[:n], []byte{'\n'}))
			tail = buf[n-1] != '\n'
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return workload.Result{}, err
		}
	}
	if tail {
		lines++
	}
	return workload.Result{Value: lines}, nil
}
