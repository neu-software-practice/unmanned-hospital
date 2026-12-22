package bootstrap

import (
	"context"
	"net"

	"github.com/cloudwego/kitex/client"
	"github.com/cloudwego/kitex/pkg/discovery"
	"github.com/cloudwego/kitex/pkg/transmeta"
	"github.com/cloudwego/kitex/server"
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

// RPCServerOptions configures a Kitex server with TTHeader metadata and
// server-side context timeout propagation enabled uniformly across services.
func RPCServerOptions(ln net.Listener, extra ...server.Option) []server.Option {
	base := []server.Option{
		server.WithListener(ln),
		server.WithMetaHandler(transmeta.ServerTTHeaderHandler),
		server.WithEnableContextTimeout(true),
	}
	return append(base, extra...)
}

// RunRPCServer runs a Kitex server and stops it cleanly when ctx is cancelled.
func RunRPCServer(ctx context.Context, srv server.Server) error {
	go func() {
		<-ctx.Done()
		_ = srv.Stop()
	}()
	if err := srv.Run(); err != nil && ctx.Err() == nil {
		return err
	}
	return nil
}
