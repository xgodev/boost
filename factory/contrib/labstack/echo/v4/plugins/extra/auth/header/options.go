package header

import (
	"time"

	"github.com/xgodev/boost/wrapper/config"
)

// Options header plugin for echo server options.
type Options struct {
	Enabled      bool
	Header       string
	SecretHeader string
	Secret       string
	JwtHeader    string
	JwksUrl      string
	Issuer       string
	Audience     string
	Leeway       time.Duration
	SkipPaths    []string
}

// NewOptions returns options from config file or environment vars.
func NewOptions() (*Options, error) {
	return config.NewOptionsWithPath[Options](root)
}

// NewOptionsWithPath unmarshals a given key path into options and returns it.
func NewOptionsWithPath(path string) (*Options, error) {
	return config.NewOptionsWithPath[Options](root, path)
}
