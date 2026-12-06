// Package rest holds what the rest server of app api is built with besides
// its handlers: recover from panics, a request id per call, a log line per
// call, boost errors as HTTP statuses (NotFound 404, Conflict 409), GET
// /health with the checkers the clients register, GET /metrics and, once
// boost.factory.echo.plugins.jwt.enabled is true, a Bearer token signed by a
// key of the JWKS on every other route. Each plugin has its own enabled key
// under boost.factory.echo.plugins. Its OpenAPI spec is served by the docs
// server (internal/pkg/server/docs), on a port of its own.
//
// @Server(type=rest, plugins=[recover, requestId, logger, errorHandler, health, prometheus, jwt])
package rest
