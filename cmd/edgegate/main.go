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
	"github.com/Maxmuthee/edgegate/internal/config"
	"github.com/Maxmuthee/edgegate/internal/gateway"
	"github.com/Maxmuthee/edgegate/internal/proxy"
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
	gw := gateway.New(proxy.Table(cfg.AuthURL, cfg.OrderURL, cfg.PaymentURL), verifier, log)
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

	<-ctx.Done()
	// stop taking new connections, let in-flight requests finish for up to 10 s
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdown); err != nil {
		log.Error("shutdown", "err", err)
	}
	log.Info("edgegate stopped")
}
