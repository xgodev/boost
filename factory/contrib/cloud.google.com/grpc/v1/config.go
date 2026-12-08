package grpc

import "github.com/xgodev/boost/wrapper/config"

// ConfigAdd registers shared gRPC client configuration keys under the given root path.
func ConfigAdd(path string) {
	config.Add(path+".tls.enabled", false, "enable TLS")
	config.Add(path+".tls.insecureSkipVerify", false, "skip TLS certificate verification")
}
