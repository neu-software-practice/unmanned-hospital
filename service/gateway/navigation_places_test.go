package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNavigationPlaceContentRoutesKeepPatientAndAdminRoles(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/admin/navigation-places" {
			if r.Header.Get("X-Schedule-Admin-ID") != "scheduler" {
				t.Error("administrator identity missing")
			}
			if r.Method == http.MethodPut {
				body, _ := io.ReadAll(r.Body)
				if !strings.Contains(string(body), "model:demo-2-32") {
					t.Error("preview ID was not preserved in the request body")
				}
			}
		} else if r.URL.Path != "/v1/ai-triage/navigation/place-descriptions" || r.Header.Get("X-Patient-ID") != "P10001" {
			t.Errorf("unexpected content request: %s", r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"code":0,"msg":"ok","data":{"items":[]}}`)
	}))
	defer upstream.Close()
	g, h, _ := setupWithConfig(t, testScheduleConfig(t, upstream.URL))
	patient, _ := g.sign(rolePatient, "P10001")
	admin, _ := g.sign(roleScheduleAdmin, "scheduler")
	for _, request := range []struct{ method, path, token, body string }{
		{"GET", "/v1/ai-triage/navigation/place-descriptions", patient, ""},
		{"GET", "/v1/admin/navigation-places", admin, ""},
		{"PUT", "/v1/admin/navigation-places", admin, `{"id":"model:demo-2-32","description":"用途","version":0}`},
	} {
		if response := send(h, request.method, request.path, request.token, request.body); response.Code != 200 {
			t.Fatal(response.Code, response.Body.String())
		}
	}
	if response := send(h, "PUT", "/v1/admin/navigation-places", patient, `{}`); response.Code != 401 {
		t.Fatal(response.Code)
	}
}
