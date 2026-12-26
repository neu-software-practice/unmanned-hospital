package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/kitex/client/callopt"
	"github.com/cloudwego/kitex/pkg/kerrors"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/base"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type response interface{ GetBase() *base.BaseResp }
type rpc[T any, R response] func(context.Context, *T, ...callopt.Option) (R, error)
type binder[T any] func(*app.RequestContext, *T) errno.Errno

func invoke[T any, R response](ctx context.Context, timeout time.Duration, retries int, fn rpc[T, R], req *T) (R, error) {
	for {
		call, cancel := context.WithTimeout(ctx, timeout)
		res, err := fn(call, req, callopt.WithRPCTimeout(timeout))
		cancel()
		if err == nil || ctx.Err() != nil || retries == 0 {
			return res, err
		}
		retries--
	}
}

func route[T any, R response](g *Gateway, timeout time.Duration, retries int, bind binder[T], fn rpc[T, R]) app.HandlerFunc {
	return routeWithPolicy(g, timeout, retries, bind, fn, nil)
}

func routeWithPolicy[T any, R response](
	g *Gateway,
	timeout time.Duration,
	retries int,
	bind binder[T],
	fn rpc[T, R],
	keepOnErr func(R) bool,
) app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		req := new(T)
		if bind != nil {
			if err := bind(c, req); err.Code != 0 {
				reply(c, err, nil)
				return
			}
		}
		res, err := invoke(ctx, timeout, retries, fn, req)
		g.respond(c, res, err, keepOnErr != nil && err == nil && res.GetBase() != nil && keepOnErr(res))
	}
}

// requireJSONFields ensures zero-valued actionable fields (withdraw all, disable,
// clear stock) were explicitly supplied in JSON rather than omitted or null.
func requireJSONFields(b []byte, required ...string) bool {
	if len(required) == 0 {
		return true
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(b, &fields) != nil {
		return false
	}
	for _, name := range required {
		if v := fields[name]; len(v) == 0 || string(v) == "null" {
			return false
		}
	}
	return true
}

func bindJSON(c *app.RequestContext, req any, required ...string) errno.Errno {
	b := bytes.TrimSpace(c.Request.Body())
	if len(b) == 0 || b[0] != '{' || json.Unmarshal(b, req) != nil || !requireJSONFields(b, required...) {
		return errno.ErrInvalidParam
	}
	return errno.OK
}

func bindOptionalJSON(c *app.RequestContext, req any) errno.Errno {
	b := bytes.TrimSpace(c.Request.Body())
	if len(b) == 0 {
		return errno.OK
	}
	if b[0] != '{' || json.Unmarshal(b, req) != nil {
		return errno.ErrInvalidParam
	}
	return errno.OK
}

func (g *Gateway) verifyMedia(c *app.RequestContext, ids []string) errno.Errno {
	if len(ids) > 3 {
		return errno.ErrInvalidParam
	}
	sub := c.GetString("sub")
	for _, id := range ids {
		if !g.owns(sub, id) {
			return errno.ErrUnauthorized
		}
	}
	return errno.OK
}

// fillRequestID falls back to X-Request-ID when request_id is omitted from JSON.
// A server-generated trace ID cannot deduplicate a client HTTP retry.
func fillRequestID(c *app.RequestContext, current *string) errno.Errno {
	if *current != "" {
		if !requestID.MatchString(*current) {
			return errno.ErrInvalidParam
		}
		return errno.OK
	}
	id := string(c.GetHeader("X-Request-ID"))
	if !requestID.MatchString(id) {
		return errno.ErrInvalidParam
	}
	*current = id
	return errno.OK
}

// requireRequestIDHeader enforces the contract used by medical-record-assistant and
// inpatient write APIs. A request body may repeat the same ID, but cannot
// replace the required X-Request-ID header.
func requireRequestIDHeader(c *app.RequestContext, current *string) errno.Errno {
	id := string(c.GetHeader("X-Request-ID"))
	if !requestID.MatchString(id) || (*current != "" && *current != id) {
		return errno.ErrInvalidParam
	}
	*current = id
	return errno.OK
}

func parseQueryInt(v string) (int32, error) {
	if v == "" {
		return 0, nil
	}
	n, err := strconv.ParseUint(v, 10, 31)
	return int32(n), err
}

func parseQueryInt64(v string) (int64, error) {
	if v == "" {
		return 0, nil
	}
	value, err := strconv.ParseInt(v, 10, 64)
	if err != nil || value < 0 {
		return 0, strconv.ErrSyntax
	}
	return value, nil
}

func rpcStatus(res response, err error) errno.Errno {
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || kerrors.IsTimeoutError(err) {
			return errno.ErrUpstreamTimeout
		}
		return errno.ErrInternal
	}
	b := res.GetBase()
	if b == nil {
		return errno.ErrInternal
	}
	return errno.Errno{Code: b.Code, Msg: b.Msg}
}

func (g *Gateway) respond(c *app.RequestContext, res response, err error, keepErrorData bool) {
	e := rpcStatus(res, err)
	if err != nil || res.GetBase() == nil {
		reply(c, e, nil)
		return
	}
	if e.Code != 0 && !keepErrorData {
		reply(c, e, nil)
		return
	}
	// Preserve i64 values without decoding monetary amounts through float64.
	raw, err := json.Marshal(res)
	var data map[string]json.RawMessage
	if err != nil || json.Unmarshal(raw, &data) != nil {
		reply(c, errno.ErrInternal, nil)
		return
	}
	delete(data, "base")
	reply(c, e, data)
}
