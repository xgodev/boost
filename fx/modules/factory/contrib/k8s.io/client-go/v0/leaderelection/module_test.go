package leaderelection

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/xgodev/boost"
	"github.com/xgodev/boost/factory/contrib/k8s.io/client-go/v0/leaderelection"
	"go.uber.org/fx"
)

const kubeConfig = `apiVersion: v1
kind: Config
clusters:
- name: one
  cluster:
    server: https://one.example:6443
contexts:
- name: one
  context:
    cluster: one
    user: u
current-context: one
users:
- name: u
  user:
    token: t
`

func TestModule(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config")
	require.NoError(t, os.WriteFile(path, []byte(kubeConfig), 0o600))
	t.Setenv("BOOST_FACTORY_K8S_KUBE__CONFIG__PATH", path)
	t.Setenv("BOOST_FACTORY_K8S_LEADERELECTION_NAMESPACE", "ns")
	t.Setenv("BOOST_FACTORY_K8S_LEADERELECTION_NAME", "lock")
	boost.Start()

	var e *leaderelection.Elector
	app := fx.New(Module(), fx.Populate(&e), fx.NopLogger)
	require.NoError(t, app.Err())
	require.NoError(t, app.Start(context.Background()))
	defer func() { require.NoError(t, app.Stop(context.Background())) }()

	assert.Equal(t, "ns", e.Namespace())
	assert.Equal(t, "lock", e.Name())
}
