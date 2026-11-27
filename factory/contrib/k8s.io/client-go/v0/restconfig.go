package client

import (
	"context"

	"github.com/xgodev/boost/wrapper/log"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
)

// Client types accepted by Options.Type.
const (
	// TypeKubeConfig reads the cluster from the kubeconfig file (the default).
	TypeKubeConfig = "KUBECONFIG"
	// TypeInCluster reads the cluster from the pod's service account.
	TypeInCluster = "INCLUSTER"
)

// NewConfig returns the *rest.Config of the cluster from the default config path.
func NewConfig(ctx context.Context) (*rest.Config, error) {
	o, err := NewOptions()
	if err != nil {
		return nil, err
	}
	return NewConfigWithOptions(ctx, o)
}

// NewConfigWithConfigPath returns the *rest.Config of the cluster from the given config path.
func NewConfigWithConfigPath(ctx context.Context, path string) (*rest.Config, error) {
	o, err := NewOptionsWithPath(path)
	if err != nil {
		return nil, err
	}
	return NewConfigWithOptions(ctx, o)
}

// NewConfigWithOptions returns the *rest.Config of the cluster: the pod's
// service account when Type is INCLUSTER, the kubeconfig file otherwise.
func NewConfigWithOptions(ctx context.Context, options *Options) (*rest.Config, error) {
	log.FromContext(ctx).
		WithField("type", options.Type).
		WithField("kubeConfigContext", options.KubeConfigContext).
		WithField("kubeConfigPath", options.KubeConfigPath).
		Tracef("creating k8s rest config")

	if options.Type == TypeInCluster {
		return rest.InClusterConfig()
	}
	return clientcmd.NewNonInteractiveDeferredLoadingClientConfig(
		&clientcmd.ClientConfigLoadingRules{ExplicitPath: options.KubeConfigPath},
		&clientcmd.ConfigOverrides{CurrentContext: options.KubeConfigContext},
	).ClientConfig()
}
