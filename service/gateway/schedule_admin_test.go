package gateway

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/cloudwego/kitex/client/callopt"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/record"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"golang.org/x/crypto/bcrypt"
)

const scheduleLoginPath = "/v1/auth/schedule-admin/login"

func testScheduleConfig(t *testing.T, upstreamURL string) config.GatewayConfig {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte("test-password"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	return config.GatewayConfig{
		JWTSecret: "test-only", AdminToken: "ops", TriageHTTPURL: upstreamURL, TriageInternalToken: "internal-test-only",
		ScheduleAdminUsername: "scheduler", ScheduleAdminPasswordHash: string(hash),
	}
}

func TestScheduleAdminCredentialsAndRoles(t *testing.T) {
	_, disabled, _ := setup(t)
	if response := send(disabled, "POST", scheduleLoginPath, "", `{}`); response.Code != 404 {
		t.Fatal(response.Code, response.Body.String())
	}
	if response := send(disabled, "GET", "/v1/admin/doctors", "", ""); response.Code != 404 {
		t.Fatal(response.Code, response.Body.String())
	}

	g, h, _ := setupWithConfig(t, testScheduleConfig(t, "http://127.0.0.1:1"))
	for _, credentials := range []string{
		`{"username":"scheduler","password":"incorrect"}`,
		`{"username":"someone-else","password":"test-password"}`,
	} {
		if response := send(h, "POST", scheduleLoginPath, "", credentials); response.Code != 401 {
			t.Fatal(response.Code, response.Body.String())
		}
	}
	response := send(h, "POST", scheduleLoginPath, "", `{"username":"scheduler","password":"test-password"}`)
	if response.Code != 200 || field(t, response, "admin_id") != "scheduler" {
		t.Fatal(response.Code, response.Body.String())
	}
	token := field(t, response, "admin_token")
	if claims, ok := g.parseJWT("Bearer "+token, []string{roleScheduleAdmin}); !ok || claims.Subject != "scheduler" {
		t.Fatal("expected a scheduling-scoped JWT for the configured account")
	}
	forbidden := []string{"", "ops"}
	for _, role := range []string{rolePatient, roleDoctor, roleScheduleAdmin} {
		signed, err := g.sign(role, "wrong-subject")
		if err != nil {
			t.Fatal(err)
		}
		forbidden = append(forbidden, signed)
	}
	for _, credential := range forbidden {
		if r := send(h, "GET", "/v1/admin/doctors", credential, ""); r.Code != 401 {
			t.Fatal(r.Code, r.Body.String())
		}
	}
	if r := send(h, "GET", "/v1/admin/doctors", token, ""); r.Code != 200 {
		t.Fatal(r.Code, r.Body.String())
	}
	if r := send(g.Admin(":8090"), "POST", "/admin/cache/warmup", token, `{}`); r.Code != 401 {
		t.Fatal(r.Code, r.Body.String())
	}
}

type scheduleTestDirectory struct {
	records
	t     *testing.T
	calls atomic.Int32
}

func (d *scheduleTestDirectory) ListDoctors(_ context.Context, query *record.ListDoctorsReq, _ ...callopt.Option) (*record.ListDoctorsResp, error) {
	d.calls.Add(1)
	if query.OnlineOnly {
		d.t.Error("scheduling must include offline doctors")
	}
	return &record.ListDoctorsResp{Base: errno.OkBaseResp(), Doctors: []*record.DoctorInfoDTO{
		{DoctorId: "D1", Name: "顾宁", Department: "全科"},
		{DoctorId: "D2", Name: "宋允", Department: "全科"},
		{DoctorId: "D3", Name: "刘瑜", Department: "外科"},
	}}, nil
}

func TestScheduleDraftUsesDirectoryAndTrustedIdentity(t *testing.T) {
	var upstreamCalls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamCalls.Add(1)
		if r.Method != "POST" || r.URL.Path != "/v1/admin/schedules/draft" || r.Header.Get("X-Schedule-Admin-ID") != "scheduler" ||
			r.Header.Get("X-Triage-Token") != "internal-test-only" || r.Header.Get("X-Request-ID") != "schedule-test" ||
			r.Header.Get("Authorization") != "" || r.Header.Get("X-Patient-ID") != "" || r.Header.Get("X-Doctor-ID") != "" {
			t.Error("unexpected upstream route or identity")
		}
		var draft struct {
			scheduleDraftInput
			Doctors []scheduleDoctor `json:"doctors"`
		}
		if err := json.NewDecoder(r.Body).Decode(&draft); err != nil {
			t.Error(err)
		} else if draft.WeekStart != "2026-12-21" || draft.Department != "全科" || draft.RuleText != "每场号源10" ||
			draft.Revision == nil || *draft.Revision != 1 || !slices.Equal(draft.CandidateDoctorIDs, []string{"D2", "D1"}) ||
			!slices.Equal(draft.Doctors, []scheduleDoctor{{DoctorID: "D2", Name: "宋允"}, {DoctorID: "D1", Name: "顾宁"}}) {
			t.Errorf("unexpected canonical draft: %+v", draft)
		}
		_, _ = io.WriteString(w, `{"code":0,"msg":"ok","data":{"schedule":null,"issues":["conflict"]}}`)
	}))
	defer upstream.Close()

	g, _, _ := setupWithConfig(t, testScheduleConfig(t, upstream.URL))
	directory := &scheduleTestDirectory{t: t}
	g.clients.Record = directory
	h := g.Public(":8080")
	token, err := g.sign(roleScheduleAdmin, "scheduler")
	if err != nil {
		t.Fatal(err)
	}
	if r := send(h, "GET", "/v1/admin/doctors?online_only=true", token, ""); r.Code != 200 || !strings.Contains(r.Body.String(), `"doctor_id":"D3"`) || directory.calls.Load() != 1 {
		t.Fatal(r.Code, r.Body.String())
	}
	const path = "/v1/admin/schedules/draft"
	for _, ids := range []string{`[]`, `["D3"]`, `["D1","D1"]`, `["absent"]`} {
		body := `{"week_start":"2026-12-21","department":"全科","candidate_doctor_ids":` + ids + `,"rule_text":"每场号源10"}`
		if r := send(h, "POST", path, token, body); r.Code != 400 || upstreamCalls.Load() != 0 {
			t.Fatal(r.Code, r.Body.String())
		}
	}
	body := `{"week_start":"2026-12-21","department":"全科","candidate_doctor_ids":["D2","D1"],"rule_text":"每场号源10","revision":1,"doctors":[{"doctor_id":"D3","name":"伪造"}]}`
	r := ut.PerformRequest(h.Engine, "POST", path, &ut.Body{Body: strings.NewReader(body), Len: len(body)},
		ut.Header{Key: "Authorization", Value: "Bearer " + token},
		ut.Header{Key: "X-Schedule-Admin-ID", Value: "external-value"},
		ut.Header{Key: "X-Triage-Token", Value: "external-value"},
		ut.Header{Key: "X-Doctor-ID", Value: "D3"},
		ut.Header{Key: "X-Request-ID", Value: "schedule-test"})
	if r.Code != 200 || upstreamCalls.Load() != 1 || !strings.Contains(r.Body.String(), `"issues":["conflict"]`) {
		t.Fatal(r.Code, r.Body.String())
	}
}

func TestScheduleAdminModelLimitOnlyAppliesToDraftGeneration(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /v1/admin/schedules":
			if r.URL.Query().Get("week_start") != "2026-12-21" {
				t.Error("missing week query")
			}
		case "PUT /v1/admin/schedules/draft", "POST /v1/admin/schedules/publish":
			body, err := io.ReadAll(r.Body)
			if err != nil || string(body) != `{"revision":3}` {
				t.Error("request body did not reach upstream")
			}
		default:
			t.Error("unexpected upstream route: " + r.Method + " " + r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"code":0,"msg":"ok","data":{}}`)
	}))
	defer upstream.Close()
	g, h, _ := setupWithConfig(t, testScheduleConfig(t, upstream.URL))
	token, err := g.sign(roleScheduleAdmin, "scheduler")
	if err != nil {
		t.Fatal(err)
	}
	for range cap(g.scheduleAdmin.modelCalls) {
		g.scheduleAdmin.modelCalls <- struct{}{}
	}
	if r := send(h, "POST", "/v1/admin/schedules/draft", token, `{}`); r.Code != 429 {
		t.Fatal(r.Code, r.Body.String())
	}
	for _, request := range []struct{ method, path, body string }{
		{"GET", "/v1/admin/schedules?week_start=2026-12-21", ""},
		{"PUT", "/v1/admin/schedules/draft", `{"revision":3}`},
		{"POST", "/v1/admin/schedules/publish", `{"revision":3}`},
	} {
		if r := send(h, request.method, request.path, token, request.body); r.Code != 200 {
			t.Fatal(r.Code, r.Body.String())
		}
	}
}
