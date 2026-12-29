package repository

import (
	"context"
	"errors"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/redis/go-redis/v9"
)

var errNewAPIOAuthStateStoreUnavailable = errors.New("newapi oauth state store is not configured")

type newAPIOAuthStateStore struct {
	redis *redis.Client
}

// NewNewAPIOAuthStateStore creates a Redis-backed state store for New API OAuth transactions.
func NewNewAPIOAuthStateStore(redisClient *redis.Client) service.NewAPIOAuthStateStore {
	return &newAPIOAuthStateStore{redis: redisClient}
}

func (s *newAPIOAuthStateStore) Set(ctx context.Context, key string, value []byte, ttl time.Duration) error {
	if s == nil || s.redis == nil {
		return errNewAPIOAuthStateStoreUnavailable
	}
	return s.redis.Set(ctx, key, value, ttl).Err()
}

func (s *newAPIOAuthStateStore) GetDel(ctx context.Context, key string) ([]byte, error) {
	if s == nil || s.redis == nil {
		return nil, errNewAPIOAuthStateStoreUnavailable
	}
	return s.redis.GetDel(ctx, key).Bytes()
}
