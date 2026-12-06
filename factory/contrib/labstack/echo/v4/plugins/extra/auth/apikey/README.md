# apikey — API key login for echo

A login method of the [login chain](..): a calling system sends its key in a
header. Each system has its own key, so the log and the identity say which
one called. Only the SHA-256 of each key is in config: the key itself is
handed to the system and never stored by the service.

## Config

Root `boost.factory.echo.plugins.apikey`:

| Key | Default | |
|---|---|---|
| `.enabled` | `false` | turns the plugin on |
| `.header` | `X-Api-Key` | request header carrying the key |
| `.keys` | `[]` | accepted keys as `<name>:<sha256 of the key in hex>`, one per calling system; at least one when enabled |
| `.actAsHeader` | | request header naming the user the system acts for; empty turns it off |
| `.skipPaths` | `["/health", "/ready", "/live"]` | request paths that need no login |

An entry of `.keys`, for the key `s3cr3t` of the system `billing`:

```bash
echo "billing:$(printf %s 's3cr3t' | shasum -a 256 | cut -d' ' -f1)"
```

(`apikey.Hash("billing", "s3cr3t")` in Go.) Env var:
`BOOST_FACTORY_ECHO_PLUGINS_APIKEY_KEYS=billing:<hash>,crm:<hash>`.

Enabled without `.header` or keys, or with an entry that is not
`<name>:<64 hex digits>`, `Register` fails and the server does not boot.

## Behavior

- No key header → the request is asked of the other methods.
- A key whose SHA-256 matches an entry (compared in constant time against
  every entry) → identity `{Method: apikey, Client: <name>, Subject: <name>}`.
- With `.actAsHeader` set and sent, `Subject` is the user it names (and
  `Email` too when it has an `@`): the system acts for that user, and
  `Client` still says which system it is.
- Any other key → `401 invalid api key`.

## Wiring

`@Server(type=rest, plugins=[..., errorHandler, apikey])`, or
`apikey.Register` to the echo factory. `NewAPIKey()`,
`NewAPIKeyWithConfigPath(path)` and `NewAPIKeyWithOptions(o)` build it from
the default root, another config path, or options in code.
