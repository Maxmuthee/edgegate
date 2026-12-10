package auth

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func TestVerifyWithKeysFromJWKS(t *testing.T) {
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	// the same JWKS shape auth-service serves at /.well-known/jwks.json
	jwks := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{
			"kty": "RSA", "kid": "k1", "alg": "RS256", "use": "sig",
			"n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
			"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes()),
		}}})
	}))
	defer jwks.Close()

	v, err := NewJWKSVerifier(context.Background(), jwks.URL, "orderflow-auth")
	if err != nil {
		t.Fatal(err)
	}
	good := Sign(t, key, "k1", jwt.MapClaims{"iss": "orderflow-auth", "sub": "u1", "roles": []string{"ADMIN"},
		"exp": time.Now().Add(time.Minute).Unix()})
	c, err := v.Verify("Bearer " + good)
	if err != nil || c.Subject != "u1" || !c.IsAdmin() {
		t.Fatalf("valid token rejected: %v %+v", err, c)
	}

	other, _ := rsa.GenerateKey(rand.Reader, 2048)
	bad := map[string]string{
		"expired":      Sign(t, key, "k1", jwt.MapClaims{"iss": "orderflow-auth", "sub": "u1", "exp": time.Now().Add(-time.Hour).Unix()}),
		"wrong issuer": Sign(t, key, "k1", jwt.MapClaims{"iss": "evil", "sub": "u1", "exp": time.Now().Add(time.Minute).Unix()}),
		"no expiry":    Sign(t, key, "k1", jwt.MapClaims{"iss": "orderflow-auth", "sub": "u1"}),
		"forged":       Sign(t, other, "k1", jwt.MapClaims{"iss": "orderflow-auth", "sub": "u1", "exp": time.Now().Add(time.Minute).Unix()}),
		"alg none":     unsigned(t),
	}
	for name, tok := range bad {
		if _, err := v.Verify("Bearer " + tok); err == nil {
			t.Errorf("%s: accepted, want rejected", name)
		}
	}
	if _, err := v.Verify(""); err != ErrNoToken {
		t.Errorf("missing header: got %v", err)
	}
}

// Sign makes an RS256 token for tests.
func Sign(t *testing.T, key *rsa.PrivateKey, kid string, claims jwt.MapClaims) string {
	t.Helper()
	tok := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	tok.Header["kid"] = kid
	s, err := tok.SignedString(key)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func unsigned(t *testing.T) string {
	tok := jwt.NewWithClaims(jwt.SigningMethodNone, jwt.MapClaims{"iss": "orderflow-auth", "sub": "u1",
		"exp": time.Now().Add(time.Minute).Unix()})
	s, err := tok.SignedString(jwt.UnsafeAllowNoneSignatureType)
	if err != nil {
		t.Fatal(err)
	}
	return s
}
