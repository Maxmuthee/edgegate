package cache

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

func TestStoreRoundTripAndExpiry(t *testing.T) {
	mr := miniredis.RunT(t)
	s := NewStore(redis.NewClient(&redis.Options{Addr: mr.Addr()}), 10*time.Second)
	ctx := context.Background()

	if s.Get(ctx, "/api/products") != nil {
		t.Fatal("empty cache should miss")
	}
	want := &Entry{Status: 200, ContentType: "application/json", Body: `{"content":[]}`}
	if err := s.Set(ctx, "/api/products", want); err != nil {
		t.Fatal(err)
	}
	got := s.Get(ctx, "/api/products")
	if got == nil || got.Body != want.Body || got.ContentType != want.ContentType {
		t.Fatalf("got %+v", got)
	}

	mr.FastForward(11 * time.Second)
	if s.Get(ctx, "/api/products") != nil {
		t.Fatal("entry should expire after the TTL")
	}

	mr.Close() // Redis gone: a miss, not an error
	if s.Get(ctx, "/api/products") != nil {
		t.Fatal("outage should read as a miss")
	}
}
