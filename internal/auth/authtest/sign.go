// Package authtest makes signed tokens for tests.
package authtest

import (
	"crypto/rsa"
	"testing"

	"github.com/golang-jwt/jwt/v5"
)

// Sign makes an RS256 token with the given key id.
func Sign(tb testing.TB, key *rsa.PrivateKey, kid string, claims jwt.MapClaims) string {
	tb.Helper()
	tok := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	tok.Header["kid"] = kid
	s, err := tok.SignedString(key)
	if err != nil {
		tb.Fatal(err)
	}
	return s
}
