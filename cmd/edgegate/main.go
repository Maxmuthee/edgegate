// Command edgegate is an API gateway for the orderflow services.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Maxmuthee/edgegate/internal/auth"
	"github.com/Maxmuthee/edgegate/internal/cache"
	"github.com/Maxmuthee/edgegate/internal/config"
	"github.com/Maxmuthee/edgegate/internal/gateway"
	"github.com/Maxmuthee/edgegate/internal/metrics"
	"github.com/Maxmuthee/edgegate/internal/proxy"
	"github.com/Maxmuthee/edgegate/internal/ratelimit"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/redis/go-redis/v9"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	cfg, err := config.Load()
	if err != nil {
		log.Error("bad config", "err", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	verifier, err := auth.NewJWKSVerifier(ctx, cfg.JWKSURL, cfg.JWTIssuer)
	if err != nil {
		log.Error("jwks", "err", err)
		os.Exit(1)
	}
	rdb := redis.NewClient(&redis.Options{Addr: cfg.RedisAddr, DialTimeout: time.Second,
		ReadTimeout: 200 * time.Millisecond, WriteTimeout: 200 * time.Millisecond})
	defer rdb.Close()

	var store *cache.Store
	if cfg.CacheEnabled {
		store = cache.NewStore(rdb, cfg.CacheTTL)
	}
	m := metrics.New()
	gw := gateway.New(gateway.Options{
		Routes:    proxy.Table(cfg.AuthURL, cfg.OrderURL, cfg.PaymentURL, cfg.ReceiptURL),
		Verifier:  verifier,
		Limiter:   ratelimit.New(rdb, log),
		UserRate:  cfg.UserRate,
		AnonRate:  cfg.AnonRate,
		LoginRate: cfg.LoginRate,
		Cache:     store,
		Collapse:  cfg.Collapse,
		Metrics:   m,
		Log:       log,
	})
	srv := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           gw,
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	go func() {
		log.Info("edgegate listening", "addr", cfg.ListenAddr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("server failed", "err", err)
			os.Exit(1)
		}
	}()

	// metrics on their own port, so they are never exposed through the public listener
	go func() {
		mux := http.NewServeMux()
		mux.Handle("/metrics", promhttp.HandlerFor(m.Registry, promhttp.HandlerOpts{}))
		log.Info("metrics listening", "addr", cfg.MetricsAddr)
		if err := http.ListenAndServe(cfg.MetricsAddr, mux); err != nil {
			log.Error("metrics server failed", "err", err)
		}
	}()

	<-ctx.Done()
	// stop taking new connections, let in-flight requests finish for up to 10 s
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdown); err != nil {
		log.Error("shutdown", "err", err)
	}
	log.Info("edgegate stopped")
}
