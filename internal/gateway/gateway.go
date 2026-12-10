// Package gateway wires routing, auth, rate limiting, caching and metrics into one http.Handler.
package gateway

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"strconv"
	"strings"
	"time"

	"github.com/Maxmuthee/edgegate/internal/auth"
	"github.com/Maxmuthee/edgegate/internal/cache"
	"github.com/Maxmuthee/edgegate/internal/config"
	"github.com/Maxmuthee/edgegate/internal/metrics"
	"github.com/Maxmuthee/edgegate/internal/proxy"
	"github.com/Maxmuthee/edgegate/internal/ratelimit"
	"golang.org/x/sync/singleflight"
)

type Options struct {
	Routes   []proxy.Route
	Verifier *auth.Verifier
	// Limiter may be nil to turn rate limiting off.
	Limiter   *ratelimit.Limiter
	UserRate  config.Rate
	AnonRate  config.Rate
	LoginRate config.Rate
	// Cache may be nil to turn response caching off.
	Cache *cache.Store
	// Collapse shares one upstream call between identical concurrent GETs on cacheable routes.
	Collapse bool
	// Metrics may be nil in tests.
	Metrics *metrics.Metrics
	Log     *slog.Logger
}

type Gateway struct {
	Options
	proxies map[string]*httputil.ReverseProxy
	flight  singleflight.Group
}

func New(opts Options) *Gateway {
	if opts.Metrics == nil {
		opts.Metrics = metrics.New()
	}
	g := &Gateway{Options: opts, proxies: map[string]*httputil.ReverseProxy{}}
	transport := proxy.NewTransport()
	for _, r := range opts.Routes {
		g.proxies[r.Name] = proxy.ReverseProxy(r.Upstream, transport, g.upstreamError)
	}
	return g
}

func (g *Gateway) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/healthz" {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
		return
	}
	start := time.Now()
	sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
	route := proxy.Match(g.Routes, r.URL.Path)
	name := "none"
	if route != nil {
		name = route.Name
		g.serve(sw, r, route)
	} else {
		Problem(sw, http.StatusNotFound, "No route for "+r.URL.Path)
	}
	g.Metrics.Requests.WithLabelValues(name, r.Method, strconv.Itoa(sw.status)).Inc()
	g.Metrics.Duration.WithLabelValues(name).Observe(time.Since(start).Seconds())
}

func (g *Gateway) serve(w http.ResponseWriter, r *http.Request, route *proxy.Route) {
	claims, err := g.Verifier.Verify(r.Header.Get("Authorization"))
	switch {
	case err == nil:
		r = r.WithContext(auth.WithClaims(r.Context(), claims))
	case !route.Public:
		w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token"`)
		Problem(w, http.StatusUnauthorized, "A valid access token is required")
		return
	}
	// a cheap early 403: the service checks the role again, the gateway just saves it the trip
	if strings.HasPrefix(route.Prefix, "/api/admin/") && !claims.IsAdmin() {
		Problem(w, http.StatusForbidden, "Admin role required")
		return
	}

	if g.Limiter != nil {
		key, rate := g.bucketFor(r, route, claims)
		d := g.Limiter.Allow(r.Context(), key, rate)
		w.Header().Set("RateLimit-Limit", strconv.Itoa(d.Limit))
		if d.Remaining >= 0 {
			w.Header().Set("RateLimit-Remaining", strconv.Itoa(d.Remaining))
		}
		if !d.Allowed {
			g.Metrics.Limited.WithLabelValues(strings.SplitN(key, ":", 2)[0]).Inc()
			w.Header().Set("Retry-After", strconv.Itoa(d.RetryAfterSeconds()))
			Problem(w, http.StatusTooManyRequests, "Rate limit exceeded; retry after "+
				strconv.Itoa(d.RetryAfterSeconds())+" s")
			return
		}
	}

	if route.Cacheable && r.Method == http.MethodGet && (g.Cache != nil || g.Collapse) {
		g.serveCacheable(w, r, route)
		return
	}
	g.Metrics.Upstream.WithLabelValues(route.Name).Inc()
	g.proxies[route.Name].ServeHTTP(w, r)
}

// statusWriter remembers the status code for the metrics.
type statusWriter struct {
	http.ResponseWriter
	status int
}

func (s *statusWriter) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

// Flush lets streamed responses through the wrapper.
func (s *statusWriter) Flush() {
	if f, ok := s.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// bucketFor picks whose bucket a request draws from. Login is limited per IP whoever is
// asking, signed-in callers per user id (a shared office IP is not one user), everyone
// else per IP.
func (g *Gateway) bucketFor(r *http.Request, route *proxy.Route, claims *auth.Claims) (string, config.Rate) {
	switch {
	case route.Login && r.Method == http.MethodPost:
		return "login:" + clientIP(r), g.LoginRate
	case claims != nil:
		return "user:" + claims.Subject, g.UserRate
	default:
		return "ip:" + clientIP(r), g.AnonRate
	}
}

// clientIP is the TCP peer: edgegate is the edge, so X-Forwarded-For from clients is not trusted.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func (g *Gateway) upstreamError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, http.ErrAbortHandler) || r.Context().Err() != nil {
		return // client went away
	}
	g.Log.Warn("upstream error", "path", r.URL.Path, "err", err)
	Problem(w, http.StatusBadGateway, "The service behind this route is not responding")
}

// Problem writes an RFC 9457 problem+json body, the same error shape orderflow uses.
func Problem(w http.ResponseWriter, status int, detail string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"type": "about:blank", "title": http.StatusText(status), "status": status, "detail": detail,
	})
}
