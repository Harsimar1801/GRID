package controller

import (
	"bytes"
	"io"
	"os"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	pb "grid.local/grid/gen/grid/v1"
)

func TestInterruptedUploadOwnership(t *testing.T) {
	s := &Server{}
	defer s.CloseUploads()
	h := &pb.VideoHeader{AttemptId: "attempt", TaskId: "task", LeaseId: "lease", FencingToken: 3, Result: []byte("one artifact"), Resumable: true}
	u := &s.uploads
	f, err := u.take(h)
	if err != nil {
		t.Fatal(err)
	}
	name := f.file.Name()
	if _, err = u.take(h); status.Code(err) != codes.Unavailable {
		t.Fatal("concurrent writer", err)
	}
	n, err := f.file.WriteString("first")
	if err != nil {
		t.Fatal(err)
	}
	f.size = int64(n)
	u.release(h.AttemptId, true)
	for _, change := range []func(*pb.VideoHeader){
		func(other *pb.VideoHeader) { other.FencingToken++ },
		func(other *pb.VideoHeader) { other.LeaseId = "other" },
		func(other *pb.VideoHeader) { other.TaskId = "other" },
		func(other *pb.VideoHeader) { other.Result[0] ^= 1 },
	} {
		other := proto.Clone(h).(*pb.VideoHeader)
		change(other)
		if _, err = u.take(other); status.Code(err) != codes.FailedPrecondition {
			t.Fatal("resumed unrelated artifact", err)
		}
	}
	resumed, err := u.take(h)
	if err != nil || resumed.size != 5 {
		t.Fatal(err)
	}
	if _, err = resumed.file.WriteString("-second"); err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(io.NewSectionReader(resumed.file, 0, 12))
	if err != nil || !bytes.Equal(data, []byte("first-second")) {
		t.Fatal(err)
	}
	u.release(h.AttemptId, true)
	s.CloseUploads()
	if _, err = os.Stat(name); !os.IsNotExist(err) {
		t.Fatal("fragment leaked")
	}
	if _, err = u.take(h); status.Code(err) != codes.Unavailable {
		t.Fatal("admitted while draining")
	}
}
