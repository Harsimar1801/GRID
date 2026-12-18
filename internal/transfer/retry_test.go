package transfer

import (
	"context"
	"errors"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestCancellationAndDeniedRetries(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	calls := 0
	err := Retry(ctx, func() error { calls++; cancel(); return status.Error(codes.Unavailable, "interrupted") })
	if !errors.Is(err, context.Canceled) || calls != 1 {
		t.Fatal(err, calls)
	}
	for _, code := range []codes.Code{codes.Canceled, codes.PermissionDenied, codes.InvalidArgument, codes.DataLoss, codes.FailedPrecondition} {
		calls = 0
		err := Retry(t.Context(), func() error { calls++; return status.Error(code, "rejected") })
		if status.Code(err) != code || calls != 1 {
			t.Fatal(err, calls)
		}
	}
	ctx, stop := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer stop()
	if err := Retry(ctx, func() error { return status.Error(codes.DeadlineExceeded, "timed out") }); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
}
