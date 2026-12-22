package bootstrap

import (
	"context"
	"net"
	"time"

	"github.com/cloudwego/kitex/client"
	"github.com/cloudwego/kitex/pkg/discovery"
	"github.com/cloudwego/kitex/pkg/transmeta"
	"github.com/cloudwego/kitex/server"
	"github.com/cloudwego/kitex/transport"
	"github.com/neu-software-practice/unmanned-hospital/pkg/obs"
)

const defaultConnectTimeout = 100 * time.Millisecond

// RPCClientOptions sets the shared TTHeader transport, fast connect timeout, and OTel
// client tracing middleware. The resolver keeps container DNS resolution out of construction.
func RPCClientOptions(addr string, extra ...client.Option) []client.Option {
	ins := []discovery.Instance{discovery.NewInstance("tcp", addr, discovery.DefaultWeight, nil)}
	resolver := client.WithResolver(&discovery.SynthesizedResolver{
		ResolveFunc: func(context.Context, string) (discovery.Result, error) {
			return discovery.Result{Cacheable: true, CacheKey: "tcp:" + addr, Instances: ins}, nil
		},
		NameFunc: func() string { return addr },
	})
	base := []client.Option{
		resolver,
		client.WithTransportProtocol(transport.TTHeader),
		client.WithMetaHandler(transmeta.ClientTTHeaderHandler),
		client.WithConnectTimeout(defaultConnectTimeout),
		client.WithMiddleware(obs.ClientMiddleware("rpc-client")),
	}
	return append(base, extra...)
}

// RPCServerOptions configures a Kitex server with TTHeader metadata, context timeout
// propagation, and observability middleware.
func RPCServerOptions(ln net.Listener, extra ...server.Option) []server.Option {
	return RPCServerOptionsWithService("rpc", ln, extra...)
}

// RPCServerOptionsWithService configures a Kitex server with named service metrics and tracing.
func RPCServerOptionsWithService(service string, ln net.Listener, extra ...server.Option) []server.Option {
	base := []server.Option{
		server.WithListener(ln),
		server.WithMetaHandler(transmeta.ServerTTHeaderHandler),
		server.WithEnableContextTimeout(true),
		server.WithMiddleware(obs.ServerMiddleware(service)),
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
