// Package proxy decides which orderflow service a request goes to and forwards it.
package proxy

import (
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"time"
)

// Route maps a path prefix to an upstream service and says how the gateway treats it.
type Route struct {
	Name     string
	Prefix   string
	Upstream *url.URL
	// Public routes need no token.
	Public bool
	// Cacheable GET responses are stored in Redis and shared between callers.
	Cacheable bool
	// Login routes get the strict per-IP limit that slows password guessing.
	Login bool
}

// Table returns the routes for orderflow, longest prefixes first so the most specific one wins.
func Table(auth, orders, payments, receipts *url.URL) []Route {
	return []Route{
		{Name: "auth", Prefix: "/api/auth/", Upstream: auth, Public: true, Login: true},
		{Name: "jwks", Prefix: "/.well-known/", Upstream: auth, Public: true},
		{Name: "admin-users", Prefix: "/api/admin/users", Upstream: auth},
		{Name: "users", Prefix: "/api/users/", Upstream: auth},
		{Name: "admin-products", Prefix: "/api/admin/products", Upstream: orders},
		{Name: "admin-orders", Prefix: "/api/admin/orders", Upstream: orders},
		{Name: "products", Prefix: "/api/products", Upstream: orders, Public: true, Cacheable: true},
		{Name: "orders", Prefix: "/api/orders", Upstream: orders},
		{Name: "payments", Prefix: "/api/payments/", Upstream: payments},
		{Name: "notifications", Prefix: "/api/notifications", Upstream: payments},
		{Name: "receipts", Prefix: "/api/receipts", Upstream: receipts},
	}
}

// Match finds the route for a path, or nil when nothing matches.
func Match(routes []Route, path string) *Route {
	for i := range routes {
		if strings.HasPrefix(path, routes[i].Prefix) {
			return &routes[i]
		}
	}
	return nil
}

// NewTransport keeps a pool of warm connections to each upstream, so most requests skip
// the TCP handshake.
func NewTransport() *http.Transport {
	return &http.Transport{
		Proxy:                 nil,
		MaxIdleConns:          512,
		MaxIdleConnsPerHost:   128,
		IdleConnTimeout:       90 * time.Second,
		ResponseHeaderTimeout: 15 * time.Second,
		ForceAttemptHTTP2:     false,
	}
}

// ReverseProxy forwards to target and sets X-Forwarded-For, so upstream rate limits see
// the real client IP rather than the gateway's. The gateway is the edge, so whatever
// X-Forwarded-For the client sent is replaced, not appended to: otherwise a client could
// put a made-up IP first in the chain and dodge per-IP limits behind the gateway.
func ReverseProxy(target *url.URL, transport http.RoundTripper, onError func(http.ResponseWriter, *http.Request, error)) *httputil.ReverseProxy {
	return &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(target)
			r.SetXForwarded()
			if ip, _, err := net.SplitHostPort(r.In.RemoteAddr); err == nil {
				r.Out.Header.Set("X-Forwarded-For", ip)
			}
			r.Out.Host = target.Host
		},
		Transport:    transport,
		ErrorHandler: onError,
	}
}
