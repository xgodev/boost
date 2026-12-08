// Package authtest serves the keys and signs the tokens the tests of the
// login methods need: a JWKS on httptest and RS256 tokens signed with it.
package authtest

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	jwtgo "github.com/golang-jwt/jwt/v5"
)

// Key is an RS256 signing key published under Kid.
type Key struct {
	Kid     string
	Private *rsa.PrivateKey
}

// NewKey returns a new 2048-bit RSA key published under kid.
func NewKey(t testing.TB, kid string) Key {
	t.Helper()
	k, _ := rsa.GenerateKey(rand.Reader, 2048) // intentional: crypto/rand does not fail
	return Key{Kid: kid, Private: k}
}

func (k Key) jwk() map[string]string {
	b64 := base64.RawURLEncoding.EncodeToString
	return map[string]string{
		"kty": "RSA", "kid": k.Kid, "alg": "RS256", "use": "sig",
		"n": b64(k.Private.N.Bytes()), "e": b64(big.NewInt(int64(k.Private.E)).Bytes()),
	}
}

// Sign returns claims signed by k.
func (k Key) Sign(t testing.TB, claims map[string]any) string {
	t.Helper()
	tok := jwtgo.NewWithClaims(jwtgo.SigningMethodRS256, jwtgo.MapClaims(claims))
	tok.Header["kid"] = k.Kid
	s, _ := tok.SignedString(k.Private) // intentional: a valid RSA key always signs
	return s
}

// JWKS is a JWKS served on httptest; the keys it publishes can change.
type JWKS struct {
	*httptest.Server
	mu   sync.Mutex
	keys []Key
}

// NewJWKS serves keys until the test ends.
func NewJWKS(t testing.TB, keys ...Key) *JWKS {
	t.Helper()
	s := &JWKS{keys: keys}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		set := struct {
			Keys []map[string]string `json:"keys"`
		}{Keys: []map[string]string{}}
		for _, k := range s.keys {
			set.Keys = append(set.Keys, k.jwk())
		}
		_ = json.NewEncoder(w).Encode(set) // intentional: a test client that hung up needs no keys
	}))
	t.Cleanup(s.Close)
	return s
}

// Publish replaces the published keys (a key rotation).
func (s *JWKS) Publish(keys ...Key) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.keys = keys
}
