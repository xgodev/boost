package client

import (
	"context"

	"github.com/xgodev/boost/wrapper/log"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
)

// NewClientset returns a new kubernetes client set with default options.
//
// Deprecated: errors end as a log line and a nil client. Use NewConfig and
// NewClientsetForConfig, which return the error.
func NewClientset(ctx context.Context) *kubernetes.Clientset {

	logger := log.FromContext(ctx)

	o, err := NewOptions()
	if err != nil {
		logger.Fatalf(err.Error())
	}

	return NewClientsetWithOptions(ctx, o)
}

// NewClientsetWithConfigPath returns a new kubernetes client set with options from config path.
//
// Deprecated: a client build error ends as a log line and a nil client. Use
// NewConfigWithConfigPath and NewClientsetForConfig, which return the error.
func NewClientsetWithConfigPath(ctx context.Context, path string) (*kubernetes.Clientset, error) {
	options, err := NewOptionsWithPath(path)
	if err != nil {
		return nil, err
	}
	return NewClientsetWithOptions(ctx, options), nil
}

// NewClientsetWithOptions returns a new kubernetes client set with options.
//
// Deprecated: errors end as a log line and a nil client. Use
// NewConfigWithOptions and NewClientsetForConfig, which return the error.
func NewClientsetWithOptions(ctx context.Context, options *Options) *kubernetes.Clientset {
	logger := log.FromContext(ctx)

	cfg, err := NewConfigWithOptions(ctx, options)
	if err != nil {
		logger.Error(err.Error())
		return nil
	}

	client, err := NewClientsetForConfig(cfg)
	if err != nil {
		logger.Error(err.Error())
		return nil
	}

	return client
}

// NewClientsetForConfig returns a kubernetes client set for an existing *rest.Config.
func NewClientsetForConfig(cfg *rest.Config) (*kubernetes.Clientset, error) {
	return kubernetes.NewForConfig(cfg)
}
