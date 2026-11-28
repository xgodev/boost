package leaderelection

import (
	"context"
	"sync"

	"github.com/xgodev/boost/factory/contrib/k8s.io/client-go/v0/leaderelection"
	clientfx "github.com/xgodev/boost/fx/modules/factory/contrib/k8s.io/client-go/v0"
	"go.uber.org/fx"
	"k8s.io/client-go/kubernetes"
)

var once sync.Once

// Module fx module for the Lease elector. It provides *leaderelection.Elector
// built on the *kubernetes.Clientset of the kubernetes module.
func Module() fx.Option {
	options := fx.Options()

	once.Do(func() {
		options = fx.Options(
			clientfx.Module(),
			fx.Provide(
				func(ctx context.Context, cs *kubernetes.Clientset) (*leaderelection.Elector, error) {
					return leaderelection.NewElector(ctx, cs)
				},
			),
		)
	})

	return options
}
