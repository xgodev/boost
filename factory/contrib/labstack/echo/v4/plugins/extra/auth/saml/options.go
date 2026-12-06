package saml

import "github.com/xgodev/boost/wrapper/config"

// Options saml plugin for echo server options.
type Options struct {
	Enabled        bool
	IdpMetadataUrl string
	EntityId       string
	RootUrl        string
	Certificate    string
	Key            string
	EmailAttribute string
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
