package gateway

import (
	"bytes"
	"context"
	"mime"
	"net/http"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

// Navigation audio uses its own route; ordinary journey and AI triage forwarding stay unchanged.
func (t *triageUpstream) forwardNavigationAudio() app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		contentType := string(c.Request.Header.ContentType())
		kind, parameters, err := mime.ParseMediaType(contentType)
		if err != nil || kind != "multipart/form-data" || parameters["boundary"] == "" {
			reply(c, errno.ErrInvalidParam, nil)
			return
		}
		target := *t.base
		target.Path = "/v1/ai-triage/navigation/transcriptions"
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, target.String(), bytes.NewReader(c.Request.Body()))
		if err != nil {
			reply(c, errno.ErrInternal, nil)
			return
		}
		req.Header.Set("Content-Type", contentType)
		req.Header.Set("X-Patient-Id", c.GetString("sub"))
		req.Header.Set("X-Request-ID", c.GetString("request_id"))
		req.Header.Set("X-Internal-Token", t.token)
		result, status := t.call(req, c.GetString("request_id"))
		reply(c, status, result)
	}
}
