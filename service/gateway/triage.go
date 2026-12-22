package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/bytedance/gopkg/cloud/metainfo"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type triageUpstream struct {
	base  *url.URL
	token string
	http  *http.Client
	slow  chan struct{}
}

var appointmentID = regexp.MustCompile(`^APPT_[A-Za-z0-9_-]{1,64}$`)

func newTriageUpstream(address, token string) *triageUpstream {
	if address == "" && token == "" {
		return nil
	}
	base, err := url.Parse(address)
	if err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.Host == "" ||
		base.User != nil || base.RawQuery != "" || base.ForceQuery || base.Fragment != "" ||
		(base.Path != "" && base.Path != "/") || token == "" {
		panic("configure TRIAGE_HTTP_URL and TRIAGE_INTERNAL_TOKEN together with a valid service origin")
	}
	return &triageUpstream{
		base:  base,
		token: token,
		slow:  make(chan struct{}, 200),
		http: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}},
	}
}

func (g *Gateway) registerPatientTriage(h *server.Hertz) {
	if g.triage == nil {
		return
	}
	patient := h.Group("/v1/ai-triage", g.requireRoles(rolePatient))
	jsonLimit := maxBody(jsonBodyLimit)
	limitTriage := limitModelCalls(g.triage.slow)
	patient.GET("/slots", g.triage.forward(2*time.Second))
	patient.POST("/messages", jsonLimit, limitTriage, g.triage.forward(30*time.Second))
	patient.POST("/confirm", jsonLimit, limitTriage, g.triage.forward(30*time.Second))
	patient.GET("/appointments", g.triage.forward(2*time.Second))
	patient.POST("/appointments", jsonLimit, requireBookingRequestID, g.triage.forward(5*time.Second))
	patient.GET("/appointments/:id", g.triage.forward(2*time.Second))
	patient.POST("/appointments/:id/cancel", jsonLimit, g.triage.forward(5*time.Second))
}

func requireBookingRequestID(ctx context.Context, c *app.RequestContext) {
	// A gateway-generated trace ID cannot deduplicate a caller retry.
	if !requestID.Match(c.GetHeader("X-Request-ID")) {
		c.Abort()
		reply(c, errno.ErrInvalidParam.WithMsg("valid X-Request-ID required for booking"), nil)
		return
	}
	c.Next(ctx)
}

func (t *triageUpstream) forward(timeout time.Duration) app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		// Use the registered route and a single opaque ID segment.
		path := c.FullPath()
		if id := c.Param("id"); id != "" {
			if !appointmentID.MatchString(id) {
				reply(c, errno.ErrInvalidParam, nil)
				return
			}
			path = strings.Replace(path, ":id", id, 1)
		}
		target := *t.base
		target.Path = path
		target.RawQuery = string(c.Request.URI().QueryString())

		ctx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, string(c.Method()), target.String(), bytes.NewReader(c.Request.Body()))
		if err != nil {
			reply(c, errno.ErrInternal, nil)
			return
		}
		req.Header.Set("Accept", "application/json")
		if len(c.Request.Body()) > 0 {
			req.Header.Set("Content-Type", "application/json")
		}
		// Forward only gateway-authenticated identity and known headers.
		req.Header.Set("X-Patient-ID", c.GetString("sub"))
		req.Header.Set("X-Request-ID", c.GetString("request_id"))
		req.Header.Set("X-Triage-Token", t.token)
		if trace, ok := metainfo.GetPersistentValue(ctx, "traceparent"); ok {
			req.Header.Set("traceparent", trace)
		}

		res, err := t.http.Do(req)
		if err != nil {
			if errors.Is(err, context.DeadlineExceeded) {
				reply(c, errno.ErrUpstreamTimeout, nil)
			} else {
				reply(c, errno.ErrCacheUnavailable.WithMsg("AI triage service unavailable"), nil)
			}
			return
		}
		defer res.Body.Close()

		const maxResponse = 1 << 20
		body, err := io.ReadAll(io.LimitReader(res.Body, maxResponse+1))
		var result struct {
			Code *int32          `json:"code"`
			Msg  string          `json:"msg"`
			Data json.RawMessage `json:"data"`
		}
		if errors.Is(err, context.DeadlineExceeded) {
			reply(c, errno.ErrUpstreamTimeout, nil)
			return
		}
		if err != nil || len(body) > maxResponse || json.Unmarshal(body, &result) != nil || result.Code == nil || result.Msg == "" || len(result.Data) == 0 {
			reply(c, errno.ErrCacheUnavailable.WithMsg("AI triage service response unavailable"), nil)
			return
		}
		// The gateway owns the public request ID and HTTP status mapping.
		reply(c, errno.Errno{Code: *result.Code, Msg: result.Msg}, result.Data)
	}
}
