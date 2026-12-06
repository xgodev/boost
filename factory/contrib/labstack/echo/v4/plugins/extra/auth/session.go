package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	e "github.com/labstack/echo/v4"
	"github.com/xgodev/boost/model/errors"
	"github.com/xgodev/boost/model/identity"
	"github.com/xgodev/boost/wrapper/log"
)

// minKeyLen is the shortest session key accepted: 256 bits for HMAC-SHA256.
const minKeyLen = 32

// sessionPurpose signs the session cookie; a state cookie of a login flow is
// signed for its own purpose, so one never passes for the other.
const sessionPurpose = "session"

// session signs and reads the browser session cookie.
type session struct {
	options *SessionOptions
	key     []byte
	now     func() time.Time
}

func newSession(o *SessionOptions) (*session, error) {
	if len(o.Key) < minKeyLen {
		return nil, errors.NotValidf("an interactive login needs %s with %d bytes or more", sessionRoot+sessionKey, minKeyLen)
	}
	if o.MaxAge <= 0 {
		return nil, errors.NotValidf("%s must be positive", sessionRoot+sessionMaxAge)
	}
	return &session{options: o, key: []byte(o.Key), now: time.Now}, nil
}

// envelope is what a signed cookie carries: the value and its expiry.
type envelope struct {
	Exp   int64           `json:"e"`
	Value json.RawMessage `json:"v"`
}

func (s *session) mac(purpose, body string) []byte {
	m := hmac.New(sha256.New, s.key)
	m.Write([]byte(purpose))
	m.Write([]byte{0})
	m.Write([]byte(body))
	return m.Sum(nil)
}

// seal signs v for purpose, valid for ttl.
func (s *session) seal(purpose string, v any, ttl time.Duration) (string, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	env, _ := json.Marshal(envelope{Exp: s.now().Add(ttl).Unix(), Value: raw}) // intentional: an envelope of valid JSON always marshals
	body := base64.RawURLEncoding.EncodeToString(env)
	return body + "." + base64.RawURLEncoding.EncodeToString(s.mac(purpose, body)), nil
}

// open checks the signature and the expiry of a sealed value and reads it into v.
func (s *session) open(purpose, sealed string, v any) error {
	body, sig, ok := strings.Cut(sealed, ".")
	if !ok {
		return errors.Unauthorizedf("malformed")
	}
	got, err := base64.RawURLEncoding.DecodeString(sig)
	if err != nil || !hmac.Equal(got, s.mac(purpose, body)) {
		return errors.Unauthorizedf("bad signature")
	}
	raw, _ := base64.RawURLEncoding.DecodeString(body) // intentional: the signature covers body, so it is the base64 seal wrote
	var env envelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return errors.Unauthorizedf("malformed")
	}
	if s.now().Unix() >= env.Exp {
		return errors.Unauthorizedf("expired")
	}
	if err := json.Unmarshal(env.Value, v); err != nil {
		return errors.Unauthorizedf("malformed")
	}
	return nil
}

func (s *session) cookie(name, value, path string, maxAge time.Duration, sameSite http.SameSite) *http.Cookie {
	return &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     path,
		MaxAge:   int(maxAge.Seconds()),
		Expires:  s.now().Add(maxAge),
		HttpOnly: true,
		Secure:   s.options.Secure,
		SameSite: sameSite,
	}
}

func (s *session) clear(c e.Context, name, path string) {
	c.SetCookie(&http.Cookie{Name: name, Value: "", Path: path, MaxAge: -1, Expires: time.Unix(0, 0), HttpOnly: true, Secure: s.options.Secure, SameSite: http.SameSiteLaxMode})
}

// authenticate is the session's method of the chain. A cookie that is
// absent, tampered with or expired is no credential: the request goes on
// to the other methods.
func (s *session) authenticate(c e.Context) (*identity.Identity, error) {
	ck, err := c.Cookie(s.options.Name)
	if err != nil {
		return nil, nil
	}
	var id identity.Identity
	if err := s.open(sessionPurpose, ck.Value, &id); err != nil {
		log.FromContext(c.Request().Context()).Debugf("session cookie ignored: %v", err)
		return nil, nil
	}
	return &id, nil
}

func (s *session) logout(c e.Context) error {
	s.clear(c, s.options.Name, "/")
	if c.Request().Method == http.MethodGet {
		return c.Redirect(http.StatusSeeOther, s.options.Redirect)
	}
	return c.NoContent(http.StatusNoContent)
}

// Login ends an interactive login: the session cookie for id goes on the
// response and the browser is sent to next, a path of this server, or to
// the session's redirect when next is not one.
func (h *Handle) Login(c e.Context, id identity.Identity, next string) error {
	s := h.chain.session
	id.Claims = nil
	value, _ := s.seal(sessionPurpose, id, s.options.MaxAge) // intentional: an Identity without claims always marshals
	c.SetCookie(s.cookie(s.options.Name, value, "/", s.options.MaxAge, http.SameSiteLaxMode))
	log.FromContext(c.Request().Context()).Infof("%s logged in with %s", id.Subject, id.Method)
	return c.Redirect(http.StatusSeeOther, h.Next(next))
}

// Next returns next when it is a path of this server, the session's
// redirect otherwise: a login never sends the browser to another site.
func (h *Handle) Next(next string) string {
	if strings.HasPrefix(next, "/") && !strings.HasPrefix(next, "//") && !strings.HasPrefix(next, "/\\") {
		return next
	}
	return h.chain.session.options.Redirect
}

// Seal signs v for purpose, valid for ttl: the state a login flow carries
// through the identity provider (in a cookie or a relay state).
func (h *Handle) Seal(purpose string, v any, ttl time.Duration) (string, error) {
	return h.chain.session.seal(purpose, v, ttl)
}

// Open reads into v a value Seal signed for purpose, failing when it was
// tampered with or expired.
func (h *Handle) Open(purpose, sealed string, v any) error {
	return h.chain.session.open(purpose, sealed, v)
}

// SetState puts v in the cookie purpose, signed and valid for ttl, sent back
// on the requests under path only.
func (h *Handle) SetState(c e.Context, purpose, path string, v any, ttl time.Duration) error {
	s := h.chain.session
	value, err := s.seal(purpose, v, ttl)
	if err != nil {
		return err
	}
	c.SetCookie(s.cookie(s.options.Name+"_"+purpose, value, path, ttl, http.SameSiteLaxMode))
	return nil
}

// TakeState reads into v the cookie SetState put for purpose and clears it:
// a state is used once.
func (h *Handle) TakeState(c e.Context, purpose, path string, v any) error {
	s := h.chain.session
	name := s.options.Name + "_" + purpose
	ck, err := c.Cookie(name)
	if err != nil {
		return errors.Unauthorizedf("no %s state", purpose)
	}
	s.clear(c, name, path)
	return s.open(purpose, ck.Value, v)
}
