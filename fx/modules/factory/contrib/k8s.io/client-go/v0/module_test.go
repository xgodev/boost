package client

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/xgodev/boost"
	"go.uber.org/fx"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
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
	boost.Start()

	var (
		cfg *rest.Config
		cs  *kubernetes.Clientset
		dyn dynamic.Interface
	)
	app := fx.New(Module(), fx.Populate(&cfg, &cs, &dyn), fx.NopLogger)
	require.NoError(t, app.Err())
	require.NoError(t, app.Start(context.Background()))
	defer func() { require.NoError(t, app.Stop(context.Background())) }()

	assert.Equal(t, "https://one.example:6443", cfg.Host)
	assert.NotNil(t, cs)
	assert.NotNil(t, dyn)
}
