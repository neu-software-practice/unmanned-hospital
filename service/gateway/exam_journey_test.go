package gateway

import (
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

func TestExamJourneyUsesRegisteredTemplateAndValidatedParams(t *testing.T) {
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != http.MethodPost || r.URL.Path != "/v1/ai-triage/exam-scheduling/plans/PLAN_1/revisions/2/arrivals" ||
			r.URL.RawQuery != "source=patient" {
			t.Errorf("unexpected exam upstream target %s %q", r.Method, r.URL.RequestURI())
		}
		_, _ = io.WriteString(w, `{"code":0,"msg":"ok","data":{"status":"ARRIVED"}}`)
	}))
	defer upstream.Close()
	t.Setenv("EXAM_SCHEDULING_HTTP_URL", upstream.URL)
	t.Setenv("EXAM_SCHEDULING_INTERNAL_TOKEN", "service-only")
	g, h, _ := setupWithConfig(t, config.GatewayConfig{JWTSecret: "test-only"})
	patient, err := g.sign(rolePatient, "P10001")
	if err != nil {
		t.Fatal(err)
	}

	response := send(h, http.MethodPost, "/v1/ai-triage/exam-scheduling/plans/PLAN_1/revisions/02/arrivals?source=patient", patient, `{}`)
	if response.Code != http.StatusOK || calls.Load() != 1 {
		t.Fatal(response.Code, response.Body.String())
	}
	for _, path := range []string{
		"/v1/ai-triage/exam-scheduling/plans/PLAN.1/revisions/2/arrivals",
		"/v1/ai-triage/exam-scheduling/plans/PLAN_1/revisions/0/arrivals",
	} {
		if response := send(h, http.MethodPost, path, patient, `{}`); response.Code != http.StatusBadRequest || calls.Load() != 1 {
			t.Fatalf("invalid path %q returned %d: %s", path, response.Code, response.Body.String())
		}
	}
}

func TestExamJourneyRejectsUpstreamRedirects(t *testing.T) {
	var redirected atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		redirected.Add(1)
		_, _ = io.WriteString(w, `{"code":0,"msg":"ok","data":{}}`)
	}))
	defer target.Close()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/v1/ai-triage/journey", http.StatusTemporaryRedirect)
	}))
	defer upstream.Close()
	t.Setenv("EXAM_SCHEDULING_HTTP_URL", upstream.URL)
	t.Setenv("EXAM_SCHEDULING_INTERNAL_TOKEN", "service-only")
	g, h, _ := setupWithConfig(t, config.GatewayConfig{JWTSecret: "test-only"})
	patient, err := g.sign(rolePatient, "P10001")
	if err != nil {
		t.Fatal(err)
	}

	response := send(h, http.MethodGet, "/v1/ai-triage/journey", patient, "")
	if response.Code != http.StatusServiceUnavailable || redirected.Load() != 0 ||
		!strings.Contains(response.Body.String(), `"code":50301`) {
		t.Fatal(response.Code, response.Body.String(), redirected.Load())
	}
}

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

func TestNavigationDirectoriesKeepTheirOwnUpstreams(t *testing.T) {
	clinic := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/ai-triage/navigation/clinic-locations" && r.URL.Path != "/v1/ai-triage/navigation/locations" {
			t.Errorf("unexpected clinic path %q", r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"code":0,"msg":"ok","data":[{"location_id":"lobby"}]}`)
	}))
	defer clinic.Close()
	exam := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/ai-triage/navigation/locations" {
			t.Errorf("unexpected exam path %q", r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"code":0,"msg":"ok","data":{"locations":[{"id":"lobby"}],"navigation_cost_version":"v1"}}`)
	}))
	defer exam.Close()

	for _, tc := range []struct {
		name, examURL, examToken, expectedLocations string
	}{
		{"clinic only", "", "", `[{"location_id":"lobby"}]`},
		{"both services", exam.URL, "exam-only", `{"locations":[{"id":"lobby"}],"navigation_cost_version":"v1"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("EXAM_SCHEDULING_HTTP_URL", tc.examURL)
			t.Setenv("EXAM_SCHEDULING_INTERNAL_TOKEN", tc.examToken)
			g, h, _ := setupWithConfig(t, config.GatewayConfig{
				JWTSecret: "test-only", TriageHTTPURL: clinic.URL, TriageInternalToken: "clinic-only",
			})
			patient, err := g.sign(rolePatient, "P10001")
			if err != nil {
				t.Fatal(err)
			}
			for _, route := range []struct{ path, expected string }{
				{"/v1/ai-triage/navigation/locations", tc.expectedLocations},
				{"/v1/ai-triage/navigation/clinic-locations", `[{"location_id":"lobby"}]`},
			} {
				response := send(h, "GET", route.path, patient, "")
				var body struct{ Data json.RawMessage }
				if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
					t.Fatal(err)
				}
				if response.Code != 200 || string(body.Data) != route.expected {
					t.Fatalf("%s returned %d: %s", route.path, response.Code, response.Body.String())
				}
			}
		})
	}
}
