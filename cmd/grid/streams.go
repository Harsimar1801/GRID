package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type logEvent struct {
	ID   int64           `json:"id"`
	Type string          `json:"event"`
	Data json.RawMessage `json:"data"`
}

func (c *controller) logs(ctx context.Context, out io.Writer, path string, cursor int64, follow bool) error {
	failures := 0
	for {
		stream, cancel := context.WithTimeout(ctx, 60*time.Second)
		received := false
		done, err := c.logPage(stream, out, path, &cursor, follow, &received)
		cancel()
		if done {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var problem *apiError
		if !follow || errors.As(err, &problem) && problem.status != 429 && problem.status < 500 {
			return err
		}
		if received {
			failures = 0
		}
		failures++
		if failures >= 5 {
			return fmt.Errorf("execution log reconnect limit reached after event %d: %w", cursor, err)
		}
		timer := time.NewTimer(time.Duration(failures) * time.Second)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

func (c *controller) logPage(ctx context.Context, out io.Writer, path string, cursor *int64, follow bool, received *bool) (bool, error) {
	res, err := c.request(ctx, http.MethodGet, path, nil, map[string]string{"Accept": "text/event-stream", "Last-Event-ID": strconv.FormatInt(*cursor, 10)})
	if err != nil {
		return false, err
	}
	defer res.Body.Close()
	media, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if media != "text/event-stream" {
		return true, errors.New("controller returned an invalid execution event stream")
	}
	in := bufio.NewScanner(res.Body)
	in.Buffer(make([]byte, 4096), 64<<10)
	encoder := json.NewEncoder(out)
	var frame logEvent
	hasID := false
	for in.Scan() {
		line := in.Text()
		if line != "" {
			key, value, _ := strings.Cut(line, ":")
			value = strings.TrimPrefix(value, " ")
			switch key {
			case "id":
				frame.ID, err = strconv.ParseInt(value, 10, 64)
				if err != nil || frame.ID < 0 {
					return true, errors.New("invalid execution event ID")
				}
				hasID = true
			case "event":
				frame.Type = value
			case "data":
				frame.Data = append(frame.Data, []byte(value)...)
				frame.Data = append(frame.Data, '\n')
			}
			if len(frame.Data) > 64<<10 {
				return true, errors.New("execution event exceeds size limit")
			}
			continue
		}
		if frame.Type == "" && len(frame.Data) == 0 {
			continue
		}
		if !hasID || !json.Valid(frame.Data) {
			return true, errors.New("invalid execution event")
		}
		switch frame.Type {
		case "execution", "gap":
			if frame.ID <= *cursor {
				return true, errors.New("execution event cursor did not advance")
			}
		case "snapshot", "end":
			if frame.ID != *cursor {
				return true, errors.New("execution event snapshot has an unexpected cursor")
			}
		default:
			return true, errors.New("unknown execution event type")
		}
		if err = encoder.Encode(frame); err != nil {
			return true, err
		}
		*cursor = frame.ID
		*received = true
		if frame.Type == "end" || frame.Type == "snapshot" && !follow {
			return true, nil
		}
		frame, hasID = logEvent{}, false
	}
	if err = in.Err(); err == nil {
		err = io.ErrUnexpectedEOF
	}
	return false, err
}

type downloaded struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size_bytes"`
}

func (c *controller) download(ctx context.Context, path, destination string) (downloaded, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	var info downloaded
	if _, err := os.Lstat(destination); err == nil {
		return info, errors.New("destination already exists")
	} else if !errors.Is(err, os.ErrNotExist) {
		return info, err
	}
	res, err := c.request(ctx, http.MethodGet, path, nil, nil)
	if err != nil {
		return info, err
	}
	defer res.Body.Close()
	checksum := res.Header.Get("X-Checksum-SHA256")
	digest, err := hex.DecodeString(checksum)
	if err != nil || len(digest) != sha256.Size || res.ContentLength < 0 || res.ContentLength == math.MaxInt64 {
		return info, errors.New("invalid artifact checksum or size metadata")
	}
	stage, err := os.CreateTemp(filepath.Dir(destination), ".grid-download-*")
	if err != nil {
		return info, err
	}
	defer os.Remove(stage.Name())
	hash := sha256.New()
	size, err := io.Copy(io.MultiWriter(stage, hash), io.LimitReader(res.Body, res.ContentLength+1))
	if err = errors.Join(err, stage.Close()); err != nil {
		return info, err
	}
	got := hex.EncodeToString(hash.Sum(nil))
	if size != res.ContentLength || !strings.EqualFold(got, checksum) {
		return info, errors.New("artifact size or SHA-256 mismatch")
	}
	if err = ctx.Err(); err != nil {
		return info, err
	}
	// A same-directory hard link makes the verified file visible in one step
	// and leaves an existing destination intact, including a concurrent writer.
	if err = os.Link(stage.Name(), destination); err != nil {
		return info, fmt.Errorf("publish verified download: %w", err)
	}
	return downloaded{destination, got, size}, nil
}
