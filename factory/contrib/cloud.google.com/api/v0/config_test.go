package api

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/xgodev/boost/wrapper/config"
)

// TestConfigAddRegistersOnlyAppliedKeys guards that every key ConfigAdd
// registers under apiOptions is read when the client is built: a key that
// nothing applies lets a service configure it and get nothing, without an
// error (#331: timeout and retry.* were registered and never applied).
func TestConfigAddRegistersOnlyAppliedKeys(t *testing.T) {
	saved := config.Entries()
	t.Cleanup(func() { config.SetEntries(saved) })
	config.SetEntries(nil)

	const path = "boost.factory.gcp.test.apiOptions"
	ConfigAdd(path)

	var keys []string
	for _, e := range config.Entries() {
		keys = append(keys, strings.TrimPrefix(e.Key, path+"."))
	}

	assert.ElementsMatch(t, []string{
		"projectId",
		"credentials.file",
		"credentials.json",
		"endpoint",
		"useEmulator",
		"emulatorHost",
		"userAgent",
		"scopes",
		"proxy",
	}, keys)
}
