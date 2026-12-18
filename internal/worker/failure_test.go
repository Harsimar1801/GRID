package worker

import (
	"context"
	"io"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	pb "grid.local/grid/gen/grid/v1"
	"grid.local/grid/internal/sandbox"
	"grid.local/grid/internal/workload"
)

func TestRecoveryFailureClasses(t *testing.T) {
	for _, tc := range []struct {
		err   error
		class pb.FailureClass
		retry bool
	}{
		{context.DeadlineExceeded, pb.FailureClass_FAILURE_CLASS_TIMEOUT, true},
		{sandbox.ErrLaunch, pb.FailureClass_FAILURE_CLASS_RUNTIME, true},
		{io.ErrUnexpectedEOF, pb.FailureClass_FAILURE_CLASS_TRANSFER, true},
		{status.Error(codes.DataLoss, "receipt"), pb.FailureClass_FAILURE_CLASS_TRANSFER, true},
		{status.Error(codes.Unavailable, "storage"), pb.FailureClass_FAILURE_CLASS_TRANSFER, true},
		{workload.ErrInvalid, pb.FailureClass_FAILURE_CLASS_INVALID_INPUT, false},
		{status.Error(codes.ResourceExhausted, "limit"), pb.FailureClass_FAILURE_CLASS_RESOURCE_LIMIT, false},
	} {
		f := executionFailure(tc.err)
		if f.Retryable != tc.retry || f.Classification != tc.class {
			t.Fatal(tc.err, f)
		}
	}
}
