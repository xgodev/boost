package api

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/xgodev/boost/wrapper/config"
	koanf "github.com/xgodev/boost/wrapper/config/contrib/knadh/koanf/v1"
	"google.golang.org/api/option"
	gtransport "google.golang.org/api/transport/grpc"
	htransport "google.golang.org/api/transport/http"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/metadata"
)

// fakeAPI is a gRPC server standing for a GCP API: it records the metadata
// of the last call it served.
type fakeAPI struct {
	addr string
	mu   sync.Mutex
	md   metadata.MD
}

func (f *fakeAPI) last() metadata.MD {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.md
}

func newFakeAPI(t *testing.T, opts ...grpc.ServerOption) *fakeAPI {
	t.Helper()
	f := &fakeAPI{}
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	opts = append(opts, grpc.UnaryInterceptor(func(ctx context.Context, req any, _ *grpc.UnaryServerInfo, h grpc.UnaryHandler) (any, error) {
		md, _ := metadata.FromIncomingContext(ctx)
		f.mu.Lock()
		f.md = md
		f.mu.Unlock()
		return h(ctx, req)
	}))
	srv := grpc.NewServer(opts...)
	healthpb.RegisterHealthServer(srv, health.NewServer())
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(srv.Stop)
	f.addr = lis.Addr().String()
	return f
}

// optionsFromEnv loads apiOptions of the client name from the env the way a service
// configures them. Each call uses its own name: the config provider keeps
// what earlier loads read.
func optionsFromEnv(t *testing.T, name string, env map[string]string) *Options {
	t.Helper()
	path := "boost.factory.gcp." + name + ".apiOptions"
	ConfigAdd(path)
	for k, v := range env {
		t.Setenv("BOOST_FACTORY_GCP_"+strings.ToUpper(name)+"_API__OPTIONS_"+k, v)
	}
	config.Set(koanf.New())
	config.Load()

	o := &Options{}
	require.NoError(t, config.UnmarshalWithPath(path, o))
	return o
}

// callAPI dials with the client options ApplyAPIOptions builds, through
// the transport every gRPC GCP client uses, and makes one call.
func callAPI(t *testing.T, o *Options, extra ...option.ClientOption) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	opts := append(ApplyAPIOptions(ctx, o), extra...)
	conn, err := gtransport.Dial(ctx, opts...)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	_, err = healthpb.NewHealthClient(conn).Check(ctx, &healthpb.HealthCheckRequest{})
	return err
}

// TestApplyAPIOptionsEmulator proves useEmulator and emulatorHost send the
// calls, without TLS or credentials, to the emulator.
func TestApplyAPIOptionsEmulator(t *testing.T) {
	api := newFakeAPI(t)

	o := optionsFromEnv(t, "emulator", map[string]string{"USE__EMULATOR": "true", "EMULATOR__HOST": api.addr})
	require.NoError(t, callAPI(t, o))
	assert.Empty(t, api.last().Get("authorization"))

	o = optionsFromEnv(t, "tls", map[string]string{"USE__EMULATOR": "false", "EMULATOR__HOST": api.addr, "ENDPOINT": api.addr})
	assert.Error(t, callAPI(t, o), "without useEmulator the client needs TLS and credentials")
}

// TestApplyAPIOptionsEndpoint proves endpoint is the address the client
// calls, over the emulatorHost.
func TestApplyAPIOptionsEndpoint(t *testing.T) {
	api := newFakeAPI(t)

	o := optionsFromEnv(t, "endpoint", map[string]string{"USE__EMULATOR": "true", "EMULATOR__HOST": "127.0.0.1:1", "ENDPOINT": api.addr})
	require.NoError(t, callAPI(t, o))
	assert.NotNil(t, api.last())
}

// TestApplyAPIOptionsUserAgent proves userAgent goes in the user-agent of
// every call.
func TestApplyAPIOptionsUserAgent(t *testing.T) {
	api := newFakeAPI(t)

	o := optionsFromEnv(t, "useragent", map[string]string{"USE__EMULATOR": "true", "EMULATOR__HOST": api.addr, "USER__AGENT": "stock-api/1.0"})
	require.NoError(t, callAPI(t, o))
	assert.Contains(t, strings.Join(api.last().Get("user-agent"), " "), "stock-api/1.0")
}

// tokenServer is an OAuth2 token endpoint that answers a service account
// JWT grant with a fixed token and records the scope it was asked for.
type tokenServer struct {
	url   string
	mu    sync.Mutex
	scope string
}

func (s *tokenServer) lastScope() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.scope
}

func newTokenServer(t *testing.T) *tokenServer {
	t.Helper()
	s := &tokenServer{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		parts := strings.Split(r.PostForm.Get("assertion"), ".")
		if len(parts) == 3 {
			raw, _ := base64.RawURLEncoding.DecodeString(parts[1])
			var claims struct {
				Scope string `json:"scope"`
			}
			_ = json.Unmarshal(raw, &claims)
			s.mu.Lock()
			s.scope = claims.Scope
			s.mu.Unlock()
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"token-from-key","token_type":"Bearer","expires_in":3600}`))
	}))
	t.Cleanup(srv.Close)
	s.url = srv.URL + "/token"
	return s
}

// serviceAccountJSON returns a service account key that gets its tokens
// from tokenURL.
func serviceAccountJSON(t *testing.T, tokenURL string) string {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	der, err := x509.MarshalPKCS8PrivateKey(key)
	require.NoError(t, err)
	b, err := json.Marshal(map[string]string{
		"type":           "service_account",
		"project_id":     "example",
		"private_key_id": "test",
		"private_key":    string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})),
		"client_email":   "app@example.iam.gserviceaccount.com",
		"client_id":      "1",
		"token_uri":      tokenURL,
	})
	require.NoError(t, err)
	return string(b)
}

// tlsAPI is a fake API over TLS (per-call credentials need it); the
// returned client option makes the client accept its certificate.
func tlsAPI(t *testing.T) (*fakeAPI, option.ClientOption) {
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
	api := newFakeAPI(t, grpc.Creds(credentials.NewServerTLSFromCert(&tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key})))
	trust := option.WithGRPCDialOption(grpc.WithTransportCredentials(credentials.NewTLS(&tls.Config{InsecureSkipVerify: true})))
	return api, trust
}

// TestApplyAPIOptionsCredentialsJSONAndScopes proves credentials.json is
// the identity of the calls and scopes is the scope its token is asked
// for.
func TestApplyAPIOptionsCredentialsJSONAndScopes(t *testing.T) {
	tokens := newTokenServer(t)
	api, trust := tlsAPI(t)

	o := optionsFromEnv(t, "credentialsjson", map[string]string{
		"ENDPOINT":         api.addr,
		"CREDENTIALS_JSON": serviceAccountJSON(t, tokens.url),
		"SCOPES":           "https://www.googleapis.com/auth/monitoring.read,https://www.googleapis.com/auth/pubsub",
	})
	require.NoError(t, callAPI(t, o, trust))
	assert.Equal(t, []string{"Bearer token-from-key"}, api.last().Get("authorization"))
	assert.Equal(t, "https://www.googleapis.com/auth/monitoring.read https://www.googleapis.com/auth/pubsub", tokens.lastScope())
}

// TestApplyAPIOptionsCredentialsFile proves credentials.file is the
// identity of the calls.
func TestApplyAPIOptionsCredentialsFile(t *testing.T) {
	tokens := newTokenServer(t)
	api, trust := tlsAPI(t)
	file := filepath.Join(t.TempDir(), "key.json")
	require.NoError(t, os.WriteFile(file, []byte(serviceAccountJSON(t, tokens.url)), 0o600))

	o := optionsFromEnv(t, "credentialsfile", map[string]string{
		"ENDPOINT":         api.addr,
		"CREDENTIALS_FILE": file,
		"SCOPES":           "https://www.googleapis.com/auth/pubsub",
	})
	require.NoError(t, callAPI(t, o, trust))
	assert.Equal(t, []string{"Bearer token-from-key"}, api.last().Get("authorization"))
}

// TestApplyAPIOptionsProxyKeepsGRPCClient proves a proxy left in Options
// does not break a gRPC client nor drop its credentials (#333: it became
// option.WithHTTPClient, which the gRPC transport refuses).
func TestApplyAPIOptionsProxyKeepsGRPCClient(t *testing.T) {
	tokens := newTokenServer(t)
	api, trust := tlsAPI(t)

	o := optionsFromEnv(t, "proxygrpc", map[string]string{
		"ENDPOINT":         api.addr,
		"CREDENTIALS_JSON": serviceAccountJSON(t, tokens.url),
		"SCOPES":           "https://www.googleapis.com/auth/pubsub",
	})
	o.Proxy = "http://127.0.0.1:1"
	require.NoError(t, callAPI(t, o, trust))
	assert.Equal(t, []string{"Bearer token-from-key"}, api.last().Get("authorization"))
}

// TestApplyAPIOptionsProxyKeepsHTTPCredentials proves a proxy left in
// Options does not drop the credentials of an HTTP client such as
// BigQuery's (#333: option.WithHTTPClient replaced every other option).
func TestApplyAPIOptionsProxyKeepsHTTPCredentials(t *testing.T) {
	tokens := newTokenServer(t)
	var mu sync.Mutex
	var auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		auth = r.Header.Get("Authorization")
		mu.Unlock()
	}))
	t.Cleanup(srv.Close)

	o := optionsFromEnv(t, "proxyhttp", map[string]string{
		"CREDENTIALS_JSON": serviceAccountJSON(t, tokens.url),
		"SCOPES":           "https://www.googleapis.com/auth/bigquery",
	})
	o.Proxy = "http://127.0.0.1:1"

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	client, _, err := htransport.NewClient(ctx, ApplyAPIOptions(ctx, o)...)
	require.NoError(t, err)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL, nil)
	require.NoError(t, err)
	resp, err := client.Do(req)
	require.NoError(t, err)
	_ = resp.Body.Close()

	mu.Lock()
	defer mu.Unlock()
	assert.Equal(t, "Bearer token-from-key", auth)
}
