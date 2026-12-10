// Package gateway wires routing, auth, rate limiting, caching and metrics into one http.Handler.
package gateway

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httputil"
	"strings"

	"github.com/Maxmuthee/edgegate/internal/auth"
	"github.com/Maxmuthee/edgegate/internal/proxy"
)

type Gateway struct {
	routes   []proxy.Route
	proxies  map[string]*httputil.ReverseProxy
	verifier *auth.Verifier
	log      *slog.Logger
}

func New(routes []proxy.Route, verifier *auth.Verifier, log *slog.Logger) *Gateway {
	g := &Gateway{routes: routes, proxies: map[string]*httputil.ReverseProxy{}, verifier: verifier, log: log}
	transport := proxy.NewTransport()
	for _, r := range routes {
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
	route := proxy.Match(g.routes, r.URL.Path)
	if route == nil {
		Problem(w, http.StatusNotFound, "No route for "+r.URL.Path)
		return
	}

	claims, err := g.verifier.Verify(r.Header.Get("Authorization"))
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

	g.proxies[route.Name].ServeHTTP(w, r)
}

func (g *Gateway) upstreamError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, http.ErrAbortHandler) || r.Context().Err() != nil {
		return // client went away
	}
	g.log.Warn("upstream error", "path", r.URL.Path, "err", err)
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
