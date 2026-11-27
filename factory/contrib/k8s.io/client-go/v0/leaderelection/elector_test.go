package leaderelection

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

func fastOptions() *Options {
	return &Options{
		Namespace:     "ns",
		Name:          "lock",
		LeaseDuration: 2 * time.Second, // the Lease stores whole seconds
		RenewDeadline: time.Second,
		RetryPeriod:   100 * time.Millisecond,
	}
}

func newTestElector(t *testing.T, cs *fake.Clientset, id string) *Elector {
	t.Helper()
	e, err := newElector(cs, fastOptions(), id, "")
	require.NoError(t, err)
	return e
}

func TestLeadReturnsWorkResult(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	t.Run("work returns nil while leading", func(t *testing.T) {
		e := newTestElector(t, fake.NewClientset(), "a")
		var ran atomic.Bool
		err := e.Lead(ctx, func(context.Context) error { ran.Store(true); return nil })
		require.NoError(t, err)
		assert.True(t, ran.Load())
	})

	t.Run("work error is returned", func(t *testing.T) {
		e := newTestElector(t, fake.NewClientset(), "a")
		boom := errors.New("boom")
		err := e.Lead(ctx, func(context.Context) error { return boom })
		require.ErrorIs(t, err, boom)
	})

	t.Run("ctx end returns nil", func(t *testing.T) {
		e := newTestElector(t, fake.NewClientset(), "a")
		wctx, wcancel := context.WithCancel(ctx)
		err := e.Lead(wctx, func(lctx context.Context) error {
			wcancel()
			<-lctx.Done()
			return nil
		})
		require.NoError(t, err)
	})

	t.Run("ctx end before leading returns nil without running", func(t *testing.T) {
		cs := fake.NewClientset()
		holder := newTestElector(t, cs, "holder")
		hctx, hcancel := context.WithCancel(ctx)
		defer hcancel()
		leading := make(chan struct{})
		go func() {
			_ = holder.Lead(hctx, func(lctx context.Context) error { close(leading); <-lctx.Done(); return nil })
		}()
		<-leading

		wctx, wcancel := context.WithTimeout(ctx, 200*time.Millisecond)
		defer wcancel()
		var ran atomic.Bool
		err := newTestElector(t, cs, "other").Lead(wctx, func(context.Context) error { ran.Store(true); return nil })
		require.NoError(t, err)
		assert.False(t, ran.Load())
	})
}

func TestLeadLostIsAnError(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	cs := fake.NewClientset()
	var leading atomic.Bool
	// once leading, every lease renewal fails, so the leadership is lost
	cs.PrependReactor("update", "leases", func(k8stesting.Action) (bool, runtime.Object, error) {
		if leading.Load() {
			return true, nil, errors.New("apiserver down")
		}
		return false, nil, nil
	})

	e := newTestElector(t, cs, "a")
	err := e.Lead(ctx, func(lctx context.Context) error {
		leading.Store(true)
		<-lctx.Done()
		return nil
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "lost")
	require.NoError(t, ctx.Err())
}

func TestNewElectorOptions(t *testing.T) {
	cs := fake.NewClientset()

	t.Run("empty namespace reads the pod namespace", func(t *testing.T) {
		file := filepath.Join(t.TempDir(), "namespace")
		require.NoError(t, os.WriteFile(file, []byte("pod-ns\n"), 0o600))
		o := fastOptions()
		o.Namespace = ""
		e, err := newElector(cs, o, "a", file)
		require.NoError(t, err)
		assert.Equal(t, "pod-ns", e.Namespace())
		assert.Equal(t, "lock", e.Name())
	})

	t.Run("empty namespace outside a pod is an error", func(t *testing.T) {
		o := fastOptions()
		o.Namespace = ""
		_, err := newElector(cs, o, "a", filepath.Join(t.TempDir(), "absent"))
		require.Error(t, err)
	})

	t.Run("empty name is an error", func(t *testing.T) {
		o := fastOptions()
		o.Name = ""
		_, err := newElector(cs, o, "a", "")
		require.Error(t, err)
	})

	t.Run("a name that is not a valid Lease name is an error", func(t *testing.T) {
		o := fastOptions()
		o.Name = "boost_application" // boost.applicationName's default
		_, err := newElector(cs, o, "a", "")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "boost_application")
		assert.Contains(t, err.Error(), "boost.factory.k8s.leaderelection.name")
	})

	t.Run("a namespace that is not valid is an error", func(t *testing.T) {
		o := fastOptions()
		o.Namespace = "Bad_NS"
		_, err := newElector(cs, o, "a", "")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "Bad_NS")
	})

	t.Run("NewElectorWithOptions uses the hostname as identity", func(t *testing.T) {
		host, err := os.Hostname()
		require.NoError(t, err)
		e, err := NewElectorWithOptions(context.Background(), cs, fastOptions())
		require.NoError(t, err)
		assert.Equal(t, host, e.Identity())
	})
}
