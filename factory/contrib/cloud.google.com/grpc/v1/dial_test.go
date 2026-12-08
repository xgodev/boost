package grpc

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"math/big"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/xgodev/boost/wrapper/config"
	koanf "github.com/xgodev/boost/wrapper/config/contrib/knadh/koanf/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/metadata"
)

// selfSignedTLSServer serves the gRPC health service over TLS with a
// certificate no CA signed.
func selfSignedTLSServer(t *testing.T) string {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		IPAddresses:  []net.IP{net.IPv4(127, 0, 0, 1)},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	require.NoError(t, err)

	lis, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	srv := grpc.NewServer(grpc.Creds(credentials.NewServerTLSFromCert(&tls.Certificate{
		Certificate: [][]byte{der},
		PrivateKey:  key,
	})))
	healthpb.RegisterHealthServer(srv, health.NewServer())
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(srv.Stop)
	return lis.Addr().String()
}

// dialOptionsFromEnv loads grpcOptions of the client name from the env the
// way a service configures them and returns the dial options
// ApplyDialOptions builds. Each call uses its own name: the config provider
// keeps what earlier loads read.
func dialOptionsFromEnv(t *testing.T, name string, env map[string]string) []grpc.DialOption {
	t.Helper()
	path := "boost.factory.gcp." + name + ".grpcOptions"
	ConfigAdd(path)
	for k, v := range env {
		t.Setenv("BOOST_FACTORY_GCP_"+strings.ToUpper(name)+"_GRPC__OPTIONS_"+k, v)
	}
	config.Set(koanf.New())
	config.Load()

	o, err := NewOptionsWithPath(path)
	require.NoError(t, err)
	return ApplyDialOptions(context.Background(), o)
}

func checkHealth(t *testing.T, addr string, opts []grpc.DialOption) error {
	t.Helper()
	conn, err := grpc.NewClient(addr, opts...)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err = healthpb.NewHealthClient(conn).Check(ctx, &healthpb.HealthCheckRequest{})
	return err
}

// TestApplyDialOptionsTLSEnabled proves tls.enabled dials over TLS: without
// it the dial options carry no transport security and the client refuses to
// build.
func TestApplyDialOptionsTLSEnabled(t *testing.T) {
	addr := selfSignedTLSServer(t)

	off := dialOptionsFromEnv(t, "tlsoff", map[string]string{"TLS_ENABLED": "false"})
	assert.ErrorContains(t, checkHealth(t, addr, off), "no transport security set")

	on := dialOptionsFromEnv(t, "tlson", map[string]string{"TLS_ENABLED": "true", "TLS_INSECURE__SKIP__VERIFY": "true"})
	assert.NoError(t, checkHealth(t, addr, on))
}

// TestApplyDialOptionsTLSInsecureSkipVerify proves tls.insecureSkipVerify
// decides whether a server certificate no known CA signed is accepted.
func TestApplyDialOptionsTLSInsecureSkipVerify(t *testing.T) {
	addr := selfSignedTLSServer(t)

	verify := dialOptionsFromEnv(t, "verify", map[string]string{"TLS_ENABLED": "true", "TLS_INSECURE__SKIP__VERIFY": "false"})
	assert.ErrorContains(t, checkHealth(t, addr, verify), "certificate signed by unknown authority")

	skip := dialOptionsFromEnv(t, "skipverify", map[string]string{"TLS_ENABLED": "true", "TLS_INSECURE__SKIP__VERIFY": "true"})
	assert.NoError(t, checkHealth(t, addr, skip))
}

// TestApplyDialOptionsPluginCallOptions proves the call options a plugin
// returns reach every call (like the compressor plugin's gzip), not only its
// dial options.
func TestApplyDialOptionsPluginCallOptions(t *testing.T) {
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	srv := grpc.NewServer(grpc.UnaryInterceptor(func(ctx context.Context, req any, _ *grpc.UnaryServerInfo, h grpc.UnaryHandler) (any, error) {
		_ = grpc.SetHeader(ctx, metadata.Pairs("x-fake", "seen"))
		return h(ctx, req)
	}))
	healthpb.RegisterHealthServer(srv, health.NewServer())
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(srv.Stop)

	var header metadata.MD
	plugin := func(context.Context) ([]grpc.DialOption, []grpc.CallOption) {
		return nil, []grpc.CallOption{grpc.Header(&header)}
	}
	opts := append(ApplyDialOptions(context.Background(), &Options{}, plugin),
		grpc.WithTransportCredentials(insecure.NewCredentials()))

	require.NoError(t, checkHealth(t, lis.Addr().String(), opts))
	assert.Equal(t, []string{"seen"}, header.Get("x-fake"))
}
