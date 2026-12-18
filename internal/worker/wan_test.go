package worker

import (
	"bytes"
	"context"
	"crypto/sha256"
	"io"
	"strconv"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	pb "grid.local/grid/gen/grid/v1"
	"grid.local/grid/internal/workload/videojob"
)

type inputFrames struct {
	grpc.ServerStreamingClient[pb.FetchInputResponse]
	frames []*pb.FetchInputResponse
}

func (s *inputFrames) Recv() (*pb.FetchInputResponse, error) {
	if len(s.frames) == 0 {
		return nil, io.EOF
	}
	next := s.frames[0]
	s.frames = s.frames[1:]
	return next, nil
}

type transferClient struct {
	pb.GridServiceClient
	frames []*pb.FetchInputResponse
	sent   bytes.Buffer
	offset string
	calls  int
	err    error
}

func (c *transferClient) FetchInput(context.Context, *pb.FetchInputRequest, ...grpc.CallOption) (grpc.ServerStreamingClient[pb.FetchInputResponse], error) {
	c.calls++
	return &inputFrames{frames: c.frames}, c.err
}
func TestInputReceiptRequired(t *testing.T) {
	data := &pb.FetchInputResponse{Offset: proto.Uint64(0), Data: []byte("abc")}
	sum := sha256.Sum256(data.Data)
	end := &pb.FetchInputResponse{Offset: proto.Uint64(3), FinalSha256: sum[:]}
	for _, frames := range [][]*pb.FetchInputResponse{
		{}, {data}, {data, data, end}, {data, end, data}, {data, {Offset: proto.Uint64(3), FinalSha256: make([]byte, 32)}}, {{Data: data.Data}},
	} {
		c := &transferClient{frames: frames}
		a := &Agent{resumable: true}
		err := a.fetch(t.Context(), c, &pb.Assignment{}, io.Discard)
		if status.Code(err) != codes.DataLoss || c.calls != 1 {
			t.Fatal("accepted or retried corrupt transfer", err, c.calls)
		}
	}
	for _, code := range []codes.Code{codes.PermissionDenied, codes.FailedPrecondition, codes.Unauthenticated} {
		c := &transferClient{err: status.Error(code, "denied")}
		a := &Agent{resumable: true}
		if err := a.fetch(t.Context(), c, &pb.Assignment{}, io.Discard); status.Code(err) != code || c.calls != 1 {
			t.Fatal("retried denied transfer")
		}
	}
}

type uploadStream struct {
	grpc.ClientStreamingClient[pb.CommitVideoRequest, pb.CommitVideoResponse]
	client *transferClient
}

func (c *transferClient) CommitVideo(context.Context, ...grpc.CallOption) (grpc.ClientStreamingClient[pb.CommitVideoRequest, pb.CommitVideoResponse], error) {
	return uploadStream{client: c}, nil
}
func (s uploadStream) Header() (metadata.MD, error) {
	return metadata.Pairs("grid-upload-offset", s.client.offset), nil
}
func (s uploadStream) Send(msg *pb.CommitVideoRequest) error {
	_, err := s.client.sent.Write(msg.GetData())
	return err
}
func (s uploadStream) CloseAndRecv() (*pb.CommitVideoResponse, error) {
	return &pb.CommitVideoResponse{}, nil
}

func TestUploadFromConfirmedOffset(t *testing.T) {
	data := append(bytes.Repeat([]byte("a"), videojob.Chunk), []byte("suffix")...)
	for _, offset := range []int{0, videojob.Chunk, len(data), -1, 1, len(data) + 1} {
		c := &transferClient{offset: strconv.Itoa(offset)}
		src := bytes.NewReader(data)
		src.Seek(0, io.SeekEnd)
		err := uploadVideo(t.Context(), c, &pb.VideoHeader{Resumable: true}, src)
		if offset < 0 || offset == 1 || offset > len(data) {
			if status.Code(err) != codes.DataLoss || c.sent.Len() != 0 {
				t.Fatal("invalid offset", offset, err)
			}
		} else if err != nil || !bytes.Equal(c.sent.Bytes(), data[offset:]) {
			t.Fatal("incorrect suffix", offset, err)
		}
	}
}

type resultClient struct {
	pb.GridServiceClient
	first *pb.ReportRequest
	calls int
}

func (c *resultClient) Report(ctx context.Context, r *pb.ReportRequest, _ ...grpc.CallOption) (*pb.ReportResponse, error) {
	c.calls++
	if c.calls == 1 {
		c.first = proto.Clone(r).(*pb.ReportRequest)
		return nil, status.Error(codes.Unavailable, "lost ack")
	}
	if !proto.Equal(c.first, r) {
		return nil, status.Error(codes.FailedPrecondition, "changed")
	}
	return &pb.ReportResponse{}, nil
}
func TestLostResultAcknowledgement(t *testing.T) {
	c := &resultClient{}
	r := &pb.ReportRequest{TaskId: "task", AttemptId: "attempt", LeaseId: "lease", FencingToken: 2, Outcome: &pb.ReportRequest_Lines{Lines: 15}}
	if err := reportResult(t.Context(), c, r); err != nil || c.calls != 2 {
		t.Fatal(err, c.calls)
	}
}
