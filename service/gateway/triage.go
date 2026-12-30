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

// ai-triage shares 40s across model calls. Leave room for validation and the response.
const modelRequestTimeout = 45 * time.Second

type triageUpstream struct {
	base  *url.URL
	token string
	http  *http.Client
	slow  chan struct{}
}

var appointmentID = regexp.MustCompile(`^APPT_[A-Za-z0-9_-]{1,64}$`)
var encounterID = regexp.MustCompile(`^ENC_[A-Za-z0-9_-]{1,60}$`)
var patientRecordID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
var examTaskID = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)
var errUnsafeUpstreamURL = errors.New("unsafe upstream URL")

func substitutePathParam(path, name, value string, valid func(string) bool) (string, bool) {
	token := ":" + name
	switch strings.Count(path, token) {
	case 0:
		return path, value == ""
	case 1:
		if !valid(value) {
			return "", false
		}
		return strings.Replace(path, token, value, 1), true
	default:
		return "", false
	}
}

func validUpstreamPath(path string) bool {
	if path == "" || path[0] != '/' || strings.Contains(path, "//") {
		return false
	}
	if !strings.HasPrefix(path, "/v1/ai-triage/") && !strings.HasPrefix(path, "/v1/admin/") {
		return false
	}
	if strings.ContainsAny(path, "\\?#:%") {
		return false
	}
	for _, segment := range strings.Split(path, "/") {
		if segment == "." || segment == ".." {
			return false
		}
	}
	for i := 0; i < len(path); i++ {
		if path[i] < 0x20 || path[i] == 0x7f {
			return false
		}
	}
	return true
}

func (t *triageUpstream) newUpstreamRequest(ctx context.Context, method, path, query string, body io.Reader) (*http.Request, error) {
	if t == nil || t.base == nil || !validUpstreamPath(path) {
		return nil, errUnsafeUpstreamURL
	}
	target := &url.URL{Scheme: t.base.Scheme, Host: t.base.Host, Path: path, RawQuery: query}
	if (target.Scheme != "http" && target.Scheme != "https") || target.Scheme != t.base.Scheme ||
		target.Host == "" || target.Host != t.base.Host || target.User != nil || target.Opaque != "" || target.Fragment != "" {
		return nil, errUnsafeUpstreamURL
	}
	return http.NewRequestWithContext(ctx, method, target.String(), body)
}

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
	patient.POST("/medicines/recognitions", maxBody(2*1024*1024+8192), limitTriage, g.triage.forward(modelRequestTimeout))
	patient.POST("/medicines/questions", jsonLimit, limitTriage, g.triage.forward(modelRequestTimeout))
	patient.PUT("/recommendations/:id/feedback", jsonLimit, write)
	patient.GET("/recommendations/feedback-candidates", read)
	patient.POST("/transcriptions", maxBody(2*1024*1024+8192), limitTriage, g.triage.forward(30*time.Second))
	patient.POST("/messages", jsonLimit, limitTriage, g.triage.forward(modelRequestTimeout))
	patient.POST("/confirm", jsonLimit, limitTriage, g.triage.forward(modelRequestTimeout))
	patient.GET("/appointments", read)
	patient.POST("/appointments", jsonLimit, requireBookingRequestID, write)
	patient.GET("/appointments/:id", read)
	patient.POST("/appointments/:id/cancel", jsonLimit, write)
	patient.POST("/appointments/:id/check-in", jsonLimit, write)
	patient.GET("/appointments/:id/queue", read)
	patient.GET("/appointments/:id/queue/events", g.triage.queueEvents)
	patient.GET("/appointments/:id/previsit", read)
	patient.PUT("/appointments/:id/previsit", jsonLimit, write)
	patient.POST("/appointments/:id/previsit/suggest", jsonLimit, limitTriage, g.triage.forward(modelRequestTimeout))
	doctor.GET("/encounters/:id/previsit", read)
	doctor.GET("/appointments", read)
	doctor.POST("/appointments/:id/start", jsonLimit, write)
	doctor.GET("/call-queue", read)
	doctor.POST("/appointments/:id/call", jsonLimit, write)
	doctor.POST("/appointments/:id/skip", jsonLimit, write)
	doctor.POST("/appointments/:id/requeue", jsonLimit, write)
	doctor.POST("/call-next", jsonLimit, requireBookingRequestID, write)
	doctor.PUT("/appointments/:id/visit-status", jsonLimit, write)
	doctor.GET("/encounters/:id", read)
	doctor.GET("/encounters/:id/chart", g.encounterChart)
	doctor.PUT("/encounters/:id/draft", jsonLimit, write)
	doctor.POST("/encounters/:id/sign", jsonLimit, g.signEncounter, write)
	doctor.POST("/encounters/:id/withdraw", jsonLimit, g.withdrawPrescription, write)
	doctor.POST("/encounters/:id/reissue", jsonLimit, g.reissuePrescription, write)
	doctor.GET("/encounters/:id/order-status", g.doctorOrderStatus)
	doctor.POST("/encounters/:id/completions", jsonLimit, g.encounterCompletions)
	doctor.POST("/encounters/:id/assist", jsonLimit, limitTriage, g.triage.forward(modelRequestTimeout))
	doctor.GET("/exam-catalog", read)
	doctor.GET("/encounters/:id/exams", read)
	doctor.POST("/encounters/:id/exams", jsonLimit, requireBookingRequestID, write)
	doctor.GET("/exam-orders", read)
	doctor.POST("/exam-orders/:id/cancel", jsonLimit, g.cancelExamOrder)
	doctor.POST("/exam-orders/:id/review", jsonLimit, write)
	patient.GET("/exam-orders", read)
	patient.GET("/exam-orders/:id", read)
	patient.POST("/exam-orders/:id/pay", jsonLimit, g.payExamOrder)
	g.registerLab(h, read, write)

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
	patient.POST("/health-chat", jsonLimit, limitTriage, g.triage.forward(modelRequestTimeout))
	patient.POST("/health-chat/:id/feedback", jsonLimit, write)
	patient.GET("/assistance", read)
	patient.POST("/assistance", jsonLimit, write)
}

func (t *triageUpstream) queueEvents(ctx context.Context, c *app.RequestContext) {
	appointment := c.Param("id")
	if !appointmentID.MatchString(appointment) {
		reply(c, errno.ErrInvalidParam, nil)
		return
	}
	path := "/v1/ai-triage/appointments/" + appointment + "/queue/events"
	req, err := t.newUpstreamRequest(ctx, http.MethodGet, path, "", nil)
	if err != nil {
		reply(c, errno.ErrInternal, nil)
		return
	}
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("X-Triage-Token", t.token)
	req.Header.Set("X-Patient-ID", c.GetString("sub"))
	if id := c.GetString("request_id"); id != "" {
		req.Header.Set("X-Request-ID", id)
	}
	res, err := t.http.Do(req)
	if err != nil {
		reply(c, errno.ErrCacheUnavailable.WithMsg("AI triage service unavailable"), nil)
		return
	}
	if res.StatusCode < http.StatusOK || res.StatusCode >= http.StatusMultipleChoices {
		res.Body.Close()
		reply(c, errno.ErrUnauthorized, nil)
		return
	}
	c.SetStatusCode(res.StatusCode)
	c.Response.Header.Set("Content-Type", "text/event-stream")
	c.Response.Header.Set("Cache-Control", "no-cache, no-transform")
	c.Response.Header.Set("X-Accel-Buffering", "no")
	c.SetBodyStream(res.Body, -1)
}

// The treating doctor may read a patient's chart only during this encounter.
// Resolve the patient from the trusted detail response, never from caller input.
func (g *Gateway) activeChart(ctx context.Context, c *app.RequestContext) (*record.MedicalRecordSummary, errno.Errno) {
	encounter, status := g.doctorEncounter(ctx, c)
	if status.Code != 0 {
		return nil, status
	}
	if encounter.Status != "IN_PROGRESS" {
		return nil, errno.ErrUnauthorized
	}
	chart, err := invoke(ctx, 500*time.Millisecond, 0, g.clients.Record.GetPatientMedicalRecord,
		&record.GetPatientMedicalRecordReq{PatientId: encounter.PatientID})
	if status := rpcStatus(chart, err); status.Code != 0 {
		return nil, status
	}
	if chart.Record == nil || chart.Record.PatientId != encounter.PatientID {
		return nil, errno.ErrInternal
	}
	return chart.Record, errno.OK
}

func (g *Gateway) encounterChart(ctx context.Context, c *app.RequestContext) {
	chart, status := g.activeChart(ctx, c)
	if status.Code != 0 {
		reply(c, status, nil)
		return
	}
	reply(c, errno.OK, map[string]*record.MedicalRecordSummary{"record": chart})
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
	result, status := g.triage.call(req, c.GetString("request_id"))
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
		reply(c, errno.ErrInvalidParam.WithMsg("valid X-Request-ID required"), nil)
		return
	}
	c.Next(ctx)
}

func (t *triageUpstream) forward(timeout time.Duration) app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		// Use only the registered route template and validated single-segment parameters.
		path := c.FullPath()
		id := c.Param("id")
		idName := "id"
		pattern := patientRecordID
		if strings.Contains(path, "/exam-queue/:task_id") {
			id = c.Param("task_id")
			idName = "task_id"
			pattern = examTaskID
		}
		if strings.Contains(path, "/appointments/:id") {
			pattern = appointmentID
		} else if strings.Contains(path, "/encounters/:id") {
			pattern = encounterID
		}
		var ok bool
		path, ok = substitutePathParam(path, idName, id, pattern.MatchString)
		if !ok {
			reply(c, errno.ErrInvalidParam, nil)
			return
		}
		revision := c.Param("revision")
		path, ok = substitutePathParam(path, "revision", revision, func(value string) bool {
			_, err := strconv.Atoi(value)
			return err == nil
		})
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
		case roleLab:
			identityHeader = "X-Lab-ID"
		case roleScheduleAdmin:
			identityHeader = "X-Schedule-Admin-ID"
		default:
			reply(c, errno.ErrInternal, nil)
			return
		}
		req.Header.Set(identityHeader, c.GetString("sub"))

		// The gateway owns the public request ID and HTTP status mapping.
		result, status := t.call(req, c.GetString("request_id"))
		reply(c, status, result)
	}
}

func (t *triageUpstream) call(req *http.Request, id string) (json.RawMessage, errno.Errno) {
	req.Header.Set("X-Triage-Token", t.token)
	return t.callWithRequestID(req, id)
}

func (t *triageUpstream) callWithRequestID(req *http.Request, id string) (json.RawMessage, errno.Errno) {
	if req == nil || t == nil || t.base == nil || req.URL == nil || (req.URL.Scheme != "http" && req.URL.Scheme != "https") ||
		req.URL.Scheme != t.base.Scheme || req.URL.Host != t.base.Host || req.URL.User != nil ||
		req.URL.Opaque != "" || req.URL.Fragment != "" || req.URL.Path == "" || req.URL.Path[0] != '/' ||
		strings.HasPrefix(req.URL.Path, "//") || strings.Contains(req.URL.Path, "\\") ||
		(req.Host != "" && req.Host != t.base.Host) {
		return nil, errno.ErrInternal
	}
	req.Header.Set("X-Request-ID", id)
	if trace, ok := metainfo.GetPersistentValue(req.Context(), "traceparent"); ok {
		req.Header.Set("traceparent", trace)
	}
	res, err := t.http.Do(req) //nolint:gosec // origin is pinned to the configured t.base above and redirects are disabled
	if errors.Is(err, context.DeadlineExceeded) {
		return nil, errno.ErrUpstreamTimeout
	}
	if err != nil {
		return nil, errno.ErrCacheUnavailable.WithMsg("AI triage service unavailable")
	}
	defer res.Body.Close()

	const maxResponse = 4 << 20
	body, err := io.ReadAll(io.LimitReader(res.Body, maxResponse+1))
	var result struct {
		Code *int32          `json:"code"`
		Msg  string          `json:"msg"`
		Data json.RawMessage `json:"data"`
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return nil, errno.ErrUpstreamTimeout
	}
	if err != nil || len(body) > maxResponse || json.Unmarshal(body, &result) != nil || result.Code == nil || result.Msg == "" || len(result.Data) == 0 ||
		(*result.Code == 0 && (res.StatusCode < 200 || res.StatusCode >= 300)) {
		return nil, errno.ErrCacheUnavailable.WithMsg("AI triage service response unavailable")
	}
	return result.Data, errno.Errno{Code: *result.Code, Msg: result.Msg}
}
