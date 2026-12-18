package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"path/filepath"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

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

type reviewLink struct {
	pb.GridServiceClient
	calls  int
	reject bool
}
type reviewStream struct {
	grpc.ServerStreamingClient[pb.DownloadReviewResponse]
	offset uint64
	sent   bool
}

func (s *reviewStream) Recv() (*pb.DownloadReviewResponse, error) {
	if s.sent {
		if s.offset == 0 {
			return nil, status.Error(codes.Unavailable, "disconnected")
		}
		return nil, io.EOF
	}
	s.sent = true
	return &pb.DownloadReviewResponse{Offset: proto.Uint64(s.offset), Data: []byte("part")}, nil
}
func (c *reviewLink) DownloadReview(_ context.Context, q *pb.DownloadReviewRequest, _ ...grpc.CallOption) (grpc.ServerStreamingClient[pb.DownloadReviewResponse], error) {
	c.calls++
	if q.WorkerId != "desk" || q.RequestId != "request" || q.ApprovalSha256 != "digest" || q.Offset != uint64(4*(c.calls-1)) {
		return nil, review.Invalid
	}
	if c.reject && q.Offset > 0 {
		return nil, status.Error(codes.PermissionDenied, "withdrawn")
	}
	return &reviewStream{offset: q.Offset}, nil
}
func TestReviewResumeRechecksApproval(t *testing.T) {
	for _, reject := range []bool{false, true} {
		client := &reviewLink{reject: reject}
		recv := reviewReceiver(t.Context(), client, "desk", review.Record{ID: "request", Digest: "digest"})
		if _, err := recv(); err != nil {
			t.Fatal(err)
		}
		msg, err := recv()
		if reject {
			if status.Code(err) != codes.PermissionDenied || msg != nil {
				t.Fatal("continued revoked project", err)
			}
		} else if err != nil || msg.GetOffset() != 4 {
			t.Fatal("did not resume project", err)
		}
		if client.calls != 2 {
			t.Fatal("unexpected retries", client.calls)
		}
	}
}
