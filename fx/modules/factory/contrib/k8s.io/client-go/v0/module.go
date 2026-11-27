package client

import (
	"sync"

	k "github.com/xgodev/boost/factory/contrib/k8s.io/client-go/v0"
	contextfx "github.com/xgodev/boost/fx/modules/core/context"
	"go.uber.org/fx"
)

var once sync.Once

// Module fx module for kubernetes. It provides the cluster's *rest.Config,
// the typed *kubernetes.Clientset and the dynamic.Interface, all built from
// the same config; a build error fails the app start.
func Module() fx.Option {
	options := fx.Options()

	once.Do(func() {
		options = fx.Options(
			contextfx.Module(),
			fx.Provide(
				k.NewConfig,
				k.NewClientsetForConfig,
				k.NewDynamicClientForConfig,
			),
		)
	})

	return options
}
