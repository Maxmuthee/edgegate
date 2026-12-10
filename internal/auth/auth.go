// Package auth checks orderflow access tokens at the edge, so requests with a missing,
// forged or expired token are turned away before they cost a backend anything.
package auth

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/MicahParks/keyfunc/v3"
	"github.com/golang-jwt/jwt/v5"
)

// Claims are the fields auth-service puts in its tokens.
type Claims struct {
	Email string   `json:"email"`
	Roles []string `json:"roles"`
	jwt.RegisteredClaims
}

func (c *Claims) IsAdmin() bool { return c != nil && slices.Contains(c.Roles, "ADMIN") }

type Verifier struct {
	keys   jwt.Keyfunc
	issuer string
}

// NewJWKSVerifier fetches auth-service's public keys and refreshes them in the background.
// A token signed with a key id it has not seen triggers a refetch, so key rotation needs no restart.
func NewJWKSVerifier(ctx context.Context, jwksURL, issuer string) (*Verifier, error) {
	k, err := keyfunc.NewDefaultCtx(ctx, []string{jwksURL})
	if err != nil {
		return nil, err
	}
	return &Verifier{keys: k.Keyfunc, issuer: issuer}, nil
}

// NewVerifier is for tests and for setups with a fixed key.
func NewVerifier(keys jwt.Keyfunc, issuer string) *Verifier {
	return &Verifier{keys: keys, issuer: issuer}
}

var ErrNoToken = errors.New("no bearer token")

// Verify checks signature (RS256 only, so "alg: none" and HMAC tricks fail), issuer and expiry.
func (v *Verifier) Verify(authorization string) (*Claims, error) {
	raw, ok := strings.CutPrefix(authorization, "Bearer ")
	if !ok || raw == "" {
		return nil, ErrNoToken
	}
	claims := &Claims{}
	_, err := jwt.ParseWithClaims(raw, claims, v.keys,
		jwt.WithValidMethods([]string{"RS256"}),
		jwt.WithIssuer(v.issuer),
		jwt.WithExpirationRequired(),
		jwt.WithLeeway(30*time.Second))
	if err != nil {
		return nil, err
	}
	return claims, nil
}

type ctxKey struct{}

func WithClaims(ctx context.Context, c *Claims) context.Context {
	return context.WithValue(ctx, ctxKey{}, c)
}

// FromContext returns the caller's claims, or nil for an anonymous request.
func FromContext(ctx context.Context) *Claims {
	c, _ := ctx.Value(ctxKey{}).(*Claims)
	return c
}
