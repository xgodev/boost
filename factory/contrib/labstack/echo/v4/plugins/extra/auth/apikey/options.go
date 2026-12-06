package apikey

import (
	"github.com/xgodev/boost/wrapper/config"
)

// Options apikey plugin for echo server options.
type Options struct {
	Enabled     bool
	Header      string
	Keys        []string
	ActAsHeader string
	SkipPaths   []string
}

// NewOptions returns options from config file or environment vars.
func NewOptions() (*Options, error) {
	return config.NewOptionsWithPath[Options](root)
}

// NewOptionsWithPath unmarshals a given key path into options and returns it.
func NewOptionsWithPath(path string) (*Options, error) {
	return config.NewOptionsWithPath[Options](root, path)
}
