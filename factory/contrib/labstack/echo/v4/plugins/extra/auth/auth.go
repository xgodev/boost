// Package auth is the login chain of an echo server: every login method
// plugin (jwt, apikey, header, password, oidc, saml) adds itself to the
// chain of its server, and one middleware asks each method in turn who the
// caller is. The first method that finds its credentials in the request
// decides: it accepts them, and the identity goes into the context
// (model/identity), or refuses them, and the request gets 401. A request
// that carries no credentials of any method gets 401 too, except on the
// public paths (the skipPaths of the methods and their login routes).
//
// An interactive method (oidc, saml, the password form) logs a browser in:
// the login ends with a signed session cookie that authenticates the next
// requests and the WebSocket handshake, /auth/logout clears it and
// /auth/methods lists the interactive methods for a login page.
package auth

import (
	"context"
	"sync"

	e "github.com/labstack/echo/v4"
	"github.com/xgodev/boost/factory/contrib/labstack/echo/v4"
	"github.com/xgodev/boost/model/errors"
	"github.com/xgodev/boost/model/identity"
	"github.com/xgodev/boost/wrapper/log"
)

// Method is a login method of the chain.
type Method struct {
	// Name is the method's name, as Identity.Method and /auth/methods give it.
	Name string
	// Authenticate reads the method's credentials from the request: nil,
	// nil when the request carries none of them, an error (the 401 sent)
	// when it carries them and they are refused. Nil for a method that
	// only logs a browser in: the session reads the requests after it.
	Authenticate func(c e.Context) (*identity.Identity, error)
	// Missing is the 401 message when the method is the only one of the
	// chain and the request carries no credentials.
	Missing string
	// SkipPaths are request paths served without login.
	SkipPaths []string
	// Login is the path that starts the method's browser login, "" for a
	// method that does not log a browser in. Setting it turns the browser
	// session on.
	Login string
	// Form is set when Login takes a posted form (email and password)
	// instead of redirecting to an identity provider.
	Form bool
}

// methodsPath, logoutPath and mePath are the routes of the browser session.
const (
	methodsPath = "/auth/methods"
	logoutPath  = "/auth/logout"
	mePath      = "/auth/me"
)

const missingCredentials = "missing credentials"

// chain is the login chain of one server.
type chain struct {
	mu        sync.RWMutex
	methods   []Method
	logins    []Method
	public    map[string]struct{}
	websocket map[string]struct{}
	session   *session
	installed bool
}

var chains sync.Map // *echo.Server -> *chain

func chainOf(server *echo.Server) *chain {
	c, _ := chains.LoadOrStore(server, &chain{public: map[string]struct{}{}, websocket: map[string]struct{}{}})
	return c.(*chain)
}

// Handle is what Use gives a method: the browser session of its server.
type Handle struct {
	chain *chain
}

// Add adds m, a method that does not log a browser in (its Login is
// ignored), to the login chain of server, installing the chain's middleware
// on the first call.
func Add(ctx context.Context, server *echo.Server, m Method) {
	m.Login = ""
	_, _ = AddLogin(ctx, server, m) // intentional: without a Login there is no session to fail
}

// AddLogin adds m to the login chain of server, installing the chain's
// middleware on the first call. A method with a Login turns the browser
// session on, read from the session config: without a valid session key
// AddLogin fails and the server does not boot.
func AddLogin(ctx context.Context, server *echo.Server, m Method) (*Handle, error) {
	ch := chainOf(server)
	ch.mu.Lock()
	defer ch.mu.Unlock()

	if m.Login != "" && ch.session == nil {
		o, err := NewSessionOptions()
		if err != nil {
			return nil, err
		}
		s, err := newSession(o)
		if err != nil {
			return nil, err
		}
		ch.session = s
		ch.methods = append(ch.methods, Method{Name: "session", Authenticate: s.authenticate, Missing: "not logged in"})
		ch.public[methodsPath] = struct{}{}
		ch.public[logoutPath] = struct{}{}
		server.GET(methodsPath, ch.methodsHandler)
		server.Match([]string{e.GET, e.POST}, logoutPath, s.logout)
		server.GET(mePath, me)
	}
	if !ch.installed {
		server.Use(ch.middleware)
		ch.installed = true
	}
	if m.Authenticate != nil {
		ch.methods = append(ch.methods, m)
	}
	if m.Login != "" {
		ch.logins = append(ch.logins, m)
		ch.public[m.Login] = struct{}{}
	}
	for _, p := range m.SkipPaths {
		ch.public[p] = struct{}{}
	}

	log.FromContext(ctx).Debugf("login method %s added to the echo login chain", m.Name)
	return &Handle{chain: ch}, nil
}

// Public serves paths without login: the routes a method adds itself (an
// identity provider's callback, a metadata document).
func (h *Handle) Public(paths ...string) {
	h.chain.mu.Lock()
	defer h.chain.mu.Unlock()
	for _, p := range paths {
		h.chain.public[p] = struct{}{}
	}
}

// WebSocketRoute marks path, a route template of server, as a WebSocket
// route: a handshake no method accepts reaches the route's handler marked
// as refused (Refused), so it can close the socket with 4401 instead of
// answering a 401 the browser cannot read.
func WebSocketRoute(server *echo.Server, path string) {
	ch := chainOf(server)
	ch.mu.Lock()
	defer ch.mu.Unlock()
	ch.websocket[path] = struct{}{}
}

type refusedKey struct{}

// Refused reports whether the login chain refused the WebSocket handshake
// whose context is ctx.
func Refused(ctx context.Context) bool {
	_, ok := ctx.Value(refusedKey{}).(struct{})
	return ok
}

func (ch *chain) middleware(next e.HandlerFunc) e.HandlerFunc {
	return func(c e.Context) error {
		req := c.Request()
		ch.mu.RLock()
		_, public := ch.public[req.URL.Path]
		_, websocket := ch.websocket[c.Path()]
		methods := ch.methods
		ch.mu.RUnlock()

		if public {
			return next(c)
		}

		refuse := func(err error) error {
			log.FromContext(req.Context()).Debugf("login refused on %s: %v", req.URL.Path, err)
			if websocket {
				req := c.Request()
				c.SetRequest(req.WithContext(context.WithValue(req.Context(), refusedKey{}, struct{}{})))
				return next(c)
			}
			return err
		}

		for _, m := range methods {
			id, err := m.Authenticate(c)
			if err != nil {
				return refuse(err)
			}
			if id != nil {
				id.Method = orDefault(id.Method, m.Name)
				req = c.Request() // the method may have put its own values in the context
				c.SetRequest(req.WithContext(identity.NewContext(req.Context(), *id)))
				return next(c)
			}
		}

		missing := missingCredentials
		if len(methods) == 1 {
			missing = methods[0].Missing
		}
		return refuse(errors.Unauthorizedf("%s", missing))
	}
}

// login is an interactive method as /auth/methods lists it.
type login struct {
	Name string `json:"name"`
	URL  string `json:"url"`
	Form bool   `json:"form,omitempty"`
}

func (ch *chain) methodsHandler(c e.Context) error {
	ch.mu.RLock()
	defer ch.mu.RUnlock()
	out := struct {
		Methods []login `json:"methods"`
	}{Methods: []login{}}
	for _, m := range ch.logins {
		out.Methods = append(out.Methods, login{Name: m.Name, URL: m.Login, Form: m.Form})
	}
	return c.JSON(200, out)
}

// me answers the caller of the request, for a page to know who is logged in.
func me(c e.Context) error {
	id, ok := identity.FromContext(c.Request().Context())
	if !ok {
		return errors.Unauthorizedf("not logged in")
	}
	return c.JSON(200, id)
}

func orDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}
