package auth

import (
	"context"
	"net/http"
	"time"

	"github.com/MicahParks/keyfunc/v3"
	jwtgo "github.com/golang-jwt/jwt/v5"
	"github.com/xgodev/boost/model/errors"
	"github.com/xgodev/boost/wrapper/log"
)

// algorithms are the only signing methods a Verifier accepts: asymmetric,
// so the service holds no secret able to mint a token.
var algorithms = []string{"RS256", "ES256"}

// jwksTimeout bounds every request to a JWKS.
const jwksTimeout = 10 * time.Second

// VerifierOptions say which tokens a Verifier accepts.
type VerifierOptions struct {
	// JwksURL is where the public keys come from.
	JwksURL string
	// Issuer is the iss every token must carry.
	Issuer string
	// Audience is the aud every token must carry.
	Audience string
	// Leeway is the clock skew tolerated on exp, nbf and iat.
	Leeway time.Duration
}

// Verifier checks a JWT against the keys of a JWKS: the bearer token of the
// jwt plugin, the assertion of a proxy (header plugin), the ID token of an
// OIDC login.
type Verifier struct {
	keys   func(context.Context) jwtgo.Keyfunc
	parser *jwtgo.Parser
}

// NewVerifier reads the JWKS in the background until ctx ends. A JWKS not
// reachable now is not an error: it is read again on the first unknown kid,
// which is also how a rotated key is found (at most once every 5 minutes;
// inside that window an unknown kid is refused without waiting).
func NewVerifier(ctx context.Context, o VerifierOptions) (*Verifier, error) {
	kf, err := keyfunc.NewDefaultOverrideCtx(ctx, []string{o.JwksURL}, keyfunc.Override{
		Client:      &http.Client{Timeout: jwksTimeout},
		HTTPTimeout: jwksTimeout,
		// An unknown kid never holds a request waiting for the refresh rate
		// limiter: it is refused while the limiter is closed.
		RateLimitWaitMax: time.Millisecond,
		RefreshErrorHandlerFunc: func(u string) func(context.Context, error) {
			return func(ctx context.Context, err error) {
				log.FromContext(ctx).Errorf("failed to refresh the JWKS %s: %v", u, err)
			}
		},
	})
	if err != nil {
		return nil, errors.Wrap(err, errors.Internalf("could not read the JWKS %s", o.JwksURL))
	}
	return newVerifier(kf.KeyfuncCtx, o), nil
}

func newVerifier(keys func(context.Context) jwtgo.Keyfunc, o VerifierOptions) *Verifier {
	return &Verifier{
		keys: keys,
		parser: jwtgo.NewParser(
			jwtgo.WithValidMethods(algorithms),
			jwtgo.WithIssuer(o.Issuer),
			jwtgo.WithAudience(o.Audience),
			jwtgo.WithLeeway(o.Leeway),
			jwtgo.WithExpirationRequired(),
		),
	}
}

// Verify returns the claims of raw when its signature, issuer, audience and
// expiry are valid.
func (v *Verifier) Verify(ctx context.Context, raw string) (map[string]any, error) {
	claims := jwtgo.MapClaims{}
	if _, err := v.parser.ParseWithClaims(raw, claims, v.keys(ctx)); err != nil {
		return nil, err
	}
	return claims, nil
}

// Claim returns the string claim name, "" when claims have none or it is not
// a string.
func Claim(claims map[string]any, name string) string {
	s, _ := claims[name].(string) // intentional: a missing or non-string claim reads as empty
	return s
}
