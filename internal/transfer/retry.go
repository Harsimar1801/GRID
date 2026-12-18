// Package transfer bounds retries of explicitly replay-safe operations.
package transfer

import (
	"context"
	"math/rand/v2"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func Transient(err error) bool {
	switch status.Code(err) {
	case codes.Unavailable, codes.DeadlineExceeded:
		return true
	}
	return false
}

// Retry never extends the caller's deadline. Claims, enrollment, consent and
// arbitrary execution are not replay-safe and must not use this helper.
func Retry(ctx context.Context, call func() error) error {
	for i := 0; ; i++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		err := call()
		if i >= 4 || !Transient(err) {
			return err
		}
		delay := (150 * time.Millisecond) << i
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay + rand.N(delay)):
		}
	}
}
