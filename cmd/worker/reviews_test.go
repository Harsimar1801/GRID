package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"path/filepath"
	"testing"

	pb "grid.local/grid/gen/grid/v1"
	"grid.local/grid/internal/projectbundle"
	"grid.local/grid/internal/review"
)

func TestReviewDownloadVerification(t *testing.T) {
	var zip bytes.Buffer
	if err := projectbundle.PackDirectory(&zip, "../../examples/java/matrix"); err != nil {
		t.Fatal(err)
	}
	data := zip.Bytes()
	digest := fmt.Sprintf("%x", sha256.Sum256(data))
	manifest, err := projectbundle.Inspect(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"correct", "corrupt", "short", "oversize", "different manifest"} {
		t.Run(mode, func(t *testing.T) {
			m := manifest
			r := review.Record{Manifest: &m, Size: int64(len(data))}
			input := bytes.Clone(data)
			switch mode {
			case "corrupt":
				input[2] ^= 1
			case "short":
				input = input[:len(input)-1]
			case "oversize":
				input = append(input, 0)
			case "different manifest":
				m.Sources = []string{"Other.java"}
			}
			var progress int64
			err := downloadBundle(filepath.Join(t.TempDir(), "project.zip"), r, digest, func() (*pb.DownloadReviewResponse, error) {
				if len(input) == 0 {
					return nil, io.EOF
				}
				n := min(51, len(input))
				chunk := input[:n]
				input = input[n:]
				return &pb.DownloadReviewResponse{Data: chunk}, nil
			}, func(n int64) {
				if n <= progress || n > r.Size {
					t.Error("invalid progress")
				}
				progress = n
			})
			if (err == nil) != (mode == "correct") || err == nil && progress != r.Size {
				t.Fatal(mode, err)
			}
		})
	}
}
