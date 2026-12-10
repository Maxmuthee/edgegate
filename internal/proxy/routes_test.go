package proxy

import (
	"net/url"
	"testing"
)

func TestMatchPicksTheMostSpecificRoute(t *testing.T) {
	a, _ := url.Parse("http://auth")
	o, _ := url.Parse("http://orders")
	p, _ := url.Parse("http://payments")
	r, _ := url.Parse("http://receipts")
	routes := Table(a, o, p, r)

	cases := map[string]string{
		"/api/auth/login":         "auth",
		"/api/admin/products/123": "admin-products",
		"/api/products":           "products",
		"/api/products/abc":       "products",
		"/api/orders?limit=5":     "orders",
		"/api/orders/abc/cancel":  "orders",
		"/api/payments/order/abc": "payments",
		"/.well-known/jwks.json":  "jwks",
		"/api/admin/users/x/role": "admin-users",
	}
	for path, want := range cases {
		r := Match(routes, path)
		if r == nil || r.Name != want {
			t.Errorf("%s: got %v, want %s", path, r, want)
		}
	}
	if Match(routes, "/internal/secret") != nil {
		t.Error("unknown paths must not match any route")
	}
}
