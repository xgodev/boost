package auth

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	jwtgo "github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestVerifier(t *testing.T) {
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	v := newVerifier(func(context.Context) jwtgo.Keyfunc {
		return func(*jwtgo.Token) (any, error) { return &k.PublicKey, nil }
	}, VerifierOptions{Issuer: "iss", Audience: "aud", Leeway: time.Second})

	sign := func(claims jwtgo.MapClaims) string {
		s, err := jwtgo.NewWithClaims(jwtgo.SigningMethodRS256, claims).SignedString(k)
		require.NoError(t, err)
		return s
	}
	exp := time.Now().Add(time.Hour).Unix()

	claims, err := v.Verify(context.Background(), sign(jwtgo.MapClaims{"iss": "iss", "aud": "aud", "exp": exp, "sub": "s", "n": 1}))
	require.NoError(t, err)
	assert.Equal(t, "s", Claim(claims, "sub"))
	assert.Equal(t, "", Claim(claims, "n"), "not a string")
	assert.Equal(t, "", Claim(claims, "none"))

	_, err = v.Verify(context.Background(), sign(jwtgo.MapClaims{"iss": "other", "aud": "aud", "exp": exp}))
	assert.Error(t, err)
}

func TestNewVerifierRefusesABadURL(t *testing.T) {
	_, err := NewVerifier(context.Background(), VerifierOptions{JwksURL: "not a url"})
	assert.Error(t, err)
}

func TestNewVerifierToleratesAJWKSDownAtBoot(t *testing.T) {
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	t.Cleanup(down.Close)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	v, err := NewVerifier(ctx, VerifierOptions{JwksURL: down.URL, Issuer: "iss", Audience: "aud"})
	require.NoError(t, err)
	_, err = v.Verify(ctx, "not.a.jwt")
	assert.Error(t, err)
}
