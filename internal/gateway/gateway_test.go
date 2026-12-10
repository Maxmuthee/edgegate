package gateway

import (
	"crypto/rand"
	"crypto/rsa"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Maxmuthee/edgegate/internal/auth"
	"github.com/Maxmuthee/edgegate/internal/auth/authtest"
	"github.com/Maxmuthee/edgegate/internal/cache"
	"github.com/Maxmuthee/edgegate/internal/config"
	"github.com/Maxmuthee/edgegate/internal/metrics"
	"github.com/Maxmuthee/edgegate/internal/proxy"
	"github.com/Maxmuthee/edgegate/internal/ratelimit"
	"github.com/alicebob/miniredis/v2"
	"github.com/golang-jwt/jwt/v5"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/redis/go-redis/v9"
)

var key, _ = rsa.GenerateKey(rand.Reader, 2048)

func testVerifier() *auth.Verifier {
	return auth.NewVerifier(func(*jwt.Token) (any, error) { return &key.PublicKey, nil }, "orderflow-auth")
}

func token(t *testing.T, sub string, roles ...string) string {
	return authtest.Sign(t, key, "k1", jwt.MapClaims{"iss": "orderflow-auth", "sub": sub, "roles": roles,
		"exp": time.Now().Add(time.Minute).Unix()})
}

func TestForwardsToTheRightServiceAndHandlesFailures(t *testing.T) {
	orders := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "orders saw "+r.URL.RequestURI()+" from "+r.Header.Get("X-Forwarded-For"))
	}))
	defer orders.Close()
	down, _ := url.Parse("http://127.0.0.1:1") // nothing listens here
	o, _ := url.Parse(orders.URL)
	gw := httptest.NewServer(New(Options{Routes: proxy.Table(down, o, down, down), Verifier: testVerifier(), Log: slog.New(slog.DiscardHandler)}))
	defer gw.Close()

	body, status := get(t, gw.URL+"/api/products?page=2", "")
	if status != 200 || body != "orders saw /api/products?page=2 from 127.0.0.1" {
		t.Fatalf("got %d %q", status, body)
	}
	// a client cannot claim to be someone else
	req, _ := http.NewRequest(http.MethodGet, gw.URL+"/api/products", nil)
	req.Header.Set("X-Forwarded-For", "6.6.6.6")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	spoofed, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if string(spoofed) != "orders saw /api/products from 127.0.0.1" {
		t.Fatalf("spoofed X-Forwarded-For leaked upstream: %q", spoofed)
	}
	if _, status = get(t, gw.URL+"/api/auth/login", ""); status != http.StatusBadGateway {
		t.Fatalf("dead upstream: got %d, want 502", status)
	}
	if _, status = get(t, gw.URL+"/nope", ""); status != http.StatusNotFound {
		t.Fatalf("unknown route: got %d, want 404", status)
	}
}

func TestTokensAreCheckedAtTheEdge(t *testing.T) {
	hits := 0
	orders := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits++ }))
	defer orders.Close()
	o, _ := url.Parse(orders.URL)
	gw := httptest.NewServer(New(Options{Routes: proxy.Table(o, o, o, o), Verifier: testVerifier(), Log: slog.New(slog.DiscardHandler)}))
	defer gw.Close()

	cases := []struct {
		path, token string
		want        int
	}{
		{"/api/orders", "", 401},
		{"/api/orders", "Bearer not-a-jwt", 401},
		{"/api/orders", "Bearer " + token(t, "amina", "CUSTOMER"), 200},
		{"/api/admin/orders", "Bearer " + token(t, "amina", "CUSTOMER"), 403},
		{"/api/admin/orders", "Bearer " + token(t, "root", "ADMIN"), 200},
		{"/api/products", "", 200}, // public
	}
	for _, c := range cases {
		if _, got := get(t, gw.URL+c.path, c.token); got != c.want {
			t.Errorf("%s with %.20q: got %d, want %d", c.path, c.token, got, c.want)
		}
	}
	if hits != 3 {
		t.Errorf("rejected requests reached the backend: %d hits, want 3", hits)
	}
}

func TestRateLimitsPickTheRightBucket(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer backend.Close()
	b, _ := url.Parse(backend.URL)
	mr := miniredis.RunT(t)
	gw := httptest.NewServer(New(Options{
		Routes: proxy.Table(b, b, b, b), Verifier: testVerifier(), Log: slog.New(slog.DiscardHandler),
		Limiter:   ratelimit.New(redis.NewClient(&redis.Options{Addr: mr.Addr()}), slog.New(slog.DiscardHandler)),
		UserRate:  config.Rate{Burst: 3, PerSecond: 0.001},
		AnonRate:  config.Rate{Burst: 2, PerSecond: 0.001},
		LoginRate: config.Rate{Burst: 1, PerSecond: 0.001},
	}))
	defer gw.Close()
	amina, otieno := "Bearer "+token(t, "amina", "CUSTOMER"), "Bearer "+token(t, "otieno", "CUSTOMER")

	statuses := func(n int, path, authz string) []int {
		var out []int
		for i := 0; i < n; i++ {
			_, s := get(t, gw.URL+path, authz)
			out = append(out, s)
		}
		return out
	}
	if got := statuses(4, "/api/orders", amina); fmt.Sprint(got) != "[200 200 200 429]" {
		t.Errorf("amina: %v", got)
	}
	// Otieno shares the IP but not the bucket
	if got := statuses(1, "/api/orders", otieno); got[0] != 200 {
		t.Errorf("otieno: %v", got)
	}
	if got := statuses(3, "/api/products", ""); fmt.Sprint(got) != "[200 200 429]" {
		t.Errorf("anonymous: %v", got)
	}

	req, _ := http.NewRequest(http.MethodPost, gw.URL+"/api/auth/login", nil)
	res1, _ := http.DefaultClient.Do(req)
	req, _ = http.NewRequest(http.MethodPost, gw.URL+"/api/auth/login", nil)
	res2, _ := http.DefaultClient.Do(req)
	if res1.StatusCode != 200 || res2.StatusCode != 429 || res2.Header.Get("Retry-After") == "" {
		t.Errorf("login: %d then %d (Retry-After %q)", res1.StatusCode, res2.StatusCode, res2.Header.Get("Retry-After"))
	}
}

func TestPublicGetsAreCached(t *testing.T) {
	calls := 0
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("page") == "9" {
			w.WriteHeader(http.StatusInternalServerError)
		}
		_, _ = fmt.Fprintf(w, `{"call":%d}`, calls)
	}))
	defer backend.Close()
	b, _ := url.Parse(backend.URL)
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	gwMetrics := metrics.New()
	gw := httptest.NewServer(New(Options{Routes: proxy.Table(b, b, b, b), Verifier: testVerifier(),
		Cache: cache.NewStore(rdb, 10*time.Second), Metrics: gwMetrics, Log: slog.New(slog.DiscardHandler)}))
	defer gw.Close()

	first, h1 := getWithHeaders(t, gw.URL+"/api/products?page=0")
	second, h2 := getWithHeaders(t, gw.URL+"/api/products?page=0")
	if first != `{"call":1}` || second != first || h1.Get("X-Cache") != "MISS" || h2.Get("X-Cache") != "HIT" {
		t.Fatalf("%s %s, %s %s", first, h1.Get("X-Cache"), second, h2.Get("X-Cache"))
	}
	if h2.Get("Content-Type") != "application/json" {
		t.Errorf("content type lost: %q", h2.Get("Content-Type"))
	}
	if other, _ := getWithHeaders(t, gw.URL+"/api/products?page=1"); other != `{"call":2}` {
		t.Errorf("different query must be a different entry: %s", other)
	}
	getWithHeaders(t, gw.URL+"/api/products?page=9")
	getWithHeaders(t, gw.URL+"/api/products?page=9")
	if calls != 4 {
		t.Errorf("errors must not be cached: %d upstream calls, want 4", calls)
	}
	if got := testutil.ToFloat64(gwMetrics.Cache.WithLabelValues("hit")); got != 1 {
		t.Errorf("cache hits metric = %v, want 1", got)
	}
	// orders are private: never cached
	getWithHeaders(t, gw.URL+"/api/orders")
	if mr.Exists("cache:/api/orders") {
		t.Error("private route was cached")
	}
}

func TestConcurrentIdenticalRequestsShareOneUpstreamCall(t *testing.T) {
	for _, collapse := range []bool{false, true} {
		var calls atomic.Int32
		backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			time.Sleep(200 * time.Millisecond) // a slow catalog query
			_, _ = io.WriteString(w, "catalog")
		}))
		b, _ := url.Parse(backend.URL)
		gw := httptest.NewServer(New(Options{Routes: proxy.Table(b, b, b, b), Verifier: testVerifier(),
			Collapse: collapse, Log: slog.New(slog.DiscardHandler)}))

		var wg sync.WaitGroup
		var collapsed atomic.Int32
		for i := 0; i < 50; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				body, h := getWithHeaders(t, gw.URL+"/api/products")
				if body != "catalog" {
					t.Errorf("got %q", body)
				}
				if h.Get("X-Collapsed") == "true" {
					collapsed.Add(1)
				}
			}()
		}
		wg.Wait()
		gw.Close()
		backend.Close()

		if !collapse && calls.Load() != 50 {
			t.Errorf("without collapsing: %d upstream calls, want 50", calls.Load())
		}
		if collapse && (calls.Load() > 2 || collapsed.Load() < 48) {
			t.Errorf("with collapsing: %d upstream calls, %d collapsed responses", calls.Load(), collapsed.Load())
		}
	}
}

func getWithHeaders(t *testing.T, u string) (string, http.Header) {
	t.Helper()
	res, err := http.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return string(b), res.Header
}

func get(t *testing.T, u, authorization string) (string, int) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, u, nil)
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return string(b), res.StatusCode
}
