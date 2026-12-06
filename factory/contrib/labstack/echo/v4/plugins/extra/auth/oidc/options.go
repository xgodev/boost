package oidc

import (
	"time"

	"github.com/xgodev/boost/wrapper/config"
)

// Options oidc plugin for echo server options.
type Options struct {
	Enabled        bool
	Issuer         string
	ClientId       string
	ClientSecret   string
	RedirectUrl    string
	Scopes         []string
	Leeway         time.Duration
	AllowedDomains []string
}

// NewOptions returns options from config file or environment vars.
func NewOptions() (*Options, error) {
	return config.NewOptionsWithPath[Options](root)
}

// NewOptionsWithPath unmarshals a given key path into options and returns it.
func NewOptionsWithPath(path string) (*Options, error) {
	return config.NewOptionsWithPath[Options](root, path)
}
