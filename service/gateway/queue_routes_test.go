package gateway

import (
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
)

type queueUpstream struct {
	t         *testing.T
	requestID string
	calls     atomic.Int32
}

func (u *queueUpstream) RoundTrip(r *http.Request) (*http.Response, error) {
	u.calls.Add(1)
	if r.Header.Get("X-Request-ID") != u.requestID || r.Header.Get("X-Triage-Token") != "internal-test-only" ||
		r.Header.Get("Authorization") != "" {
		u.t.Error("queue request did not preserve gateway metadata")
	}
	switch {
	case strings.HasPrefix(r.URL.Path, "/v1/ai-triage/lab/"):
		if r.Header.Get("X-Lab-ID") != "LAB_001" || r.Header.Get("X-Doctor-ID") != "" || r.Header.Get("X-Patient-ID") != "" {
			u.t.Error("lab request did not use only the station identity")
		}
	case strings.HasPrefix(r.URL.Path, "/v1/ai-triage/doctor/"):
		if r.Header.Get("X-Doctor-ID") != "DOC_001" || r.Header.Get("X-Lab-ID") != "" || r.Header.Get("X-Patient-ID") != "" {
			u.t.Error("doctor request did not use only the doctor identity")
		}
	default:
		if r.Header.Get("X-Patient-ID") != "P10001" || r.Header.Get("X-Doctor-ID") != "" || r.Header.Get("X-Lab-ID") != "" {
			u.t.Error("patient request did not use only the patient identity")
		}
	}
	body := `{"code":0,"msg":"ok","data":{}}`
	if strings.HasSuffix(r.URL.Path, "/queue/events") {
		if r.Header.Get("Accept") != "text/event-stream" {
			u.t.Error("queue event stream request did not request SSE")
		}
		body = "event: called\ndata: APPT_123\n\n"
	}
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}, nil
}

func TestQueueRoutesEnforceRolesAndForwardIdentity(t *testing.T) {
	upstream := &queueUpstream{t: t, requestID: "queue-req"}
	g, h, _ := setupWithConfig(t, config.GatewayConfig{
		JWTSecret: "test-only", TriageHTTPURL: "http://triage.internal", TriageInternalToken: "internal-test-only", LabToken: "lab-secret",
	})
	g.triage.http.Transport = upstream
	patient, err := g.sign(rolePatient, "P10001")
	if err != nil {
		t.Fatal(err)
	}
	doctor, err := g.sign(roleDoctor, "DOC_001")
	if err != nil {
		t.Fatal(err)
	}
	request := func(method, path, token, requestID string) *ut.ResponseRecorder {
		return ut.PerformRequest(h.Engine, method, path, nil,
			ut.Header{Key: "Authorization", Value: "Bearer " + token},
			ut.Header{Key: "X-Patient-ID", Value: "spoofed"},
			ut.Header{Key: "X-Doctor-ID", Value: "spoofed"},
			ut.Header{Key: "X-Lab-ID", Value: "spoofed"},
			ut.Header{Key: "X-Triage-Token", Value: "spoofed"},
			ut.Header{Key: "X-Request-ID", Value: requestID})
	}

	patientPath := "/v1/ai-triage/appointments/APPT_123/queue"
	if res := request(http.MethodGet, patientPath, doctor, "queue-req"); res.Code != http.StatusUnauthorized || upstream.calls.Load() != 0 {
		t.Fatal("doctor reached the patient queue", res.Code, res.Body.String())
	}
	if res := request(http.MethodGet, patientPath, patient, "queue-req"); res.Code != http.StatusOK || upstream.calls.Load() != 1 {
		t.Fatal(res.Code, res.Body.String())
	}
	streamPath := patientPath + "/events"
	if res := request(http.MethodGet, streamPath, doctor, "queue-req"); res.Code != http.StatusUnauthorized || upstream.calls.Load() != 1 {
		t.Fatal("doctor reached the patient call event stream", res.Code, res.Body.String())
	}
	if res := request(http.MethodGet, streamPath, patient, "queue-req"); res.Code != http.StatusOK ||
		!strings.Contains(res.Body.String(), "event: called") || upstream.calls.Load() != 2 {
		t.Fatal("patient SSE stream was not forwarded", res.Code, res.Body.String())
	}

	for _, route := range []struct{ method, path string }{
		{http.MethodGet, "/v1/ai-triage/doctor/call-queue"},
		{http.MethodPost, "/v1/ai-triage/doctor/appointments/APPT_123/call"},
		{http.MethodPost, "/v1/ai-triage/doctor/appointments/APPT_123/skip"},
		{http.MethodPost, "/v1/ai-triage/doctor/appointments/APPT_123/requeue"},
		{http.MethodPost, "/v1/ai-triage/doctor/call-next"},
	} {
		before := upstream.calls.Load()
		if res := request(route.method, route.path, patient, "queue-req"); res.Code != http.StatusUnauthorized || upstream.calls.Load() != before {
			t.Fatalf("patient reached %s", route.path)
		}
		if res := request(route.method, route.path, doctor, "queue-req"); res.Code != http.StatusOK || upstream.calls.Load() != before+1 {
			t.Fatalf("%s: %d %s", route.path, res.Code, res.Body.String())
		}
	}

	for _, path := range []string{
		"/v1/ai-triage/lab/exam-orders/EXAM_123/call",
		"/v1/ai-triage/lab/exam-orders/EXAM_123/perform",
	} {
		before := upstream.calls.Load()
		for _, token := range []string{patient, doctor} {
			if res := request(http.MethodPost, path, token, "queue-req"); res.Code != http.StatusUnauthorized || upstream.calls.Load() != before {
				t.Fatalf("non-lab role reached %s", path)
			}
		}
		if res := request(http.MethodPost, path, "lab-secret", "queue-req"); res.Code != http.StatusOK || upstream.calls.Load() != before+1 {
			t.Fatalf("%s: %d %s", path, res.Code, res.Body.String())
		}
	}
}

func TestDoctorCallNextRequiresCallerRequestID(t *testing.T) {
	upstream := &queueUpstream{t: t, requestID: "call-next-123"}
	g, h, _ := setupWithConfig(t, config.GatewayConfig{
		JWTSecret: "test-only", TriageHTTPURL: "http://triage.internal", TriageInternalToken: "internal-test-only",
	})
	g.triage.http.Transport = upstream
	doctor, err := g.sign(roleDoctor, "DOC_001")
	if err != nil {
		t.Fatal(err)
	}
	const path = "/v1/ai-triage/doctor/call-next"
	for _, id := range []string{"", "invalid key"} {
		res := ut.PerformRequest(h.Engine, http.MethodPost, path, nil,
			ut.Header{Key: "Authorization", Value: "Bearer " + doctor},
			ut.Header{Key: "X-Request-ID", Value: id})
		if res.Code != http.StatusBadRequest || upstream.calls.Load() != 0 {
			t.Fatal(res.Code, res.Body.String())
		}
	}
	res := ut.PerformRequest(h.Engine, http.MethodPost, path, nil,
		ut.Header{Key: "Authorization", Value: "Bearer " + doctor},
		ut.Header{Key: "X-Request-ID", Value: "call-next-123"})
	if res.Code != http.StatusOK || upstream.calls.Load() != 1 {
		t.Fatal(res.Code, res.Body.String())
	}
}
