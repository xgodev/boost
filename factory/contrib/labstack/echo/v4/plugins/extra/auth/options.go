package auth

import (
	"time"

	"github.com/xgodev/boost/wrapper/config"
)

// SessionOptions are the options of the browser session.
type SessionOptions struct {
	Name     string
	Key      string
	MaxAge   time.Duration
	Secure   bool
	Redirect string
}

// NewSessionOptions returns the session options from config.
func NewSessionOptions() (*SessionOptions, error) {
	return config.NewOptionsWithPath[SessionOptions](sessionRoot)
}
