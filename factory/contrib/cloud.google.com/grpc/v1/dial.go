package grpc

import (
	"context"
	"crypto/tls"

	"github.com/xgodev/boost/factory/contrib/google.golang.org/grpc/v1/client"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
)

// ApplyDialOptions retorna os DialOptions gRPC baseados em Options
// e qualquer plugin passado como parâmetro.
func ApplyDialOptions(ctx context.Context, o *Options, plugins ...client.Plugin) []grpc.DialOption {
	var opts []grpc.DialOption
	if o.TLS.Enabled {
		creds := credentials.NewTLS(&tls.Config{InsecureSkipVerify: o.TLS.InsecureSkipVerify})
		opts = append(opts, grpc.WithTransportCredentials(creds))
	}

	// plugins de gRPC
	var callOpts []grpc.CallOption
	for _, plugin := range plugins {
		dopts, copts := plugin(ctx)
		opts = append(opts, dopts...)
		callOpts = append(callOpts, copts...)
	}
	if len(callOpts) > 0 {
		opts = append(opts, grpc.WithDefaultCallOptions(callOpts...))
	}

	return opts
}
