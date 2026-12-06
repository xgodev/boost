# saml — SAML 2.0 login for echo

A login method of the [login chain](..) for browsers: this server is a SAML
service provider, the user logs in at the identity provider (Entra ID, Okta,
ADFS, Keycloak, Google Workspace) and comes back with the
[browser session](..#browser-session).

## Config

Root `boost.factory.echo.plugins.saml`:

| Key | Default | |
|---|---|---|
| `.enabled` | `false` | turns the plugin on |
| `.idpMetadataUrl` | | url of the identity provider's metadata, read on the first login |
| `.entityId` | `<rootUrl>/auth/saml/metadata` | entity id of this service provider |
| `.rootUrl` | | public url of this server, e.g. `https://svc.example.com`; the ACS is `<rootUrl>/auth/saml/acs` |
| `.certificate` | | PEM certificate of this service provider, published in its metadata; optional, with `.key` |
| `.key` | | PEM private key of the certificate, to sign requests and read encrypted assertions; optional, with `.certificate` |
| `.emailAttribute` | | assertion attribute (Name or FriendlyName) holding the email; empty reads the NameID |
| `.allowedDomains` | `[]` | email domains allowed to log in; empty allows any |

It needs the session `.key` too. Env vars:

```bash
BOOST_FACTORY_ECHO_PLUGINS_SAML_ENABLED=true
BOOST_FACTORY_ECHO_PLUGINS_SAML_IDP__METADATA__URL=https://login.microsoftonline.com/<tenant>/federationmetadata/2007-06/federationmetadata.xml?appid=<app>
BOOST_FACTORY_ECHO_PLUGINS_SAML_ROOT__URL=https://svc.example.com
BOOST_FACTORY_ECHO_PLUGINS_SAML_EMAIL__ATTRIBUTE=http://schemas.xmlsoap.org/ws/2005/05/identity/claims/emailaddress
BOOST_FACTORY_ECHO_PLUGINS_SESSION_KEY=<32 bytes or more>
```

Enabled without `.idpMetadataUrl` or `.rootUrl`, with either not a url, with only one of
`.certificate` and `.key`, a PEM that does not parse, or without the session
key, `Register` fails and the server does not boot. The identity provider is
not called at boot: its metadata is read on the first login.

## Routes

| Route | |
|---|---|
| `GET /auth/saml?next=/path` | sends the browser to the identity provider (HTTP-Redirect binding) |
| `POST /auth/saml/acs` | public; reads the assertion (HTTP-POST binding), sets the session and answers `303` to `next` |
| `GET /auth/saml/metadata` | public; this service provider's metadata (`application/samlmetadata+xml`), to register it at the identity provider |

`next` travels in the RelayState, signed and valid for 10 minutes. It is
longer than the 80 bytes the SAML binding spec suggests; the identity
providers listed above relay it whole.

`GET /auth/methods` lists it as `{"name":"saml","url":"/auth/saml"}`.

## Behavior

- `400`: the ACS request is not a form.
- `401`: an expired or tampered RelayState, or an assertion that does not
  verify (signature, audience, time, destination).
- `403`: no email, or a domain not in `.allowedDomains`.
- `503`: the metadata cannot be read, or the identity provider has no
  HTTP-Redirect single sign-on.
- Accepted → identity `{Method: saml, Subject: <NameID, or the email>, Email: <email>}`.

## Wiring

`@Server(type=rest, plugins=[..., errorHandler, saml])`, or `saml.Register`
to the echo factory. `NewSAML()`, `NewSAMLWithConfigPath(path)` and
`NewSAMLWithOptions(o)`.
