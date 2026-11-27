package client

import (
	"context"

	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/rest"
)

// NewDynamicClient returns a dynamic client, which reads and writes any
// resource (custom resources included) as unstructured objects, from the
// default config path.
func NewDynamicClient(ctx context.Context) (dynamic.Interface, error) {
	o, err := NewOptions()
	if err != nil {
		return nil, err
	}
	return NewDynamicClientWithOptions(ctx, o)
}

// NewDynamicClientWithConfigPath returns a dynamic client from the given config path.
func NewDynamicClientWithConfigPath(ctx context.Context, path string) (dynamic.Interface, error) {
	o, err := NewOptionsWithPath(path)
	if err != nil {
		return nil, err
	}
	return NewDynamicClientWithOptions(ctx, o)
}

// NewDynamicClientWithOptions returns a dynamic client from options.
func NewDynamicClientWithOptions(ctx context.Context, options *Options) (dynamic.Interface, error) {
	cfg, err := NewConfigWithOptions(ctx, options)
	if err != nil {
		return nil, err
	}
	return NewDynamicClientForConfig(cfg)
}

// NewDynamicClientForConfig returns a dynamic client for an existing *rest.Config.
func NewDynamicClientForConfig(cfg *rest.Config) (dynamic.Interface, error) {
	return dynamic.NewForConfig(cfg)
}
