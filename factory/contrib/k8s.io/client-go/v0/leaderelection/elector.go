package leaderelection

import (
	"context"
	"os"
	"strings"
	"sync"

	"github.com/xgodev/boost/model/errors"
	"github.com/xgodev/boost/wrapper/log"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/validation"
	"k8s.io/client-go/kubernetes"
	le "k8s.io/client-go/tools/leaderelection"
	"k8s.io/client-go/tools/leaderelection/resourcelock"
)

// namespaceFile holds the pod's namespace in every pod with a service account.
const namespaceFile = "/var/run/secrets/kubernetes.io/serviceaccount/namespace"

// Elector runs work only on the replica holding a coordination.k8s.io Lease.
type Elector struct {
	lock    *resourcelock.LeaseLock
	options *Options
}

// NewElector builds an elector from the default config path.
func NewElector(ctx context.Context, client kubernetes.Interface) (*Elector, error) {
	o, err := NewOptions()
	if err != nil {
		return nil, err
	}
	return NewElectorWithOptions(ctx, client, o)
}

// NewElectorWithConfigPath builds an elector from the given config path.
func NewElectorWithConfigPath(ctx context.Context, client kubernetes.Interface, path string) (*Elector, error) {
	o, err := NewOptionsWithPath(path)
	if err != nil {
		return nil, err
	}
	return NewElectorWithOptions(ctx, client, o)
}

// NewElectorWithOptions builds an elector from o. The replica's identity is
// its hostname (the pod name in Kubernetes); an empty Namespace is read from
// the pod's service account.
func NewElectorWithOptions(_ context.Context, client kubernetes.Interface, o *Options) (*Elector, error) {
	id, err := os.Hostname()
	if err != nil {
		return nil, errors.Wrap(err, errors.Internalf("reading the hostname for the leader identity"))
	}
	return newElector(client, o, id, namespaceFile)
}

func newElector(client kubernetes.Interface, o *Options, id, nsFile string) (*Elector, error) {
	opts := *o
	if opts.Namespace == "" {
		raw, err := os.ReadFile(nsFile)
		if err != nil {
			return nil, errors.Wrap(err, errors.NotValidf("lease namespace is empty and %s cannot be read", nsFile))
		}
		opts.Namespace = strings.TrimSpace(string(raw))
	}
	if opts.Namespace == "" || opts.Name == "" {
		return nil, errors.NotValidf("lease namespace and name are required")
	}
	if msgs := validation.IsDNS1123Subdomain(opts.Name); len(msgs) > 0 {
		return nil, errors.NotValidf("lease name %q (%s%s, empty uses boost.applicationName): %s",
			opts.Name, root, name, strings.Join(msgs, "; "))
	}
	if msgs := validation.IsDNS1123Label(opts.Namespace); len(msgs) > 0 {
		return nil, errors.NotValidf("lease namespace %q (%s%s): %s",
			opts.Namespace, root, namespace, strings.Join(msgs, "; "))
	}
	return &Elector{options: &opts, lock: &resourcelock.LeaseLock{
		LeaseMeta:  metav1.ObjectMeta{Namespace: opts.Namespace, Name: opts.Name},
		Client:     client.CoordinationV1(),
		LockConfig: resourcelock.ResourceLockConfig{Identity: id},
	}}, nil
}

// Namespace returns the namespace of the Lease.
func (e *Elector) Namespace() string { return e.options.Namespace }

// Name returns the name of the Lease.
func (e *Elector) Name() string { return e.options.Name }

// Identity returns the identity this replica holds the Lease with.
func (e *Elector) Identity() string { return e.lock.Identity() }

// Lead blocks until this replica holds the Lease, then runs work with a
// context that ends when the leadership ends. It returns the error of work;
// nil when ctx ends or when work returns nil while leading; and an error
// when the leadership is lost while ctx is still alive. The Lease is
// released when Lead returns.
func (e *Elector) Lead(ctx context.Context, work func(context.Context) error) error {
	logger := log.FromContext(ctx)
	var (
		mu       sync.Mutex
		returned bool // Lead stopped waiting: work that has not begun must not begin
		running  bool
		workErr  error
		finished bool // work returned while it still led
	)
	done := make(chan struct{})
	// ectx ends the election when work returns, so RunOrDie stops renewing.
	ectx, cancel := context.WithCancel(ctx)
	defer cancel()

	le.RunOrDie(ectx, le.LeaderElectionConfig{
		Lock:            e.lock,
		LeaseDuration:   e.options.LeaseDuration,
		RenewDeadline:   e.options.RenewDeadline,
		RetryPeriod:     e.options.RetryPeriod,
		ReleaseOnCancel: true,
		Name:            e.options.Name,
		Callbacks: le.LeaderCallbacks{
			// RunOrDie calls this in a goroutine it does not wait for.
			OnStartedLeading: func(lctx context.Context) {
				mu.Lock()
				if returned {
					mu.Unlock()
					return
				}
				running = true
				mu.Unlock()
				defer close(done)
				defer cancel()
				logger.Infof("leading lease %s/%s as %s", e.options.Namespace, e.options.Name, e.lock.Identity())
				workErr = work(lctx)
				finished = lctx.Err() == nil
			},
			OnStoppedLeading: func() {
				logger.Infof("stopped leading lease %s/%s", e.options.Namespace, e.options.Name)
			},
		},
	})

	mu.Lock()
	returned = true
	wasRunning := running
	mu.Unlock()
	if wasRunning {
		<-done
	}

	switch {
	case workErr != nil:
		return workErr
	case ctx.Err() != nil, finished:
		return nil
	default:
		// RunOrDie returns with ctx alive only after losing the leadership.
		return errors.Internalf("leadership of lease %s/%s lost", e.options.Namespace, e.options.Name)
	}
}
