# auth — login in any form for echo

One login chain per echo server. Each login method is a plugin that adds
itself to the chain; one middleware asks each method in turn who the caller
is:

- the first method that finds **its** credentials in the request decides:
  it accepts them, and the caller goes into the context as an
  [`identity.Identity`](../../../../../../../model/identity), or refuses them,
  and the request gets `401`;
- a request with no credentials of any method gets `401`
  (`missing credentials`; with one method only, that method's message);
- the public paths (the `skipPaths` of the methods and their login routes)
  need no login.

| Plugin | Credentials | Browser login |
|---|---|---|
| [`jwt`](../../contrib/golang-jwt/jwt/v5) | `Authorization: Bearer <JWT>` checked against a JWKS | no |
| [`apikey`](apikey) | a key in a header, one per calling system | no |
| [`header`](header) | the user's email in a header a trusted proxy sets (IAP, oauth2-proxy) | no |
| [`password`](password) | email and password of local users: HTTP Basic, or a form | the form |
| [`oidc`](oidc) | OpenID Connect (Google, Entra ID, Okta, Keycloak…) | yes |
| [`saml`](saml) | a SAML 2.0 identity provider | yes |

Each is off until its `.enabled=true`; any mix of them can be on at once.
They all leave the same identity:

```go
import "github.com/xgodev/boost/model/identity"

func (h *Handler) Me(c echo.Context) error {
	id, ok := identity.FromContext(c.Request().Context())
	if !ok {
		return errors.Unauthorizedf("no caller") // a public path, or no login method on
	}
	// id.Subject, id.Email, id.Name, id.Method (jwt, apikey, header,
	// password, oidc, saml), id.Client (the API key acting for a user)
	...
}
```

A test fakes a caller with `identity.NewContext(ctx, identity.Identity{...})`.

## Browser session

An interactive method (`oidc`, `saml`, the `password` form) ends the login
with a signed session cookie: the next requests of the browser, and its
WebSocket handshakes, are logged in by it. The cookie is HMAC-SHA256 signed
with `.key`, `HttpOnly`, `SameSite=Lax`, and carries the identity (no raw
claims) and its expiry; a cookie tampered with or expired is ignored, so the
request goes on to the other methods.

With an interactive method on, the server also serves:

| Route | |
|---|---|
| `GET /auth/methods` | public: the interactive methods for a login page, `{"methods":[{"name":"oidc","url":"/auth/oidc"},{"name":"password","url":"/auth/password","form":true}]}` |
| `GET /auth/me` | the identity of the caller (`401` when not logged in) |
| `GET` or `POST /auth/logout` | public: clears the cookie; `GET` redirects (`303`) to `.redirect`, `POST` answers `204` |

A login link takes `?next=/path` (the form, a `next` field): after the login
the browser goes there, or to `.redirect` when `next` is not a path of this
server (`//evil.test` and absolute urls are refused, so a login never sends
the browser to another site).

### Config

Root `boost.factory.echo.plugins.session`:

| Key | Default | |
|---|---|---|
| `.name` | `boost_session` | name of the session cookie; the login flows use `<name>_<method>` for their state |
| `.key` | | secret that signs the cookie, 32 bytes or more; required when an interactive method is on (the server does not boot without it) |
| `.maxAge` | `12h` | how long a session lasts after the login |
| `.secure` | `true` | send the cookie over HTTPS only; `false` only for local development over http |
| `.redirect` | `/` | where the browser goes after a login or logout without `next` |

Env vars: `BOOST_FACTORY_ECHO_PLUGINS_SESSION_KEY=$(openssl rand -base64 48)`,
`BOOST_FACTORY_ECHO_PLUGINS_SESSION_MAX__AGE=8h`.

Rotating `.key` logs every browser out.

## WebSocket

[`websocket.Handle`](../../../websocket) (or `@WebSocket` of the
[builder](../../../../../../../builder#websocket-a-websocket-route-on-echo))
serves a WebSocket route behind the chain. A browser cannot read the status
of a refused handshake, so on a WebSocket route the chain lets the handshake
through marked as refused, and the route closes the socket at once with
code `4401`.

## Wiring

Builder app: list the methods in the `@Server` of the rest server, after
`errorHandler` (it renders the `401`):

```go
// @Server(type=rest, plugins=[recover, requestId, logger, errorHandler, health, jwt, apikey, oidc, password])
package rest
```

By hand: pass each `Register` to the echo factory, after `errorHandler`:

```go
srv, err := echo.NewServer(ctx, errorhandler.Register, jwt.Register, apikey.Register, oidc.Register)
```

## A method of your own

```go
auth.Add(ctx, server, auth.Method{
	Name: "mtls",
	// nil, nil: the request carries none of this method's credentials;
	// an error: it carries them and they are refused (the 401 sent).
	Authenticate: func(c echo.Context) (*identity.Identity, error) { ... },
	Missing:      "missing client certificate",
	SkipPaths:    []string{"/health"},
})
```

A browser login uses `auth.AddLogin` with `Login: "/auth/<name>"`: it
returns a `*auth.Handle` with `Login(c, id, next)` (sets the cookie and
redirects), `SetState`/`TakeState` (a signed, single-use state cookie for the
round trip to a provider), `Seal`/`Open` (a signed value, such as a SAML
RelayState), `Next` and `Public`.

`auth.NewVerifier` checks a JWT against a JWKS (RS256 and ES256 only,
`iss`, `aud`, `exp` required, unknown `kid` refreshes the keys), as `jwt`,
`header` and `oidc` do.
