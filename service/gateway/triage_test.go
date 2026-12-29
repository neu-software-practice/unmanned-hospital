package gateway

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
)

func TestUpstreamRequestPinsOriginAndRejectsUntrustedPaths(t *testing.T) {
	upstream := newTriageUpstream("http://fixed.example", "test-token")
	for _, path := range []string{
		"http://evil.example/v1/ai-triage/journey",
		"//evil.example/v1/ai-triage/journey",
		"/v1/ai-triage/../admin/schedules",
		"/v1/ai-triage//evil",
		"/v1/ai-triage/%2f%2fevil",
		"/internal/wechat/login",
	} {
		if _, err := upstream.newUpstreamRequest(context.Background(), http.MethodGet, path, "", nil); err == nil {
			t.Errorf("untrusted upstream path %q was accepted", path)
		}
	}

	req, err := upstream.newUpstreamRequest(context.Background(), http.MethodGet, "/v1/ai-triage/journey", "source=patient", nil)
	if err != nil || req.URL.Scheme != "http" || req.URL.Host != "fixed.example" ||
		req.URL.Path != "/v1/ai-triage/journey" || req.URL.RawQuery != "source=patient" {
		t.Fatalf("unexpected pinned request: %#v, %v", req, err)
	}

	foreign, err := http.NewRequestWithContext(context.Background(), http.MethodGet, "http://evil.example/v1/ai-triage/journey", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, status := upstream.callWithRequestID(foreign, "req1"); status.Code == 0 {
		t.Fatal("foreign origin reached the upstream client")
	}
}

func TestTriagePinsOriginAndNeverFollowsRedirects(t *testing.T) {
	var calls, redirected atomic.Int32
	var host, path atomic.Value
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		redirected.Add(1)
		_, _ = io.WriteString(w, `{"code":0,"msg":"ok","data":{}}`)
	}))
	defer target.Close()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		host.Store(r.Host)
		path.Store(r.URL.Path)
		http.Redirect(w, r, target.URL+"/v1/ai-triage/journey", http.StatusTemporaryRedirect)
	}))
	defer upstream.Close()
	g, h, _ := setupWithConfig(t, config.GatewayConfig{JWTSecret: "test-only", TriageHTTPURL: upstream.URL, TriageInternalToken: "internal-test-only"})
	patient, err := g.sign(rolePatient, "P10001")
	if err != nil {
		t.Fatal(err)
	}

	response := ut.PerformRequest(h.Engine, http.MethodGet, "/v1/ai-triage/slots", nil,
		ut.Header{Key: "Authorization", Value: "Bearer " + patient},
		ut.Header{Key: "Host", Value: "evil.example"},
		ut.Header{Key: "X-Request-ID", Value: "req1"})
	if response.Code != http.StatusServiceUnavailable || calls.Load() != 1 || redirected.Load() != 0 {
		t.Fatal(response.Code, response.Body.String(), calls.Load(), redirected.Load())
	}
	if got, _ := host.Load().(string); got != strings.TrimPrefix(upstream.URL, "http://") {
		t.Fatalf("upstream received Host %q, want configured origin", got)
	}
	if got, _ := path.Load().(string); got != "/v1/ai-triage/slots" {
		t.Fatalf("upstream received path %q, want registered slots path", got)
	}
	for _, path := range []string{"/v1/ai-triage/../admin/schedules", "/v1/ai-triage//evil"} {
		if response := send(h, http.MethodGet, path, patient, ""); response.Code == http.StatusOK || calls.Load() != 1 {
			t.Fatalf("untrusted path %q reached upstream: %d %s", path, response.Code, response.Body.String())
		}
	}
}

func TestPatientTriageUsesGatewayIdentity(t *testing.T) {
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != http.MethodPost || r.URL.Path != "/v1/ai-triage/appointments/APPT_123/cancel" ||
			r.Header.Get("X-Patient-ID") != "P10001" || r.Header.Get("X-Request-ID") != "try-123" ||
			r.Header.Get("X-Triage-Token") != "internal-test-only" || r.Header.Get("traceparent") == "" ||
			r.Header.Get("Authorization") != "" {
			t.Error("upstream did not receive the expected request and gateway metadata")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"code":0,"msg":"ok","request_id":"upstream-id","data":{"appointment_id":"APPT_123"}}`)
	}))
	defer upstream.Close()

	g, h, _ := setupWithConfig(t, config.GatewayConfig{JWTSecret: "test-only", TriageHTTPURL: upstream.URL, TriageInternalToken: "internal-test-only"})
	patient, err := g.sign(rolePatient, "P10001")
	if err != nil {
		t.Fatal(err)
	}
	doctor, err := g.sign(roleDoctor, "DOC_001")
	if err != nil {
		t.Fatal(err)
	}
	const path = "/v1/ai-triage/appointments/APPT_123/cancel"
	if recorder := send(h, "POST", path, doctor, ""); recorder.Code != 401 || calls.Load() != 0 {
		t.Fatal("doctor role unexpectedly reached patient scheduling API")
	}
	recorder := ut.PerformRequest(h.Engine, "POST", path, nil,
		ut.Header{Key: "Authorization", Value: "Bearer " + patient},
		ut.Header{Key: "X-Patient-ID", Value: "external-value"},
		ut.Header{Key: "X-Triage-Token", Value: "external-value"},
		ut.Header{Key: "X-Request-ID", Value: "try-123"})
	var envelope struct {
		Code      int    `json:"code"`
		RequestID string `json:"request_id"`
	}
	if recorder.Code != 200 || json.Unmarshal(recorder.Body.Bytes(), &envelope) != nil || envelope.Code != 0 || envelope.RequestID != "try-123" {
		t.Fatal(recorder.Code, recorder.Body.String())
	}
	if calls.Load() != 1 {
		t.Fatalf("want one upstream call, got %d", calls.Load())
	}
}

func TestPatientTriagePreservesQueryAndBoundsFailures(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("doctor_id") != "DOC_008" || r.URL.Query().Get("date") != "2026-12-23" {
			t.Error("upstream did not receive the expected query")
		}
		_, _ = io.WriteString(w, `{"code":40902,"msg":"slot unavailable","data":null}`)
	}))
	defer upstream.Close()

	g, h, _ := setupWithConfig(t, config.GatewayConfig{JWTSecret: "test-only", TriageHTTPURL: upstream.URL, TriageInternalToken: "internal-test-only"})
	patient, err := g.sign(rolePatient, "P10001")
	if err != nil {
		t.Fatal(err)
	}
	route := "/v1/ai-triage/slots?doctor_id=DOC_008&date=2026-12-23"
	if response := send(h, "GET", route, patient, ""); response.Code != 409 || !strings.Contains(response.Body.String(), "40902") {
		t.Fatal(response.Code, response.Body.String())
	}
	upstream.Close()
	if response := send(h, "GET", route, patient, ""); response.Code != 503 || !strings.Contains(response.Body.String(), "50301") {
		t.Fatal(response.Code, response.Body.String())
	}
}

func TestPatientTriageBookingRequiresCallerRequestID(t *testing.T) {
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("X-Request-ID") != "req1" {
			t.Error("upstream booking did not receive the caller's request ID")
		}
		_, _ = io.WriteString(w, `{"code":0,"msg":"ok","data":{"appointment_id":"APPT_123","patient_id":"P1","slot_id":"SLOT_123","doctor_id":"DOC_1","doctor_name":"医生","department":"全科","date":"2027-01-01","time_slot":"AM","status":"BOOKED","registration_fee_cents":3500}}`)
	}))
	defer upstream.Close()

	g, h, _ := setupWithConfig(t, config.GatewayConfig{JWTSecret: "test-only", TriageHTTPURL: upstream.URL, TriageInternalToken: "internal-test-only"})
	patient, err := g.sign(rolePatient, "P10001")
	if err != nil {
		t.Fatal(err)
	}
	const path = "/v1/ai-triage/appointments"
	for _, id := range []string{"", "invalid key"} {
		res := ut.PerformRequest(h.Engine, "POST", path, nil,
			ut.Header{Key: "Authorization", Value: "Bearer " + patient},
			ut.Header{Key: "X-Request-ID", Value: id})
		if res.Code != 400 || calls.Load() != 0 {
			t.Fatal(res.Code, res.Body.String())
		}
	}
	res := send(h, "POST", path, patient, `{"slot_id":"SLOT_123"}`)
	if res.Code != 200 || calls.Load() != 1 {
		t.Fatal(res.Code, res.Body.String())
	}
}

func TestPatientTriageModelCapacityIsolated(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"code":0,"msg":"ok","data":{}}`)
	}))
	defer upstream.Close()

	g, h, _ := setupWithConfig(t, config.GatewayConfig{JWTSecret: "test-only", TriageHTTPURL: upstream.URL, TriageInternalToken: "internal-test-only"})
	patient, err := g.sign(rolePatient, "P1")
	if err != nil {
		t.Fatal(err)
	}
	for range cap(g.slow) {
		g.slow <- struct{}{}
	}
	if r := send(h, "POST", "/v1/ai-triage/messages", patient, `{"text":"你好"}`); r.Code != 200 {
		t.Fatal(r.Code, r.Body.String())
	}
	for range cap(g.slow) {
		<-g.slow
	}
	for range cap(g.triage.slow) {
		g.triage.slow <- struct{}{}
	}
	if r := send(h, "POST", "/v1/ai-triage/messages", patient, `{"text":"你好"}`); r.Code != 429 {
		t.Fatal(r.Code, r.Body.String())
	}
	if r := send(h, "GET", "/v1/ai-triage/slots", patient, ""); r.Code != 200 {
		t.Fatal(r.Code, r.Body.String())
	}
	if r := send(h, "POST", "/v1/consult/sessions/S1/chat", patient, `{"message":"hi"}`); r.Code != 503 ||
		!strings.Contains(r.Body.String(), "S_BUSY") {
		t.Fatal(r.Code, r.Body.String())
	}
}

func TestTriageWechatIssuesTokenForVerifiedLinkedPatient(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/internal/wechat/login" || r.Header.Get("X-Triage-Token") != "test-token" || r.Header.Get("X-Patient-ID") != "" {
			t.Error("unexpected internal WeChat login request")
		}
		var input struct {
			Code string `json:"code"`
		}
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil || input.Code != "wechat-test-code" {
			_, _ = io.WriteString(w, `{"code":40101,"msg":"unknown WeChat link","data":null}`)
			return
		}
		_, _ = io.WriteString(w, `{"code":0,"msg":"ok","data":{"patient_id":"P10001"}}`)
	}))
	defer upstream.Close()
	g, h, _ := setupWithConfig(t, config.GatewayConfig{JWTSecret: "test-only", TriageHTTPURL: upstream.URL, TriageInternalToken: "test-token"})
	const path = "/v1/auth/patient/wechat"
	if r := send(h, "POST", path, "", `{"code":"unlinked"}`); r.Code != 401 {
		t.Fatal(r.Code, r.Body.String())
	}
	r := send(h, "POST", path, "", `{"code":"wechat-test-code","patient_id":"P_CLAIMED"}`)
	var login struct{ Data patientAuthData }
	if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &login) != nil || !login.Data.IsInitialized {
		t.Fatal(r.Code, r.Body.String())
	}
	identity, ok := g.parseJWT("Bearer "+login.Data.PatientToken, []string{rolePatient})
	if !ok || identity.Subject != "P10001" {
		t.Fatal("token identity did not match the linked account")
	}
}

func TestAppointmentVisitUpdatesUseDoctorIdentity(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Doctor-ID") != "DOC_001" || r.Header.Get("X-Patient-ID") != "" {
			t.Error("visit update did not use the authenticated doctor")
		}
		_, _ = io.WriteString(w, `{"code":0,"msg":"ok","data":{"status":"IN_PROGRESS"}}`)
	}))
	defer upstream.Close()
	g, h, _ := setupWithConfig(t, config.GatewayConfig{JWTSecret: "test-only", TriageHTTPURL: upstream.URL, TriageInternalToken: "test-token"})
	patient, _ := g.sign(rolePatient, "P10001")
	doctor, _ := g.sign(roleDoctor, "DOC_001")
	const path = "/v1/ai-triage/doctor/appointments/APPT_123/visit-status"
	if r := send(h, "PUT", path, patient, `{"status":"IN_PROGRESS"}`); r.Code != 401 {
		t.Fatal(r.Code, r.Body.String())
	}
	if r := send(h, "PUT", path, doctor, `{"status":"IN_PROGRESS"}`); r.Code != 200 {
		t.Fatal(r.Code, r.Body.String())
	}
}
