package obs

import (
	"context"
	"reflect"
	"strconv"
	"time"

	"github.com/bytedance/gopkg/cloud/metainfo"
	"github.com/cloudwego/kitex/pkg/endpoint"
	"github.com/cloudwego/kitex/pkg/rpcinfo"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/base"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

// ClientMiddleware opens a client span and propagates W3C traceparent via Kitex TTHeader metainfo.
func ClientMiddleware(service string) endpoint.Middleware {
	return func(next endpoint.Endpoint) endpoint.Endpoint {
		return func(ctx context.Context, req, resp any) (err error) {
			ctx, end := StartClient(ctx, service, rpcMethod(ctx))
			defer func() { end(err) }()
			if tp := InjectMap(ctx)["traceparent"]; tp != "" {
				ctx = metainfo.WithPersistentValue(ctx, "traceparent", tp)
			}
			return next(ctx, req, resp)
		}
	}
}

// ServerMiddleware extracts W3C traceparent from Kitex TTHeader metainfo, opens a server span,
// and records RPC latency and business code metrics.
func ServerMiddleware(service string) endpoint.Middleware {
	return func(next endpoint.Endpoint) endpoint.Endpoint {
		return func(ctx context.Context, req, resp any) error {
			if tp, ok := metainfo.GetPersistentValue(ctx, "traceparent"); ok && tp != "" {
				ctx = ExtractMap(ctx, map[string]string{"traceparent": tp})
			}
			method := rpcMethod(ctx)
			ctx, span := StartServer(ctx, service, method)
			start := time.Now()
			err := next(ctx, req, resp)
			elapsed := time.Since(start)

			bizCode := bizCodeFrom(resp, err)
			ObserveRPC(service, method, bizCode, elapsed)
			if err == nil && bizCode != 0 {
				if s := trace.SpanFromContext(ctx); s != nil {
					s.SetAttributes(attribute.String("err_code", strconv.FormatInt(int64(bizCode), 10)))
					if bizCode >= 50000 {
						s.SetStatus(codes.Error, "")
					}
				}
			}
			span(err)
			return err
		}
	}
}

func rpcMethod(ctx context.Context) string {
	ri := rpcinfo.GetRPCInfo(ctx)
	if ri == nil {
		return "rpc"
	}
	if inv := ri.Invocation(); inv != nil && inv.MethodName() != "" {
		return inv.MethodName()
	}
	if to := ri.To(); to != nil && to.Method() != "" {
		return to.Method()
	}
	return "rpc"
}

type baseRespHolder interface {
	GetBaseResp() *base.BaseResp
}

func bizCodeFrom(resp any, err error) int32 {
	if err != nil {
		return errno.CodeOf(err)
	}
	if resp == nil {
		return 0
	}
	if h, ok := resp.(baseRespHolder); ok {
		if br := h.GetBaseResp(); br != nil {
			return br.Code
		}
		return 0
	}
	// Kitex wraps server return structs inside a *<Method>Result with a Success field.
	v := reflect.ValueOf(resp)
	if v.Kind() == reflect.Pointer && !v.IsNil() {
		v = v.Elem()
	}
	if v.Kind() == reflect.Struct {
		if f := v.FieldByName("Success"); f.IsValid() && !f.IsZero() {
			if h, ok := f.Interface().(baseRespHolder); ok {
				if br := h.GetBaseResp(); br != nil {
					return br.Code
				}
			}
		}
	}
	return 0
}
