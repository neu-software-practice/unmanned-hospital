package bootstrap

import (
	"context"

	"github.com/cloudwego/kitex/client"
	"github.com/cloudwego/kitex/pkg/discovery"
)

// TCPHostPort forces TCP transport for host:port targets even when container DNS
// is not yet resolvable at client construction time.
func TCPHostPort(addr string) client.Option {
	ins := []discovery.Instance{discovery.NewInstance("tcp", addr, discovery.DefaultWeight, nil)}
	return client.WithResolver(&discovery.SynthesizedResolver{
		ResolveFunc: func(context.Context, string) (discovery.Result, error) {
			return discovery.Result{Cacheable: true, CacheKey: "tcp:" + addr, Instances: ins}, nil
		},
		NameFunc: func() string { return addr },
	})
}
