package identity

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestContext(t *testing.T) {
	_, ok := FromContext(context.Background())
	assert.False(t, ok)

	want := Identity{Subject: "u-1", Email: "a@b.test", Method: "oidc"}
	got, ok := FromContext(NewContext(context.Background(), want))
	assert.True(t, ok)
	assert.Equal(t, want, got)
}
