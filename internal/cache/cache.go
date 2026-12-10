// Package cache stores whole HTTP responses in Redis with a time-to-live.
package cache

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/redis/go-redis/v9"
)

// Entry is one stored response. It is saved as plain JSON so it can be read with redis-cli.
type Entry struct {
	Status      int       `json:"status"`
	ContentType string    `json:"contentType"`
	Body        string    `json:"body"`
	StoredAt    time.Time `json:"storedAt"`
}

type Store struct {
	rdb *redis.Client
	ttl time.Duration
}

func NewStore(rdb *redis.Client, ttl time.Duration) *Store {
	return &Store{rdb: rdb, ttl: ttl}
}

func (s *Store) TTL() time.Duration { return s.ttl }

// Get returns the entry, or nil on a miss. Redis errors also count as a miss, so a cache
// outage only makes the gateway slower, never broken.
func (s *Store) Get(ctx context.Context, key string) *Entry {
	raw, err := s.rdb.Get(ctx, "cache:"+key).Bytes()
	if err != nil {
		return nil
	}
	var e Entry
	if json.Unmarshal(raw, &e) != nil {
		return nil
	}
	return &e
}

func (s *Store) Set(ctx context.Context, key string, e *Entry) error {
	raw, err := json.Marshal(e)
	if err != nil {
		return err
	}
	if err := s.rdb.Set(ctx, "cache:"+key, raw, s.ttl).Err(); err != nil && !errors.Is(err, context.Canceled) {
		return err
	}
	return nil
}
