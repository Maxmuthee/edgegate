package gateway

import (
	"bytes"
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/Maxmuthee/edgegate/internal/cache"
	"github.com/Maxmuthee/edgegate/internal/proxy"
)

// serveCacheable answers public GETs from Redis when it can, and stores what it fetches.
// On a miss, identical requests that arrive together share one upstream call: when a
// popular entry expires, the backend sees one request instead of a stampede.
func (g *Gateway) serveCacheable(w http.ResponseWriter, r *http.Request, route *proxy.Route) {
	key := r.URL.RequestURI()
	if g.Cache != nil && r.Header.Get("Cache-Control") != "no-cache" {
		if e := g.Cache.Get(r.Context(), key); e != nil {
			g.Metrics.Cache.WithLabelValues("hit").Inc()
			writeEntry(w, e, "HIT")
			return
		}
		g.Metrics.Cache.WithLabelValues("miss").Inc()
	}
	if !g.Collapse {
		writeEntry(w, g.fetch(r, route, key), "MISS")
		return
	}
	v, _, shared := g.flight.Do(key, func() (any, error) {
		return g.fetch(r, route, key), nil
	})
	if shared {
		w.Header().Set("X-Collapsed", "true")
		g.Metrics.Collapsed.Inc()
	}
	writeEntry(w, v.(*cache.Entry), "MISS")
}

// fetch calls the upstream into a buffer and caches a 200. It runs detached from the
// caller's context, so a client hanging up mid-request does not waste the work.
func (g *Gateway) fetch(r *http.Request, route *proxy.Route, key string) *cache.Entry {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 15*time.Second)
	defer cancel()
	g.Metrics.Upstream.WithLabelValues(route.Name).Inc()
	rec := &recorder{header: http.Header{}, status: http.StatusOK}
	g.proxies[route.Name].ServeHTTP(rec, r.Clone(ctx))
	e := &cache.Entry{Status: rec.status, ContentType: rec.header.Get("Content-Type"), Body: rec.body.String(),
		StoredAt: time.Now().UTC()}
	if g.Cache != nil && cacheable(rec) {
		if err := g.Cache.Set(ctx, key, e); err != nil {
			g.Log.Warn("cache write failed", "key", key, "err", err)
		}
	}
	return e
}

func cacheable(rec *recorder) bool {
	cc := strings.ToLower(rec.header.Get("Cache-Control"))
	return rec.status == http.StatusOK && rec.body.Len() < 1<<20 &&
		!strings.Contains(cc, "no-store") && !strings.Contains(cc, "private")
}

func writeEntry(w http.ResponseWriter, e *cache.Entry, result string) {
	if e.ContentType != "" {
		w.Header().Set("Content-Type", e.ContentType)
	}
	w.Header().Set("X-Cache", result)
	w.WriteHeader(e.Status)
	_, _ = w.Write([]byte(e.Body))
}

// recorder is a ResponseWriter that keeps the response in memory.
type recorder struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (r *recorder) Header() http.Header         { return r.header }
func (r *recorder) WriteHeader(status int)      { r.status = status }
func (r *recorder) Write(b []byte) (int, error) { return r.body.Write(b) }
