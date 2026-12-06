// Package apikey is the api key login method of the echo login chain
// (plugins/extra/auth): a calling system sends its key in a header, and the
// service keeps only the SHA-256 of each key.
package apikey

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"strings"

	e "github.com/labstack/echo/v4"
	"github.com/xgodev/boost/factory/contrib/labstack/echo/v4"
	"github.com/xgodev/boost/factory/contrib/labstack/echo/v4/plugins/extra/auth"
	"github.com/xgodev/boost/model/errors"
	"github.com/xgodev/boost/model/identity"
	"github.com/xgodev/boost/wrapper/log"
)

// method is the name of the api key login method.
const method = "apikey"

// Register registers a new apikey plugin for echo server.
func Register(ctx context.Context, server *echo.Server) error {
	h, err := NewAPIKey()
	if err != nil {
		return err
	}
	return h.Register(ctx, server)
}

// APIKey represents the api key login plugin for echo server.
type APIKey struct {
	options *Options
}

// NewAPIKeyWithOptions returns a new apikey plugin with options.
func NewAPIKeyWithOptions(options *Options) *APIKey {
	return &APIKey{options: options}
}

// NewAPIKeyWithConfigPath returns a new apikey plugin with options from config path.
func NewAPIKeyWithConfigPath(path string) (*APIKey, error) {
	o, err := NewOptionsWithPath(path)
	if err != nil {
		return nil, err
	}
	return NewAPIKeyWithOptions(o), nil
}

// NewAPIKey returns a new apikey plugin with default options.
func NewAPIKey() (*APIKey, error) {
	o, err := NewOptions()
	if err != nil {
		return nil, err
	}
	return NewAPIKeyWithOptions(o), nil
}

// key is an accepted key: its name and the SHA-256 of its value.
type key struct {
	name string
	hash []byte
}

// Register adds the api key method to the login chain of server.
func (a *APIKey) Register(ctx context.Context, server *echo.Server) error {
	if !a.options.Enabled {
		return nil
	}
	if a.options.Header == "" {
		return errors.NotValidf("apikey plugin needs %s", root+header)
	}
	if len(a.options.Keys) == 0 {
		return errors.NotValidf("apikey plugin needs at least one key in %s", root+keys)
	}
	accepted := make([]key, 0, len(a.options.Keys))
	for i, entry := range a.options.Keys {
		name, hexHash, _ := strings.Cut(entry, ":")
		hash, err := hex.DecodeString(hexHash)
		if name == "" || err != nil || len(hash) != sha256.Size {
			return errors.NotValidf("apikey plugin: entry %d of %s must be <name>:<sha256 in hex>", i, root+keys)
		}
		accepted = append(accepted, key{name: name, hash: hash})
	}

	auth.Add(ctx, server, auth.Method{
		Name:         method,
		Authenticate: a.authenticate(accepted),
		Missing:      "missing api key",
		SkipPaths:    a.options.SkipPaths,
	})
	log.FromContext(ctx).Debugf("apikey login enabled with %d keys", len(accepted))
	return nil
}

// authenticate compares the SHA-256 of the presented key with every
// accepted hash in constant time, so the time taken says nothing about
// which key came close.
func (a *APIKey) authenticate(accepted []key) func(e.Context) (*identity.Identity, error) {
	return func(c e.Context) (*identity.Identity, error) {
		presented := c.Request().Header.Get(a.options.Header)
		if presented == "" {
			return nil, nil
		}
		sum := sha256.Sum256([]byte(presented))
		var found string
		for _, k := range accepted {
			if subtle.ConstantTimeCompare(sum[:], k.hash) == 1 {
				found = k.name
			}
		}
		if found == "" {
			return nil, errors.Unauthorizedf("invalid api key")
		}

		id := &identity.Identity{Subject: found, Method: method, Client: found}
		if a.options.ActAsHeader != "" {
			if user := c.Request().Header.Get(a.options.ActAsHeader); user != "" {
				id.Subject = user
				if strings.Contains(user, "@") {
					id.Email = user
				}
			}
		}
		return id, nil
	}
}

// Hash returns the entry of .keys for the key value of the system name: the
// value is handed to the system, only the entry goes into config.
func Hash(name, value string) string {
	sum := sha256.Sum256([]byte(value))
	return name + ":" + hex.EncodeToString(sum[:])
}
