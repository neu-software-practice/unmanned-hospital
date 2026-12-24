package gateway

import (
	"bytes"
	"context"
	"net/http"
	"os"
	"strconv"
	"strings"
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
		path := c.FullPath()
		if id := c.Param("id"); id != "" {
			if !patientRecordID.MatchString(id) {
				reply(c, errno.ErrInvalidParam, nil)
				return
			}
			path = strings.Replace(path, ":id", id, 1)
		}
		if revision := c.Param("revision"); revision != "" {
			n, err := strconv.Atoi(revision)
			if err != nil || n < 1 {
				reply(c, errno.ErrInvalidParam, nil)
				return
			}
			path = strings.Replace(path, ":revision", strconv.Itoa(n), 1)
		}
		target := *t.base
		target.Path, target.RawQuery = path, string(c.Request.URI().QueryString())
		ctx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, string(c.Method()), target.String(), bytes.NewReader(c.Request.Body()))
		if err != nil {
			reply(c, errno.ErrInternal, nil)
			return
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Patient-Id", c.GetString("sub"))
		req.Header.Set("X-Request-ID", c.GetString("request_id"))
		req.Header.Set("X-Internal-Token", t.token)
		// Never relay caller identity headers or expose service credentials to clients.
		result, status := t.call(req)
		reply(c, status, result)
	}
}
