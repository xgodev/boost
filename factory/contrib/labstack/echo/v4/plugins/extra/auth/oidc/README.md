# oidc — OpenID Connect login for echo

A login method of the [login chain](..) for browsers: the user logs in at
an OpenID Connect provider (Google, Microsoft Entra ID, Okta, Keycloak,
Auth0) and comes back with the [browser session](..#browser-session). The
flow is the authorization code flow with PKCE (S256), a state and a nonce.

## Config

Root `boost.factory.echo.plugins.oidc`:

| Key | Default | |
|---|---|---|
| `.enabled` | `false` | turns the plugin on |
| `.issuer` | | issuer url of the provider; its `/.well-known/openid-configuration` is read on the first login |
| `.clientId` | | client id registered at the provider |
| `.clientSecret` | | client secret; empty for a public client (PKCE only) |
| `.redirectUrl` | | public url of this server's `/auth/oidc/callback`, as registered at the provider; its path must be `/auth/oidc/callback` |
| `.scopes` | `["openid", "email", "profile"]` | scopes asked of the provider |
| `.leeway` | `30s` | clock skew tolerated on `exp`, `nbf` and `iat` of the ID token |
| `.allowedDomains` | `[]` | email domains allowed to log in; empty allows any |

It needs the session `.key` too. Env vars:

```bash
BOOST_FACTORY_ECHO_PLUGINS_OIDC_ENABLED=true
BOOST_FACTORY_ECHO_PLUGINS_OIDC_ISSUER=https://accounts.google.com
BOOST_FACTORY_ECHO_PLUGINS_OIDC_CLIENT__ID=<client id>
BOOST_FACTORY_ECHO_PLUGINS_OIDC_CLIENT__SECRET=<client secret>
BOOST_FACTORY_ECHO_PLUGINS_OIDC_REDIRECT__URL=https://svc.example.com/auth/oidc/callback
BOOST_FACTORY_ECHO_PLUGINS_OIDC_ALLOWED__DOMAINS=corp.test
BOOST_FACTORY_ECHO_PLUGINS_SESSION_KEY=<32 bytes or more>
```

Enabled without `.issuer`, `.clientId` or `.redirectUrl`, with a redirect
whose path is not `/auth/oidc/callback`, or without the session key,
`Register` fails and the server does not boot. The provider is not called at
boot: discovery runs on the first login, and while it fails a login answers
`503`.

## Routes

| Route | |
|---|---|
| `GET /auth/oidc?next=/path` | sends the browser to the provider (`302`); PKCE verifier, state and nonce go in a signed cookie valid for 10 minutes |
| `GET /auth/oidc/callback` | public; checks state, exchanges the code, verifies the ID token and its nonce, then sets the session and answers `303` to `next` |

`GET /auth/methods` lists it as `{"name":"oidc","url":"/auth/oidc"}`.

## Behavior

- `401`: no state cookie or an expired one, a state used twice or that does
  not match, an error from the provider, a failed code exchange, an ID
  token that does not verify (signature, `iss`, `aud`, `exp`), a nonce that
  does not match.
- `403`: no email in the token, `email_verified` false, or a domain not in
  `.allowedDomains`.
- Accepted → identity `{Method: oidc, Subject: <sub>, Email: <email>, Name: <name>}`.

## Wiring

`@Server(type=rest, plugins=[..., errorHandler, oidc])`, or `oidc.Register`
to the echo factory. `NewOIDC()`, `NewOIDCWithConfigPath(path)` and
`NewOIDCWithOptions(o)`.
