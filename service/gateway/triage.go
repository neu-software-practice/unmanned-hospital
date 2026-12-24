package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/bytedance/gopkg/cloud/metainfo"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/record"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type triageUpstream struct {
	base  *url.URL
	token string
	http  *http.Client
	slow  chan struct{}
}

var appointmentID = regexp.MustCompile(`^APPT_[A-Za-z0-9_-]{1,64}$`)
var patientRecordID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
var examTaskID = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)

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

func (g *Gateway) registerPatientTriage(h *server.Hertz, examJourneyEnabled bool) {
	if g.triage == nil {
		return
	}
	patient := h.Group("/v1/ai-triage", g.requireRoles(rolePatient))
	doctor := h.Group("/v1/ai-triage/doctor", g.requireRoles(roleDoctor))
	jsonLimit := maxBody(jsonBodyLimit)
	limitTriage := limitModelCalls(g.triage.slow)
	h.POST("/v1/auth/patient/wechat", jsonLimit, g.requireLoginReady, g.authPatientWechat)
	read := g.triage.forward(2 * time.Second)
	write := g.triage.forward(5 * time.Second)
	patient.GET("/slots", read)
	patient.GET("/knowledge", read)
	patient.POST("/knowledge/:id/feedback", jsonLimit, write)
	patient.GET("/medicines", read)
	patient.GET("/medicines/:id", read)
	patient.POST("/medicines/recognitions", maxBody(2*1024*1024+8192), limitTriage, g.triage.forward(20*time.Second))
	patient.POST("/medicines/questions", jsonLimit, limitTriage, g.triage.forward(20*time.Second))
	patient.PUT("/recommendations/:id/feedback", jsonLimit, write)
	patient.GET("/recommendations/feedback-candidates", read)
	patient.POST("/transcriptions", maxBody(2*1024*1024+8192), limitTriage, g.triage.forward(30*time.Second))
	patient.POST("/messages", jsonLimit, limitTriage, g.triage.forward(30*time.Second))
	patient.POST("/confirm", jsonLimit, limitTriage, g.triage.forward(30*time.Second))
	patient.GET("/appointments", read)
	patient.POST("/appointments", jsonLimit, requireBookingRequestID, write)
	patient.GET("/appointments/:id", read)
	patient.POST("/appointments/:id/cancel", jsonLimit, write)
	patient.POST("/appointments/:id/check-in", jsonLimit, write)
	doctor.GET("/appointments", read)
	doctor.GET("/appointments/:id/triage-feedback", read)
	doctor.PUT("/appointments/:id/triage-feedback", jsonLimit, write)
	doctor.GET("/knowledge", read)
	doctor.POST("/knowledge/:id/review", jsonLimit, write)
	doctor.PUT("/appointments/:id/visit-status", jsonLimit, write)

	patient.GET("/profile", read)
	patient.PUT("/profile", jsonLimit, g.requireOwnedAvatar, write)
	patient.GET("/profile/wechat", read)
	patient.POST("/profile/wechat", jsonLimit, g.triage.forward(8*time.Second))

	patient.GET("/navigation/clinic-locations", read)
	if !examJourneyEnabled {
		patient.GET("/navigation/locations", read)
	}
	patient.GET("/navigation/cost-matrix", read)
	patient.POST("/navigation/travel-cost", jsonLimit, read)
	patient.POST("/navigation/path", jsonLimit, read)
	patient.GET("/exam-queue", read)
	patient.POST("/exam-queue/:task_id/join", jsonLimit, write)

	patient.GET("/examinations", read)
	patient.GET("/examinations/:id", read)
	patient.GET("/examinations/:id/interpretation", read)
	patient.GET("/critical-values", read)
	patient.GET("/prescriptions", read)
	patient.GET("/prescriptions/:id", read)
	patient.GET("/prescriptions/:id/medication-guide", read)
	patient.POST("/prescriptions/:id/medication-guide", jsonLimit, write)
	patient.POST("/prescriptions/:id/medication-guide/print", jsonLimit, write)
	patient.GET("/outpatient-records", read)
	patient.GET("/outpatient-records/:id", read)
	patient.GET("/follow-ups/plans", read)
	patient.GET("/follow-ups/pending", read)
	patient.GET("/follow-ups/:id", read)
	patient.POST("/follow-ups/:id/submit", jsonLimit, write)

	patient.GET("/health-chat", read)
	patient.POST("/health-chat", jsonLimit, limitTriage, g.triage.forward(20*time.Second))
	patient.POST("/health-chat/:id/feedback", jsonLimit, write)
	patient.GET("/assistance", read)
	patient.POST("/assistance", jsonLimit, write)
}

func (g *Gateway) authPatientWechat(ctx context.Context, c *app.RequestContext) {
	var input struct {
		Code string `json:"code"`
	}
	if json.Unmarshal(c.Request.Body(), &input) != nil || strings.TrimSpace(input.Code) == "" || len(input.Code) > 256 {
		reply(c, errno.ErrInvalidParam.WithMsg("WeChat login code required"), nil)
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	target := g.triage.base.ResolveReference(&url.URL{Path: "/internal/wechat/login"})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target.String(), bytes.NewReader(c.Request.Body()))
	if err != nil {
		reply(c, errno.ErrInternal, nil)
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Triage-Token", g.triage.token)
	req.Header.Set("X-Request-ID", c.GetString("request_id"))
	if trace, ok := metainfo.GetPersistentValue(ctx, "traceparent"); ok {
		req.Header.Set("traceparent", trace)
	}
	result, status := g.triage.call(req)
	if status.Code != 0 {
		reply(c, status, nil)
		return
	}
	var linked struct {
		PatientID string `json:"patient_id"`
	}
	if json.Unmarshal(result, &linked) != nil || !patientRecordID.MatchString(linked.PatientID) {
		reply(c, errno.ErrInternal, nil)
		return
	}
	profile, err := invoke(ctx, time.Second, 0, g.clients.Record.GetPatientProfile, &record.GetPatientProfileReq{PatientId: linked.PatientID})
	if profileStatus := rpcStatus(profile, err); profileStatus.Code != 0 {
		reply(c, profileStatus, nil)
		return
	}
	if profile.Profile == nil || profile.Profile.PatientId != linked.PatientID {
		reply(c, errno.ErrUnauthorized, nil)
		return
	}
	token, err := g.sign(rolePatient, linked.PatientID)
	if err != nil {
		reply(c, errno.ErrInternal, nil)
		return
	}
	reply(c, errno.OK, patientAuthData{PatientID: linked.PatientID, IsInitialized: profile.Profile.IsInitialized, PatientToken: token})
}

func (g *Gateway) requireOwnedAvatar(ctx context.Context, c *app.RequestContext) {
	var body struct {
		DisplayName   string `json:"display_name"`
		Phone         string `json:"phone"`
		AvatarMediaID string `json:"avatar_media_id"`
	}
	if err := json.Unmarshal(c.Request.Body(), &body); err != nil {
		c.Abort()
		reply(c, errno.ErrInvalidParam, nil)
		return
	}
	if body.AvatarMediaID != "" && !g.owns(c.GetString("sub"), body.AvatarMediaID) {
		c.Abort()
		reply(c, errno.ErrInvalidParam.WithMsg("avatar_media_id must belong to the patient"), nil)
		return
	}
	canonical, err := json.Marshal(body)
	if err != nil {
		c.Abort()
		reply(c, errno.ErrInternal, nil)
		return
	}
	c.Request.SetBodyRaw(canonical)
	c.Next(ctx)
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
		id := c.Param("id")
		idParam := ":id"
		if strings.Contains(path, "/exam-queue/:task_id") {
			id = c.Param("task_id")
			idParam = ":task_id"
		}
		if id != "" {
			pattern := patientRecordID
			if strings.Contains(path, "/appointments/:id") {
				pattern = appointmentID
			} else if strings.Contains(path, "/exam-queue/:task_id") {
				pattern = examTaskID
			}
			if !pattern.MatchString(id) {
				reply(c, errno.ErrInvalidParam, nil)
				return
			}
			path = strings.Replace(path, idParam, id, 1)
		}
		if revision := c.Param("revision"); revision != "" {
			if _, err := strconv.Atoi(revision); err != nil {
				reply(c, errno.ErrInvalidParam, nil)
				return
			}
			path = strings.Replace(path, ":revision", revision, 1)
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
		if path == "/v1/ai-triage/transcriptions" || path == "/v1/ai-triage/medicines/recognitions" || path == "/v1/admin/medicine-knowledge/import" {
			contentType := string(c.GetHeader("Content-Type"))
			mediaType, params, err := mime.ParseMediaType(contentType)
			if err != nil || mediaType != "multipart/form-data" || params["boundary"] == "" || len(params["boundary"]) > 70 {
				reply(c, errno.ErrInvalidParam.WithMsg("send the file as multipart/form-data"), nil)
				return
			}
			req.Header.Set("Content-Type", contentType)
		} else if len(c.Request.Body()) > 0 {
			req.Header.Set("Content-Type", "application/json")
		}
		// Forward only gateway-authenticated identity and known headers.
		var identityHeader string
		switch c.GetString("role") {
		case rolePatient:
			identityHeader = "X-Patient-ID"
		case roleDoctor:
			identityHeader = "X-Doctor-ID"
		case roleScheduleAdmin:
			identityHeader = "X-Schedule-Admin-ID"
		default:
			reply(c, errno.ErrInternal, nil)
			return
		}
		req.Header.Set(identityHeader, c.GetString("sub"))
		req.Header.Set("X-Request-ID", c.GetString("request_id"))
		req.Header.Set("X-Triage-Token", t.token)
		if trace, ok := metainfo.GetPersistentValue(ctx, "traceparent"); ok {
			req.Header.Set("traceparent", trace)
		}

		// The gateway owns the public request ID and HTTP status mapping.
		result, status := t.call(req)
		reply(c, status, result)
	}
}

func (t *triageUpstream) call(req *http.Request) (json.RawMessage, errno.Errno) {
	res, err := t.http.Do(req)
	if errors.Is(err, context.DeadlineExceeded) {
		return nil, errno.ErrUpstreamTimeout
	}
	if err != nil {
		return nil, errno.ErrCacheUnavailable.WithMsg("AI triage service unavailable")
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
		return nil, errno.ErrUpstreamTimeout
	}
	if err != nil || len(body) > maxResponse || json.Unmarshal(body, &result) != nil || result.Code == nil || result.Msg == "" || len(result.Data) == 0 {
		return nil, errno.ErrCacheUnavailable.WithMsg("AI triage service response unavailable")
	}
	return result.Data, errno.Errno{Code: *result.Code, Msg: result.Msg}
}
