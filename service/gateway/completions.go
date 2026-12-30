package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

// Hertz consumes the stream after the handler returns. Hold the model slot
// until it closes the body, including on client disconnect.
type completionBody struct {
	io.ReadCloser
	pool chan struct{}
}

func (b *completionBody) Close() error {
	defer func() { <-b.pool }()
	return b.ReadCloser.Close()
}

func (g *Gateway) encounterCompletions(ctx context.Context, c *app.RequestContext) {
	var input struct {
		Version   *int64            `json:"version"`
		Fields    map[string]string `json:"fields"`
		Active    string            `json:"active_field"`
		Allergies []string          `json:"allergies"`
		Chronic   []string          `json:"chronic_diseases"`
	}
	if json.Unmarshal(c.Request.Body(), &input) != nil || input.Version == nil || *input.Version < 0 || input.Fields == nil {
		reply(c, errno.ErrInvalidParam, nil)
		return
	}
	chart, status := g.activeChart(ctx, c)
	if status.Code != 0 {
		reply(c, status, nil)
		return
	}
	input.Allergies = append([]string{}, chart.Allergies...)
	input.Chronic = append([]string{}, chart.ChronicDiseases...)
	data, err := json.Marshal(input)
	if err != nil {
		reply(c, errno.ErrInternal, nil)
		return
	}
	t := g.triage
	path := "/v1/ai-triage/doctor/encounters/" + c.Param("id") + "/completions"
	req, err := t.newUpstreamRequest(ctx, http.MethodPost, path, "", bytes.NewReader(data))
	if err != nil {
		reply(c, errno.ErrInternal, nil)
		return
	}
	req.Header.Set("X-Doctor-ID", c.GetString("sub"))
	req.Header.Set("X-Triage-Token", t.token)
	req.Header.Set("X-Request-ID", c.GetString("request_id"))
	req.Header.Set("Content-Type", "application/json")
	select {
	case t.slow <- struct{}{}:
	default:
		reply(c, errno.ErrRateLimited, nil)
		return
	}
	client := &http.Client{Transport: t.http.Transport, CheckRedirect: t.http.CheckRedirect, Timeout: 32 * time.Second}
	res, err := client.Do(req)
	if err != nil {
		<-t.slow
		if errors.Is(err, context.DeadlineExceeded) {
			reply(c, errno.ErrUpstreamTimeout.WithMsg("病历补全超时，请稍后重试"), nil)
			return
		}
		reply(c, errno.ErrCacheUnavailable, nil)
		return
	}
	media, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if res.StatusCode != http.StatusOK || media != "application/x-ndjson" {
		res.Body.Close()
		<-t.slow
		if res.StatusCode == http.StatusConflict {
			reply(c, errno.ErrSessionBusy.WithMsg("病历已变更，请核对最新版本"), nil)
			return
		}
		reply(c, errno.ErrCacheUnavailable.WithMsg("病历补全暂不可用"), nil)
		return
	}
	c.Response.Header.Set("Content-Type", "application/x-ndjson")
	c.Response.Header.Set("Cache-Control", "no-store, no-transform")
	c.Response.Header.Set("X-Accel-Buffering", "no")
	c.Response.ImmediateHeaderFlush = true
	c.SetBodyStream(&completionBody{res.Body, t.slow}, -1)
}
