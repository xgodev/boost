// Package docs holds the docs server of app api: it has no route of its
// own and serves the OpenAPI spec of the rest server, /swagger/doc.json and
// the UI at /swagger/index.html, on its own port (api.server.docs.port), so
// the port of the API exposes no doc.
//
// @Server(type=rest, name=docs, plugins=[recover, logger, swagger], docs=rest)
package docs
