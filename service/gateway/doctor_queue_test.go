package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
)

func TestDoctorAppointmentQueueUsesAuthenticatedDoctor(t *testing.T) {
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != http.MethodGet || r.URL.Path != "/v1/ai-triage/doctor/appointments" ||
			r.URL.Query().Get("date") != "2026-12-23" || r.URL.Query().Get("time_slot") != "AM" ||
			r.URL.Query().Get("waiting_only") != "true" || r.Header.Get("X-Doctor-ID") != "DOC_001" {
			t.Error("unexpected upstream doctor queue request")
		}
		_, _ = io.WriteString(w, `{"code":0,"msg":"ok","data":{"appointments":[]}}`)
	}))
	defer upstream.Close()

	g, h, _ := setupWithConfig(t, config.GatewayConfig{
		JWTSecret: "test-only", TriageHTTPURL: upstream.URL, TriageInternalToken: "internal-test-only",
	})
	patient, err := g.sign(rolePatient, "P10001")
	if err != nil {
		t.Fatal(err)
	}
	doctor, err := g.sign(roleDoctor, "DOC_001")
	if err != nil {
		t.Fatal(err)
	}
	const path = "/v1/ai-triage/doctor/appointments?date=2026-12-23&time_slot=AM&waiting_only=true"
	if res := send(h, "GET", path, patient, ""); res.Code != http.StatusUnauthorized || calls.Load() != 0 {
		t.Fatal(res.Code, res.Body.String())
	}
	res := ut.PerformRequest(h.Engine, "GET", path, nil,
		ut.Header{Key: "Authorization", Value: "Bearer " + doctor},
		ut.Header{Key: "X-Doctor-ID", Value: "DOC_002"})
	if res.Code != http.StatusOK || calls.Load() != 1 {
		t.Fatal(res.Code, res.Body.String())
	}
}

func TestPatientNavigationAndExamQueueUseAuthenticatedPatient(t *testing.T) {
	var navigationCalls, queueCalls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/ai-triage/navigation/path":
			navigationCalls.Add(1)
		case "/v1/ai-triage/exam-queue/EXAM_DEMO_CT/join":
			queueCalls.Add(1)
		default:
			t.Errorf("unexpected triage route: %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("X-Patient-ID") != "P10001" || r.Header.Get("X-Triage-Token") != "internal-test-only" {
			t.Error("expected gateway-authenticated patient identity and internal token")
		}
		_, _ = io.WriteString(w, `{"code":0,"msg":"ok","data":{}}`)
	}))
	defer upstream.Close()

	g, h, _ := setupWithConfig(t, config.GatewayConfig{
		JWTSecret: "test-only", TriageHTTPURL: upstream.URL, TriageInternalToken: "internal-test-only",
	})
	patient, err := g.sign(rolePatient, "P10001")
	if err != nil {
		t.Fatal(err)
	}
	path := "/v1/ai-triage/navigation/path"
	if response := send(h, "POST", path, patient, `{"from_location_id":"lobby","to_location_id":"ct","objective":"TIME"}`); response.Code != 200 {
		t.Fatal(response.Code, response.Body.String())
	}
	path = "/v1/ai-triage/exam-queue/EXAM_DEMO_CT/join"
	if response := send(h, "POST", path, patient, `{}`); response.Code != 200 {
		t.Fatal(response.Code, response.Body.String())
	}
	if navigationCalls.Load() != 1 || queueCalls.Load() != 1 {
		t.Fatalf("expected one forwarded navigation and queue request, got %d and %d", navigationCalls.Load(), queueCalls.Load())
	}
}
