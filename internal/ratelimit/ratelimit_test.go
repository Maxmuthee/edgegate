package ratelimit

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/Maxmuthee/edgegate/internal/config"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

func TestBucketEmptiesThenRefillsAtTheRate(t *testing.T) {
	mr := miniredis.RunT(t)
	start := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	mr.SetTime(start)
	l := New(redis.NewClient(&redis.Options{Addr: mr.Addr()}), slog.New(slog.DiscardHandler))
	rate := config.Rate{Burst: 3, PerSecond: 1}
	ctx := context.Background()

	for i := 0; i < 3; i++ {
		if d := l.Allow(ctx, "user:amina", rate); !d.Allowed || d.Remaining != 2-i {
			t.Fatalf("request %d: %+v", i+1, d)
		}
	}
	d := l.Allow(ctx, "user:amina", rate)
	if d.Allowed || d.RetryAfter != time.Second || d.RetryAfterSeconds() != 1 {
		t.Fatalf("4th request in the same instant should wait 1 s: %+v", d)
	}
	// other clients have their own bucket
	if !l.Allow(ctx, "user:otieno", rate).Allowed {
		t.Fatal("a different key must not share the bucket")
	}

	mr.SetTime(start.Add(1500 * time.Millisecond)) // 1.5 tokens back
	if !l.Allow(ctx, "user:amina", rate).Allowed {
		t.Fatal("a token should have refilled")
	}
	if d := l.Allow(ctx, "user:amina", rate); d.Allowed || d.RetryAfter != 500*time.Millisecond {
		t.Fatalf("half a token left, should wait 500 ms: %+v", d)
	}

	mr.SetTime(start.Add(time.Hour)) // never more than the burst
	if d := l.Allow(ctx, "user:amina", rate); d.Remaining != 2 {
		t.Fatalf("bucket should cap at burst: %+v", d)
	}
}

func TestFailsOpenWhenRedisIsDown(t *testing.T) {
	l := New(redis.NewClient(&redis.Options{Addr: "127.0.0.1:1", MaxRetries: -1}), slog.New(slog.DiscardHandler))
	if d := l.Allow(context.Background(), "ip:1.2.3.4", config.Rate{Burst: 1, PerSecond: 1}); !d.Allowed {
		t.Fatal("limiter outage must not block traffic")
	}
}
