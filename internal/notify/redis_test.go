package notify

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestRedisListener(t *testing.T) {
	if os.Getenv("GRID_TEST_CLUSTER") != "true" {
		t.Skip("requires test Compose Redis")
	}
	c := Connect("127.0.0.1:56379")
	defer c.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	wake := make(chan struct{}, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		Listen(ctx, c, func() {
			select {
			case wake <- struct{}{}:
			default:
			}
		})
	}()
	for {
		Publish(ctx, c)
		select {
		case <-wake:
			cancel()
			select {
			case <-done:
				return
			case <-time.After(time.Second):
				t.Fatal("listener leaked")
			}
		case <-ctx.Done():
			t.Fatal("missing Redis wake")
		case <-time.After(50 * time.Millisecond):
		}
	}
}
