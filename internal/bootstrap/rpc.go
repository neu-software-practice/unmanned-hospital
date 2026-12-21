package bootstrap

import (
	"context"

	"github.com/cloudwego/kitex/client"
	"github.com/cloudwego/kitex/pkg/discovery"
	"github.com/cloudwego/kitex/pkg/transmeta"
	"github.com/cloudwego/kitex/transport"
)

// RPCClientOptions sets the shared TTHeader transport. The resolver keeps
// container DNS resolution out of client construction.
func RPCClientOptions(addr string, extra ...client.Option) []client.Option {
	ins := []discovery.Instance{discovery.NewInstance("tcp", addr, discovery.DefaultWeight, nil)}
	resolver := client.WithResolver(&discovery.SynthesizedResolver{
		ResolveFunc: func(context.Context, string) (discovery.Result, error) {
			return discovery.Result{Cacheable: true, CacheKey: "tcp:" + addr, Instances: ins}, nil
		},
		NameFunc: func() string { return addr },
	})
	return append([]client.Option{resolver, client.WithTransportProtocol(transport.TTHeader), client.WithMetaHandler(transmeta.ClientTTHeaderHandler)}, extra...)
}
