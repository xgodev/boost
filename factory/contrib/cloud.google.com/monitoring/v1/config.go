package monitoring

import (
	apiv1 "github.com/xgodev/boost/factory/contrib/cloud.google.com/api/v0"
	grpcv1 "github.com/xgodev/boost/factory/contrib/cloud.google.com/grpc/v1"
)

const root = "boost.factory.gcp.monitoring"

func init() {
	ConfigAdd(root)
}

// ConfigAdd registers the shared GCP API and gRPC keys of a Cloud Monitoring
// client under the given root.
func ConfigAdd(path string) {
	apiv1.ConfigAdd(path + ".apiOptions")
	grpcv1.ConfigAdd(path + ".grpcOptions")
}
