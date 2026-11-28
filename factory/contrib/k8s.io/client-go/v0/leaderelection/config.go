package leaderelection

import (
	"time"

	"github.com/xgodev/boost/wrapper/config"
)

const (
	root          = "boost.factory.k8s.leaderelection"
	namespace     = ".namespace"
	name          = ".name"
	leaseDuration = ".leaseDuration"
	renewDeadline = ".renewDeadline"
	retryPeriod   = ".retryPeriod"
)

func init() {
	ConfigAdd(root)
}

// ConfigAdd registers the elector keys under path, so one binary can run a
// second election (another Lease) from its own path.
func ConfigAdd(path string) {
	config.Add(path+namespace, "", "namespace of the Lease; empty uses the pod's namespace")
	config.Add(path+name, "", "name of the Lease; empty uses boost.applicationName")
	config.Add(path+leaseDuration, 15*time.Second, "how long non-leaders wait before taking a Lease that was not renewed")
	config.Add(path+renewDeadline, 10*time.Second, "how long the leader keeps retrying the renewal before giving up the leadership")
	config.Add(path+retryPeriod, 2*time.Second, "interval between attempts to take or renew the Lease")
}
