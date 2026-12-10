package gateway

import (
	"crypto/rand"
	"crypto/rsa"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/Maxmuthee/edgegate/internal/auth"
	"github.com/Maxmuthee/edgegate/internal/auth/authtest"
	"github.com/Maxmuthee/edgegate/internal/proxy"
	"github.com/golang-jwt/jwt/v5"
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
	gw := httptest.NewServer(New(proxy.Table(down, o, down), testVerifier(), slog.New(slog.DiscardHandler)))
	defer gw.Close()

	body, status := get(t, gw.URL+"/api/products?page=2", "")
	if status != 200 || body != "orders saw /api/products?page=2 from 127.0.0.1" {
		t.Fatalf("got %d %q", status, body)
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
	gw := httptest.NewServer(New(proxy.Table(o, o, o), testVerifier(), slog.New(slog.DiscardHandler)))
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
