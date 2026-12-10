// Package config reads gateway settings from environment variables.
package config

import (
	"fmt"
	"net/url"
	"os"
	"strconv"
	"time"
)

type Config struct {
	ListenAddr  string
	MetricsAddr string

	AuthURL    *url.URL
	OrderURL   *url.URL
	PaymentURL *url.URL
	ReceiptURL *url.URL

	RedisAddr string

	JWKSURL   string
	JWTIssuer string

	// Token bucket for signed-in users (per user id) and anonymous clients (per IP).
	UserRate  Rate
	AnonRate  Rate
	LoginRate Rate

	CacheTTL     time.Duration
	CacheEnabled bool
	Collapse     bool
}

// Rate is a token bucket: Burst tokens at most, refilled at PerSecond.
type Rate struct {
	Burst     int
	PerSecond float64
}

func Load() (Config, error) {
	var c Config
	var err error
	c.ListenAddr = env("LISTEN_ADDR", ":8080")
	c.MetricsAddr = env("METRICS_ADDR", ":9091")
	if c.AuthURL, err = parseURL("AUTH_URL", "http://localhost:8081"); err != nil {
		return c, err
	}
	if c.OrderURL, err = parseURL("ORDER_URL", "http://localhost:8082"); err != nil {
		return c, err
	}
	if c.PaymentURL, err = parseURL("PAYMENT_URL", "http://localhost:8083"); err != nil {
		return c, err
	}
	if c.ReceiptURL, err = parseURL("RECEIPT_URL", "http://localhost:8084"); err != nil {
		return c, err
	}
	c.RedisAddr = env("REDIS_ADDR", "localhost:6379")
	c.JWKSURL = env("JWKS_URL", c.AuthURL.String()+"/.well-known/jwks.json")
	c.JWTIssuer = env("JWT_ISSUER", "orderflow-auth")
	c.UserRate = Rate{Burst: envInt("USER_BURST", 60), PerSecond: envFloat("USER_PER_SECOND", 20)}
	c.AnonRate = Rate{Burst: envInt("ANON_BURST", 30), PerSecond: envFloat("ANON_PER_SECOND", 10)}
	c.LoginRate = Rate{Burst: envInt("LOGIN_BURST", 5), PerSecond: envFloat("LOGIN_PER_SECOND", 0.2)}
	c.CacheTTL = envDuration("CACHE_TTL", 10*time.Second)
	c.CacheEnabled = envBool("CACHE_ENABLED", true)
	c.Collapse = envBool("COLLAPSE_ENABLED", true)
	return c, nil
}

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func parseURL(key, def string) (*url.URL, error) {
	u, err := url.Parse(env(key, def))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return nil, fmt.Errorf("%s: invalid URL %q", key, env(key, def))
	}
	return u, nil
}

func envInt(key string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(key)); err == nil {
		return v
	}
	return def
}

func envFloat(key string, def float64) float64 {
	if v, err := strconv.ParseFloat(os.Getenv(key), 64); err == nil {
		return v
	}
	return def
}

func envBool(key string, def bool) bool {
	if v, err := strconv.ParseBool(os.Getenv(key)); err == nil {
		return v
	}
	return def
}

func envDuration(key string, def time.Duration) time.Duration {
	if v, err := time.ParseDuration(os.Getenv(key)); err == nil {
		return v
	}
	return def
}
