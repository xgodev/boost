package authtest

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestJWKS(t *testing.T) {
	a, b := NewKey(t, "a"), NewKey(t, "b")
	s := NewJWKS(t, a)
	kids := func() []string {
		res, err := http.Get(s.URL)
		require.NoError(t, err)
		defer res.Body.Close()
		var set struct{ Keys []map[string]string }
		require.NoError(t, json.NewDecoder(res.Body).Decode(&set))
		var out []string
		for _, k := range set.Keys {
			out = append(out, k["kid"])
		}
		return out
	}
	assert.Equal(t, []string{"a"}, kids())
	s.Publish(a, b)
	assert.Equal(t, []string{"a", "b"}, kids())
	assert.NotEmpty(t, a.Sign(t, map[string]any{"sub": "x"}))
}
