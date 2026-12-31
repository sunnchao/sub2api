package repository

import (
	"context"
	"log/slog"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/redis/go-redis/v9"
)

const timedOpenInvalidateChannel = "marketing:timed_open:invalidate"

type timedOpenCachePubSub struct {
	rdb *redis.Client
}

// NewTimedOpenCachePubSub creates a Redis Pub/Sub bus for broadcasting
// group_timed_open campaign/schedule updates across all instances.
func NewTimedOpenCachePubSub(rdb *redis.Client) service.TimedOpenCachePubSub {
	return &timedOpenCachePubSub{rdb: rdb}
}

func (c *timedOpenCachePubSub) NotifyTimedOpenUpdate(ctx context.Context) error {
	if c == nil || c.rdb == nil {
		return nil
	}
	return c.rdb.Publish(ctx, timedOpenInvalidateChannel, "refresh").Err()
}

func (c *timedOpenCachePubSub) SubscribeTimedOpenUpdates(ctx context.Context, handler func()) error {
	if c == nil || c.rdb == nil {
		<-ctx.Done()
		return ctx.Err()
	}
	pubsub := c.rdb.Subscribe(ctx, timedOpenInvalidateChannel)
	if _, err := pubsub.Receive(ctx); err != nil {
		_ = pubsub.Close()
		return err
	}
	defer func() {
		if err := pubsub.Close(); err != nil {
			slog.Warn("failed to close timed open cache subscriber", "error", err)
		}
	}()

	messages := pubsub.Channel()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case msg, ok := <-messages:
			if !ok {
				return &timedOpenChannelClosedError{}
			}
			if msg != nil && handler != nil {
				handler()
			}
		}
	}
}

type timedOpenChannelClosedError struct{}

func (*timedOpenChannelClosedError) Error() string {
	return "timed open cache invalidation pubsub channel closed"
}

// TimedOpenCacheBackoff caps reconnect delay when Redis Pub/Sub drops.
func TimedOpenCacheBackoff(prev time.Duration) time.Duration {
	if prev <= 0 {
		return time.Second
	}
	next := prev * 2
	if next > 15*time.Second {
		return 15 * time.Second
	}
	return next
}
