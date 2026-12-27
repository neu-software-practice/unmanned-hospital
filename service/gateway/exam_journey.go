package gateway

import (
	"bytes"
	"context"
	"os"
	"strconv"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

// The optional exam upstream is independent of the existing AI triage service.
func (g *Gateway) registerExamJourney(h *server.Hertz) bool {
	t := newTriageUpstream(os.Getenv("EXAM_SCHEDULING_HTTP_URL"), os.Getenv("EXAM_SCHEDULING_INTERNAL_TOKEN"))
	if t == nil {
		return false
	}
	patient := h.Group("/v1/ai-triage", g.requireRoles(rolePatient))
	read, write := t.forwardExam(5*time.Second), t.forwardExam(30*time.Second)
	patient.GET("/journey", read)
	patient.GET("/journey/view", read)
	patient.GET("/navigation/locations", read)
	patient.POST("/navigation/transcriptions", maxBody(2*1024*1024+8192), limitModelCalls(t.slow), t.forwardNavigationAudio())
	patient.POST("/journey/start", maxBody(jsonBodyLimit), requireBookingRequestID, write)
	patient.POST("/journey/arrivals", maxBody(jsonBodyLimit), requireBookingRequestID, write)
	patient.POST("/journey/completions", maxBody(jsonBodyLimit), requireBookingRequestID, write)
	patient.POST("/journey/replan", maxBody(jsonBodyLimit), requireBookingRequestID, write)
	patient.POST("/journey/restart", maxBody(jsonBodyLimit), requireBookingRequestID, write)
	patient.GET("/navigation/path", read)
	patient.GET("/exam-rooms/:id/queue", read)
	patient.GET("/exam-scheduling/plans/active", read)
	patient.GET("/exam-scheduling/plans/:id", read)
	patient.POST("/exam-scheduling/optimize", maxBody(jsonBodyLimit), requireBookingRequestID, write)
	patient.POST("/exam-scheduling/plans/:id/revisions/:revision/arrivals", maxBody(jsonBodyLimit), requireBookingRequestID, write)
	return true
}

func (t *triageUpstream) forwardExam(timeout time.Duration) app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		// Only the registered route template and validated single-segment parameters
		// can select an upstream path. The configured service origin remains fixed.
		path := c.FullPath()
		var ok bool
		path, ok = substitutePathParam(path, "id", c.Param("id"), patientRecordID.MatchString)
		if !ok {
			reply(c, errno.ErrInvalidParam, nil)
			return
		}
		revision := c.Param("revision")
		if revision != "" {
			n, err := strconv.Atoi(revision)
			if err != nil || n < 1 {
				reply(c, errno.ErrInvalidParam, nil)
				return
			}
			revision = strconv.Itoa(n)
		}
		path, ok = substitutePathParam(path, "revision", revision, func(value string) bool { return value != "" })
		if !ok || !validUpstreamPath(path) {
			reply(c, errno.ErrInvalidParam, nil)
			return
		}
		ctx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		req, err := t.newUpstreamRequest(ctx, string(c.Method()), path, string(c.Request.URI().QueryString()), bytes.NewReader(c.Request.Body()))
		if err != nil {
			reply(c, errno.ErrInternal, nil)
			return
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Patient-Id", c.GetString("sub"))
		req.Header.Set("X-Request-ID", c.GetString("request_id"))
		req.Header.Set("X-Internal-Token", t.token)
		// Never relay caller identity headers or expose service credentials to clients.
		result, status := t.callWithRequestID(req, c.GetString("request_id"))
		reply(c, status, result)
	}
}
