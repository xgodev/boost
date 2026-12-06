// Package identity is the caller of a request, as the login method that
// accepted it left it in the context. It carries no transport type: a
// handler, a service or a domain function reads it from the context alone.
package identity

import "context"

// Identity is who made the request.
type Identity struct {
	// Subject is the stable id of the caller: the sub of a token, the
	// NameID of a SAML assertion, the email of a local user, the name of
	// an API key (or the user it acts for).
	Subject string `json:"subject"`
	// Email is the caller's email, "" when the method gives none.
	Email string `json:"email,omitempty"`
	// Name is the caller's display name, "" when the method gives none.
	Name string `json:"name,omitempty"`
	// Method is the login method that accepted the request: jwt, apikey,
	// header, password, oidc or saml.
	Method string `json:"method"`
	// Client is the system that called on behalf of Subject (the name of an
	// API key), "" when the caller is the person itself.
	Client string `json:"client,omitempty"`
	// Claims are the raw claims or attributes the method read, nil when it
	// has none. A browser session keeps none: they exist on the login
	// request only.
	Claims map[string]any `json:"-"`
}

type key struct{}

// NewContext returns a copy of ctx carrying id; a test uses it to fake a
// caller.
func NewContext(ctx context.Context, id Identity) context.Context {
	return context.WithValue(ctx, key{}, id)
}

// FromContext returns the identity of the request whose context is ctx, and
// false when no login method accepted it (a public path, or login off).
func FromContext(ctx context.Context) (Identity, bool) {
	id, ok := ctx.Value(key{}).(Identity)
	return id, ok
}
