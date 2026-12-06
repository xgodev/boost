// Package password is the local users login method of the echo login chain
// (plugins/extra/auth): users with an email and a scrypt password hash, set
// in config or in a mounted file. APIs send HTTP Basic credentials; a
// browser posts the login form to POST /auth/password and gets the session
// cookie.
package password

import (
	"context"
	"os"
	"strings"

	e "github.com/labstack/echo/v4"
	"github.com/xgodev/boost/factory/contrib/labstack/echo/v4"
	"github.com/xgodev/boost/factory/contrib/labstack/echo/v4/plugins/extra/auth"
	"github.com/xgodev/boost/model/errors"
	"github.com/xgodev/boost/model/identity"
	"github.com/xgodev/boost/wrapper/log"
)

const (
	// method is the name of the password login method.
	method = "password"
	// loginPath takes the posted login form.
	loginPath = "/auth/password"
	// refused is the message of every refused login: it does not tell an
	// unknown email from a wrong password.
	refused = "invalid email or password"
)

// Register registers a new password plugin for echo server.
func Register(ctx context.Context, server *echo.Server) error {
	p, err := NewPassword()
	if err != nil {
		return err
	}
	return p.Register(ctx, server)
}

// Password represents the local users login plugin for echo server.
type Password struct {
	options *Options
	users   map[string]*digest
}

// NewPasswordWithOptions returns a new password plugin with options.
func NewPasswordWithOptions(options *Options) *Password {
	return &Password{options: options}
}

// NewPasswordWithConfigPath returns a new password plugin with options from config path.
func NewPasswordWithConfigPath(path string) (*Password, error) {
	o, err := NewOptionsWithPath(path)
	if err != nil {
		return nil, err
	}
	return NewPasswordWithOptions(o), nil
}

// NewPassword returns a new password plugin with default options.
func NewPassword() (*Password, error) {
	o, err := NewOptions()
	if err != nil {
		return nil, err
	}
	return NewPasswordWithOptions(o), nil
}

// Register adds the password method to the login chain of server.
func (p *Password) Register(ctx context.Context, server *echo.Server) error {
	o := p.options
	if !o.Enabled {
		return nil
	}
	if !o.Basic && !o.Form {
		return errors.NotValidf("password plugin needs %s or %s", root+basic, root+form)
	}
	entries := append([]string{}, o.Users...)
	if o.File != "" {
		raw, err := os.ReadFile(o.File)
		if err != nil {
			return errors.Wrap(err, errors.NotValidf("password plugin could not read %s", o.File))
		}
		for _, line := range strings.Split(string(raw), "\n") {
			if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
				entries = append(entries, line)
			}
		}
	}
	if len(entries) == 0 {
		return errors.NotValidf("password plugin needs %s or %s", root+users, root+file)
	}
	p.users = map[string]*digest{}
	for _, entry := range entries {
		mail, h, ok := strings.Cut(entry, ":")
		if !ok || mail == "" {
			return errors.NotValidf("password plugin user %q is not <email>:<hash>", entry)
		}
		d, err := parse(h)
		if err != nil {
			return errors.Wrap(err, errors.NotValidf("password plugin user %s", mail))
		}
		p.users[strings.ToLower(mail)] = d
	}

	m := auth.Method{Name: method, Missing: "missing basic credentials", SkipPaths: o.SkipPaths}
	if o.Basic {
		m.Authenticate = p.basic
	}
	if !o.Form {
		auth.Add(ctx, server, m)
		log.FromContext(ctx).Debugf("password login enabled for %d users", len(p.users))
		return nil
	}
	m.Login, m.Form = loginPath, true
	h, err := auth.AddLogin(ctx, server, m)
	if err != nil {
		return err
	}
	server.POST(loginPath, p.form(h))
	log.FromContext(ctx).Debugf("password login enabled for %d users, form on %s", len(p.users), loginPath)
	return nil
}

// check returns the identity of email when password is its password. An
// unknown email costs as much as a wrong password.
func (p *Password) check(email, password string) (*identity.Identity, error) {
	d, ok := p.users[strings.ToLower(email)]
	if !ok {
		decoy().matches(password)
		return nil, errors.Unauthorizedf(refused)
	}
	if !d.matches(password) {
		return nil, errors.Unauthorizedf(refused)
	}
	return &identity.Identity{Subject: email, Email: email, Method: method}, nil
}

func (p *Password) basic(c e.Context) (*identity.Identity, error) {
	email, password, ok := c.Request().BasicAuth()
	if !ok {
		return nil, nil
	}
	return p.check(email, password)
}

func (p *Password) form(h *auth.Handle) e.HandlerFunc {
	return func(c e.Context) error {
		id, err := p.check(c.FormValue("email"), c.FormValue("password"))
		if err != nil {
			log.FromContext(c.Request().Context()).Infof("password login refused for %s", c.FormValue("email"))
			return err
		}
		return h.Login(c, *id, c.FormValue("next"))
	}
}

