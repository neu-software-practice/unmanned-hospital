package gateway

import (
	"context"
	"crypto/hmac"
	"strings"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/pkg/obs"
)

const roleLab = "LAB"

func (g *Gateway) requireStation(role, token string) app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		c.Header("Cache-Control", "no-store")
		if ok, after := g.allow(role + ":" + clientIPKey(c)); !ok {
			obs.AddRateLimitRejected("rate")
			c.Header("Retry-After", after)
			c.Abort()
			reply(c, errno.ErrRateLimited, nil)
			return
		}
		value, bearer := strings.CutPrefix(string(c.GetHeader("Authorization")), "Bearer ")
		if !bearer || !hmac.Equal([]byte(value), []byte(token)) {
			c.Header("WWW-Authenticate", "Bearer")
			c.Abort()
			reply(c, errno.ErrUnauthorized, nil)
			return
		}
		c.Set("role", role)
		if role == roleLab {
			c.Set("sub", "LAB_001")
		}
		c.Next(ctx)
	}
}

// This demo deployment has a single lab station. Do not trust identities supplied by the browser.
func (g *Gateway) registerLab(h *server.Hertz, read, write app.HandlerFunc) {
	if g.labToken == "" {
		return
	}
	lab := h.Group("/v1/ai-triage/lab", g.requireStation(roleLab, g.labToken), maxBody(jsonBodyLimit))
	lab.GET("/exam-orders", read)
	lab.POST("/exam-orders/:id/accept", write)
	lab.POST("/exam-orders/:id/publish", write)
	lab.POST("/exam-orders/:id/call", write)
	lab.POST("/exam-orders/:id/perform", write)
}
