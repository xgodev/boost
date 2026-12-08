# header — login by a trusted proxy's header for echo

A login method of the [login chain](..) for a service behind a proxy that
already logged the user in (Google IAP, oauth2-proxy, an API gateway) and
passes the user's email in a header. A header anyone can set is no login,
so the plugin refuses to start without a proof that the request came
through the proxy: a shared secret, a JWT the proxy signs, or both.

## Config

Root `boost.factory.echo.plugins.header`:

| Key | Default | |
|---|---|---|
| `.enabled` | `false` | turns the plugin on |
| `.header` | `X-Forwarded-Email` | request header with the user's email |
| `.secretHeader` | `X-Proxy-Secret` | request header with the secret shared with the proxy |
| `.secret` | | the shared secret; empty turns the check off |
| `.jwtHeader` | | request header with the JWT the proxy signs (`X-Goog-Iap-Jwt-Assertion` for IAP); empty turns the check off |
| `.jwksUrl` | | JWKS with the proxy's public keys; required with `.jwtHeader` |
| `.issuer` | | `iss` of the proxy's JWT; required with `.jwtHeader` |
| `.audience` | | `aud` of the proxy's JWT; required with `.jwtHeader` |
| `.leeway` | `30s` | clock skew tolerated on `exp`, `nbf` and `iat` |
| `.skipPaths` | `["/health", "/ready", "/live"]` | request paths that need no login |

Enabled without `.secret` and without `.jwtHeader`, or with
`.jwtHeader` and no `.jwksUrl`, `.issuer` or `.audience`, `Register`
fails and the server does not boot.

Google IAP:

```yaml
boost.factory.echo.plugins.header:
  enabled: true
  header: X-Goog-Authenticated-User-Email
  jwtHeader: X-Goog-Iap-Jwt-Assertion
  jwksUrl: https://www.gstatic.com/iap/verify/public_key-jwk
  issuer: https://cloud.google.com/iap
  audience: /projects/<number>/global/backendServices/<id>
```

## Behavior

- No email header → the request is asked of the other methods.
- A value with a prefix (`accounts.google.com:ana@corp.test`) keeps what
  follows the last colon.
- With `.secret`, the secret header must match (constant time).
- With `.jwtHeader`, its JWT (with or without `Bearer `) must verify
  (RS256/ES256, `iss`, `aud`, `exp`), and its `email` claim, when it
  has one, must be the header's email.
- Accepted → identity `{Method: header, Email: <email>, Subject: <sub of
  the JWT, or the email>, Name: <name claim>}`. Refused →
  `401 untrusted proxy`.

## Wiring

`@Server(type=rest, plugins=[..., errorHandler, header])`, or
`header.Register` to the echo factory. `NewHeader()`,
`NewHeaderWithConfigPath(path)` and `NewHeaderWithOptions(o)`.
