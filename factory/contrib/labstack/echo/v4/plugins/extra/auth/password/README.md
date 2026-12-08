# password — email and password login for echo

A login method of the [login chain](..) for local users, with no identity
provider: an API or a script sends HTTP Basic credentials, a browser posts
the login form and gets the [session](..#browser-session). Only an scrypt
hash of each password is in config.

## Config

Root `boost.factory.echo.plugins.password`:

| Key | Default | |
|---|---|---|
| `.enabled` | `false` | turns the plugin on |
| `.users` | `[]` | users as `<email>:<hash>` |
| `.file` | | file (a mounted secret) with one `<email>:<hash>` per line, added to `.users`; blank lines and `#` comments are skipped |
| `.basic` | `true` | accept HTTP Basic credentials |
| `.form` | `true` | serve the browser form login `POST /auth/password`; needs the session `.key` |
| `.skipPaths` | `["/health", "/ready", "/live"]` | request paths that need no login |

The hash comes from `password.Hash("the password")`:
`scrypt$32768$8$1$<salt>$<key>` (N, r, p, salt and key in base64), so a
stronger cost needs no code change.

Enabled with no user, a malformed entry, a `.file` that cannot be read,
`.basic` and `.form` both off, or the form on without a session key,
`Register` fails and the server does not boot.

## Behavior

- Emails are case-insensitive. An unknown email costs the same time as a
  wrong password (a decoy hash is checked), and both answer
  `401 invalid email or password`.
- Basic: no `Authorization: Basic` → the request is asked of the other
  methods; good credentials → identity `{Method: password, Subject: <email>, Email: <email>}`.
- Form: `POST /auth/password` (public) with the fields `email`,
  `password` and `next` → the session cookie and a `303` to `next`.
  `GET /auth/methods` lists it as `{"name":"password","url":"/auth/password","form":true}`.

```html
<form method="post" action="/auth/password">
  <input name="email" type="email"> <input name="password" type="password">
  <input name="next" type="hidden" value="/chat"> <button>Log in</button>
</form>
```

## Wiring

`@Server(type=rest, plugins=[..., errorHandler, password])`, or
`password.Register` to the echo factory. `NewPassword()`,
`NewPasswordWithConfigPath(path)` and `NewPasswordWithOptions(o)`.
