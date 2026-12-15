// Package notify provides best-effort wakeups. Consumers always poll PostgreSQL
// via the controller, even when a signal arrives.
package notify

import (
	"context"
	"time"

	"github.com/redis/go-redis/v9"
)

const channel = "grid:ready"

func Connect(addr string) *redis.Client {
	if addr == "" {
		return nil
	}
	return redis.NewClient(&redis.Options{Addr: addr, DialTimeout: 200 * time.Millisecond, ReadTimeout: 200 * time.Millisecond, WriteTimeout: 200 * time.Millisecond, MaxRetries: -1})
}

func Publish(ctx context.Context, c *redis.Client) {
	if c != nil {
		_ = c.Publish(ctx, channel, "ready").Err()
	}
}

// Listen receives hints only on the controller. Loss, duplicate messages
// and a disconnected Redis leave the normal polling cycle intact.
func Listen(ctx context.Context, c *redis.Client, wake func()) {
	messages := Subscribe(ctx, c)
	if messages == nil {
		return
	}
	for {
		select {
		case <-ctx.Done():
			return
		case msg, ok := <-messages:
			if !ok {
				return
			}
			if msg.Payload == "ready" {
				wake()
			}
		}
	}
}

func Subscribe(ctx context.Context, c *redis.Client) <-chan *redis.Message {
	if c == nil {
		return nil
	}
	sub := c.Subscribe(ctx, channel)
	context.AfterFunc(ctx, func() { _ = sub.Close() })
	return sub.Channel(redis.WithChannelSize(1))
}
