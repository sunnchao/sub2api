//go:build unit

package repository

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func TestNewAPIOAuthStateStore(t *testing.T) {
	ctx := context.Background()

	var nilStore *newAPIOAuthStateStore
	require.Error(t, nilStore.Set(ctx, "k", []byte("v"), time.Minute))
	_, err := nilStore.GetDel(ctx, "k")
	require.Error(t, err)

	emptyStore := NewNewAPIOAuthStateStore(nil)
	require.Error(t, emptyStore.Set(ctx, "k", []byte("v"), time.Minute))
	_, err = emptyStore.GetDel(ctx, "k")
	require.Error(t, err)

	mr := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = client.Close() })

	store := NewNewAPIOAuthStateStore(client)
	require.NoError(t, store.Set(ctx, "oauth:newapi:1", []byte(`{"v":"abc"}`), time.Minute))

	got, err := store.GetDel(ctx, "oauth:newapi:1")
	require.NoError(t, err)
	require.Equal(t, `{"v":"abc"}`, string(got))

	_, err = store.GetDel(ctx, "oauth:newapi:1")
	require.Error(t, err)

	require.NoError(t, store.Set(ctx, "oauth:newapi:2", []byte("exp"), 30*time.Second))
	mr.FastForward(31 * time.Second)
	_, err = store.GetDel(ctx, "oauth:newapi:2")
	require.Error(t, err)
}
