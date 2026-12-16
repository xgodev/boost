package grpc

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/xgodev/boost/wrapper/config"
)

// TestConfigAddRegistersOnlyAppliedKeys guards that every key ConfigAdd
// registers under grpcOptions is read by ApplyDialOptions: a key that
// nothing applies lets a service configure it and get nothing, without an
// error (#331: tls files, window sizes, hostOverwrite, connectParams and
// keepalive were registered and never applied).
func TestConfigAddRegistersOnlyAppliedKeys(t *testing.T) {
	saved := config.Entries()
	t.Cleanup(func() { config.SetEntries(saved) })
	config.SetEntries(nil)

	const path = "boost.factory.gcp.test.grpcOptions"
	ConfigAdd(path)

	var keys []string
	for _, e := range config.Entries() {
		keys = append(keys, strings.TrimPrefix(e.Key, path+"."))
	}

	assert.ElementsMatch(t, []string{
		"tls.enabled",
		"tls.insecureSkipVerify",
	}, keys)
}
