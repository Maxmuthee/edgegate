// Package ratelimit is a token bucket stored in Redis.
//
// Each client has a bucket holding up to Burst tokens that refills at PerSecond.
// A request takes one token; an empty bucket means 429. The check runs as one Lua
// script, so read-refill-take is atomic and every gateway replica sees the same count.
package ratelimit

import (
	"context"
	"log/slog"
	"math"
	"strconv"
	"time"

	"github.com/Maxmuthee/edgegate/internal/config"
	"github.com/redis/go-redis/v9"
)

// The script uses Redis's own clock (TIME), so replicas with skewed clocks still agree.
const tokenBucket = `
local burst = tonumber(ARGV[1])
local rate  = tonumber(ARGV[2])
local t     = redis.call('TIME')
local now   = tonumber(t[1]) * 1000 + math.floor(tonumber(t[2]) / 1000)

local b      = redis.call('HMGET', KEYS[1], 'tokens', 'ts')
local tokens = tonumber(b[1])
local ts     = tonumber(b[2])
if tokens == nil then
  tokens = burst
  ts = now
end

tokens = math.min(burst, tokens + math.max(0, now - ts) / 1000 * rate)

local allowed = 0
local retry_ms = 0
if tokens >= 1 then
  tokens = tokens - 1
  allowed = 1
else
  retry_ms = math.ceil((1 - tokens) / rate * 1000)
end

redis.call('HSET', KEYS[1], 'tokens', tostring(tokens), 'ts', now)
-- an idle bucket refills completely in burst/rate seconds; after that it can be forgotten
redis.call('PEXPIRE', KEYS[1], math.ceil(burst / rate * 1000) + 1000)
return {allowed, math.floor(tokens), retry_ms}
`

type Decision struct {
	Allowed    bool
	Limit      int
	Remaining  int
	RetryAfter time.Duration
}

type Limiter struct {
	rdb    redis.Scripter
	script *redis.Script
	log    *slog.Logger
}

func New(rdb redis.Scripter, log *slog.Logger) *Limiter {
	return &Limiter{rdb: rdb, script: redis.NewScript(tokenBucket), log: log}
}

// Allow takes a token from key's bucket. If Redis is down it fails open: the request
// goes through and is logged, because a rate limiter outage should not become an API outage.
func (l *Limiter) Allow(ctx context.Context, key string, rate config.Rate) Decision {
	res, err := l.script.Run(ctx, l.rdb, []string{"rl:" + key}, rate.Burst,
		strconv.FormatFloat(rate.PerSecond, 'f', -1, 64)).Int64Slice()
	if err != nil || len(res) != 3 {
		l.log.Warn("rate limiter unavailable, allowing request", "key", key, "err", err)
		return Decision{Allowed: true, Limit: rate.Burst, Remaining: -1}
	}
	return Decision{
		Allowed:    res[0] == 1,
		Limit:      rate.Burst,
		Remaining:  int(res[1]),
		RetryAfter: time.Duration(res[2]) * time.Millisecond,
	}
}

// RetryAfterSeconds rounds up, because Retry-After is whole seconds and 0 would invite an instant retry.
func (d Decision) RetryAfterSeconds() int {
	return int(math.Max(1, math.Ceil(d.RetryAfter.Seconds())))
}
