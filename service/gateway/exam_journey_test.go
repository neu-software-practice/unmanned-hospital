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

func TestExamJourneyUsesAuthenticatedIdentity(t *testing.T) {
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/v1/ai-triage/journey/completions" || r.Header.Get("X-Patient-Id") != "P10001" || r.Header.Get("X-Request-ID") != "complete-123" || r.Header.Get("X-Internal-Token") != "service-only" || r.Header.Get("Authorization") != "" {
			t.Error("exam upstream received untrusted metadata")
		}
		_, _ = io.WriteString(w, `{"code":0,"msg":"ok","data":{"status":"COMPLETED"}}`)
	}))
	defer upstream.Close()
	t.Setenv("EXAM_SCHEDULING_HTTP_URL", upstream.URL)
	t.Setenv("EXAM_SCHEDULING_INTERNAL_TOKEN", "service-only")
	g, h, _ := setupWithConfig(t, config.GatewayConfig{JWTSecret: "test-only"})
	patient, err := g.sign(rolePatient, "P10001")
	if err != nil {
		t.Fatal(err)
	}
	doctor, err := g.sign(roleDoctor, "D1")
	if err != nil {
		t.Fatal(err)
	}
	const path = "/v1/ai-triage/journey/completions"
	if response := send(h, "POST", path, doctor, ""); response.Code != 401 || calls.Load() != 0 {
		t.Fatal("doctor reached patient exam route")
	}
	response := ut.PerformRequest(h.Engine, "POST", path, nil,
		ut.Header{Key: "Authorization", Value: "Bearer " + patient},
		ut.Header{Key: "X-Patient-Id", Value: "someone-else"},
		ut.Header{Key: "X-Internal-Token", Value: "caller-token"},
		ut.Header{Key: "X-Request-ID", Value: "complete-123"})
	if response.Code != 200 || calls.Load() != 1 {
		t.Fatal(response.Code, response.Body.String())
	}
}

func TestExamJourneyDisabledWithoutConfiguration(t *testing.T) {
	t.Setenv("EXAM_SCHEDULING_HTTP_URL", "")
	t.Setenv("EXAM_SCHEDULING_INTERNAL_TOKEN", "")
	g, h, _ := setupWithConfig(t, config.GatewayConfig{JWTSecret: "test-only"})
	patient, err := g.sign(rolePatient, "P10001")
	if err != nil {
		t.Fatal(err)
	}
	if response := send(h, "GET", "/v1/ai-triage/journey", patient, ""); response.Code != 404 {
		t.Fatal(response.Code)
	}
}
