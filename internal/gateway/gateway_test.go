package gateway

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/Maxmuthee/edgegate/internal/proxy"
)

func TestForwardsToTheRightServiceAndHandlesFailures(t *testing.T) {
	orders := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "orders saw "+r.URL.RequestURI()+" from "+r.Header.Get("X-Forwarded-For"))
	}))
	defer orders.Close()
	down, _ := url.Parse("http://127.0.0.1:1") // nothing listens here
	o, _ := url.Parse(orders.URL)
	gw := httptest.NewServer(New(proxy.Table(down, o, down), slog.New(slog.DiscardHandler)))
	defer gw.Close()

	body, status := get(t, gw.URL+"/api/products?page=2")
	if status != 200 || body != "orders saw /api/products?page=2 from 127.0.0.1" {
		t.Fatalf("got %d %q", status, body)
	}
	if _, status = get(t, gw.URL+"/api/auth/login"); status != http.StatusBadGateway {
		t.Fatalf("dead upstream: got %d, want 502", status)
	}
	if _, status = get(t, gw.URL+"/nope"); status != http.StatusNotFound {
		t.Fatalf("unknown route: got %d, want 404", status)
	}
}

func get(t *testing.T, u string) (string, int) {
	t.Helper()
	res, err := http.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return string(b), res.StatusCode
}
