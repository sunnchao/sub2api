package service

import (
	"context"
	"time"
)

// NewAPIOAuthStateStore persists single-use authorization state transactions
// for the New API one-click sign-in flow.
type NewAPIOAuthStateStore interface {
	Set(ctx context.Context, key string, value []byte, ttl time.Duration) error
	GetDel(ctx context.Context, key string) ([]byte, error)
}
