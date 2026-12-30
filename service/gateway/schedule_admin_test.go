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
		for _, path := range []string{"/v1/admin/doctors", "/v1/admin/qa-quality/overview?from=2026-12-14&to=2026-12-21", "/v1/admin/schedules/revisions?week_start=2026-12-21&department=%E5%85%A8%E7%A7%91"} {
			if r := send(h, "GET", path, credential, ""); r.Code != 401 {
				t.Fatal(r.Code, r.Body.String())
			}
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
		{DoctorId: "DOC_001", Name: "顾宁", Department: "全科"},
		{DoctorId: "DOC_002", Name: "宋允", Department: "全科"},
		{DoctorId: "DOC_003", Name: "刘瑜", Department: "外科"},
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
			draft.Revision == nil || *draft.Revision != 1 || !slices.Equal(draft.CandidateDoctorIDs, []string{"DOC_002", "DOC_001"}) ||
			!slices.Equal(draft.Doctors, []scheduleDoctor{{DoctorID: "DOC_002", Name: "宋允"}, {DoctorID: "DOC_001", Name: "顾宁"}}) ||
			!slices.Equal(draft.LockedAssignments, []scheduleAssignment{{DoctorID: "DOC_001", Date: "2026-12-21", TimeSlot: "AM", Capacity: 8}}) {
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
	if r := send(h, "GET", "/v1/admin/doctors?online_only=true", token, ""); r.Code != 200 || !strings.Contains(r.Body.String(), `"doctor_id":"DOC_003"`) || directory.calls.Load() != 1 {
		t.Fatal(r.Code, r.Body.String())
	}
	const path = "/v1/admin/schedules/draft"
	for _, ids := range []string{`[]`, `["DOC_003"]`, `["DOC_001","DOC_001"]`, `["absent"]`} {
		body := `{"week_start":"2026-12-21","department":"全科","candidate_doctor_ids":` + ids + `,"rule_text":"每场号源10"}`
		if r := send(h, "POST", path, token, body); r.Code != 400 || upstreamCalls.Load() != 0 {
			t.Fatal(r.Code, r.Body.String())
		}
	}
	for _, locked := range []string{
		`[{"doctor_id":"DOC_003","date":"2026-12-21","time_slot":"AM","capacity":8}]`,
		`[{"doctor_id":"DOC_001","date":"2026-12-28","time_slot":"AM","capacity":8}]`,
		`[{"doctor_id":"DOC_001","date":"2026-12-21","time_slot":"NOON","capacity":8}]`,
		`[{"doctor_id":"DOC_001","date":"2026-12-21","time_slot":"AM","capacity":0}]`,
		`[{"doctor_id":"DOC_001","date":"2026-12-21","time_slot":"AM","capacity":8,"extra":true}]`,
	} {
		body := `{"week_start":"2026-12-21","department":"全科","candidate_doctor_ids":["DOC_002","DOC_001"],"rule_text":"每场号源10","locked_assignments":` + locked + `}`
		if r := send(h, "POST", path, token, body); r.Code != 400 || upstreamCalls.Load() != 0 {
			t.Fatal(r.Code, r.Body.String())
		}
	}
	// The validation probes above share the scheduling account's gateway rate-limit bucket.
	// Reset it before verifying that a valid request reaches the upstream service.
	g.limits.Delete(roleScheduleAdmin + ":scheduler")
	body := `{"week_start":"2026-12-21","department":"全科","candidate_doctor_ids":["DOC_002","DOC_001"],"rule_text":"每场号源10","revision":1,"locked_assignments":[{"doctor_id":"DOC_001","date":"2026-12-21","time_slot":"AM","capacity":8}]}`
	r := ut.PerformRequest(h.Engine, "POST", path, &ut.Body{Body: strings.NewReader(body), Len: len(body)},
		ut.Header{Key: "Authorization", Value: "Bearer " + token},
		ut.Header{Key: "X-Schedule-Admin-ID", Value: "external-value"},
		ut.Header{Key: "X-Triage-Token", Value: "external-value"},
		ut.Header{Key: "X-Doctor-ID", Value: "DOC_003"},
		ut.Header{Key: "X-Request-ID", Value: "schedule-test"})
	if r.Code != 200 || upstreamCalls.Load() != 1 || !strings.Contains(r.Body.String(), `"issues":["conflict"]`) {
		t.Fatal(r.Code, r.Body.String())
	}
	spoofed := `{"week_start":"2026-12-21","department":"全科","candidate_doctor_ids":["DOC_002","DOC_001"],"rule_text":"每场号源10","doctors":[{"doctor_id":"DOC_003","name":"伪造"}]}`
	if r := send(h, "POST", path, token, spoofed); r.Code != 400 || upstreamCalls.Load() != 1 {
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
		case "GET /v1/admin/schedules/analytics":
			if r.URL.Query().Get("week_start") != "2026-12-21" || r.URL.Query().Get("history_weeks") != "4" ||
				r.Header.Get("X-Schedule-Admin-ID") != "scheduler" {
				t.Error("missing analytics period or trusted administrator identity")
			}
		case "GET /v1/admin/schedules/resources":
			if r.URL.Query().Get("date") != "2026-12-29" || r.Header.Get("X-Schedule-Admin-ID") != "scheduler" {
				t.Error("missing resource date or trusted administrator identity")
			}
		case "GET /v1/admin/exam-rooms":
			if r.Header.Get("X-Schedule-Admin-ID") != "scheduler" {
				t.Error("missing administrator identity")
			}
		case "GET /v1/admin/qa-quality/overview":
			if r.URL.Query().Get("from") != "2026-12-14" || r.URL.Query().Get("to") != "2026-12-21" ||
				r.Header.Get("X-Schedule-Admin-ID") != "scheduler" {
				t.Error("missing quality period or trusted administrator identity")
			}
		case "GET /v1/admin/schedules/revisions", "GET /v1/admin/schedules/revisions/2", "GET /v1/admin/schedules/diff":
			if r.URL.Query().Get("week_start") != "2026-12-21" || r.URL.Query().Get("department") != "全科" {
				t.Error("missing schedule history query")
			}
		case "PUT /v1/admin/schedules/draft":
			body, err := io.ReadAll(r.Body)
			if err != nil || string(body) != `{"week_start":"2026-12-21","department":"全科","revision":3,"slots":[{"doctor_id":"DOC_001","date":"2026-12-21","time_slot":"AM","capacity":8}]}` {
				t.Error("draft edit body did not reach upstream")
			}
		case "POST /v1/admin/schedules/publish":
			body, err := io.ReadAll(r.Body)
			if err != nil || string(body) != `{"revision":3}` {
				t.Error("request body did not reach upstream")
			}
		case "POST /v1/admin/schedules/restore":
			body, err := io.ReadAll(r.Body)
			if err != nil || string(body) != `{"week_start":"2026-12-21","department":"全科","source_revision":2,"revision":3}` {
				t.Error("restore body did not reach upstream")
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
	// Start a fresh request bucket while keeping all model slots occupied.
	g.limits.Delete(roleScheduleAdmin + ":scheduler")
	for _, request := range []struct{ method, path, body string }{
		{"GET", "/v1/admin/schedules?week_start=2026-12-21", ""},
		{"GET", "/v1/admin/schedules/analytics?week_start=2026-12-21&history_weeks=4", ""},
		{"GET", "/v1/admin/schedules/resources?date=2026-12-29", ""},
		{"GET", "/v1/admin/exam-rooms", ""},
		{"GET", "/v1/admin/qa-quality/overview?from=2026-12-14&to=2026-12-21", ""},
		{"GET", "/v1/admin/schedules/revisions?week_start=2026-12-21&department=%E5%85%A8%E7%A7%91", ""},
		{"GET", "/v1/admin/schedules/revisions/2?week_start=2026-12-21&department=%E5%85%A8%E7%A7%91", ""},
		{"GET", "/v1/admin/schedules/diff?week_start=2026-12-21&department=%E5%85%A8%E7%A7%91&from_revision=1&to_revision=2", ""},
		{"PUT", "/v1/admin/schedules/draft", `{"week_start":"2026-12-21","department":"全科","revision":3,"slots":[{"doctor_id":"DOC_001","date":"2026-12-21","time_slot":"AM","capacity":8}]}`},
		{"POST", "/v1/admin/schedules/restore", `{"week_start":"2026-12-21","department":"全科","source_revision":2,"revision":3}`},
		{"POST", "/v1/admin/schedules/publish", `{"revision":3}`},
	} {
		// These probes exercise the model-call quota, independently of request-rate limits.
		g.limits.Delete(roleScheduleAdmin + ":scheduler")
		if r := send(h, request.method, request.path, token, request.body); r.Code != 200 {
			t.Fatal(r.Code, r.Body.String())
		}
	}
}

func TestScheduleRestoreStrictlyValidatesInput(t *testing.T) {
	var upstreamCalls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamCalls.Add(1)
		if r.Method != "POST" || r.URL.Path != "/v1/admin/schedules/restore" || r.Header.Get("X-Schedule-Admin-ID") != "scheduler" {
			t.Error("unexpected restore route or identity")
		}
		_, _ = io.WriteString(w, `{"code":0,"msg":"ok","data":{"schedule":null,"issues":[]}}`)
	}))
	defer upstream.Close()
	g, h, _ := setupWithConfig(t, testScheduleConfig(t, upstream.URL))
	token, err := g.sign(roleScheduleAdmin, "scheduler")
	if err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{
		`{}`,
		`{"week_start":"2026-12-22","department":"全科","source_revision":1,"revision":2}`,
		`{"week_start":"2026-12-21","department":"全科","source_revision":0,"revision":2}`,
		`{"week_start":"2026-12-21","department":"全科","source_revision":1,"revision":2,"extra":true}`,
	} {
		if r := send(h, "POST", "/v1/admin/schedules/restore", token, body); r.Code != 400 || upstreamCalls.Load() != 0 {
			t.Fatal(r.Code, r.Body.String())
		}
	}
	valid := `{"week_start":"2026-12-21","department":"全科","source_revision":1,"revision":2}`
	if r := send(h, "POST", "/v1/admin/schedules/restore", token, valid); r.Code != 200 || upstreamCalls.Load() != 1 {
		t.Fatal(r.Code, r.Body.String())
	}
}

func TestScheduleDraftEditRequiresLockedAssignmentsToMatchSlots(t *testing.T) {
	var upstreamCalls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamCalls.Add(1)
		if r.Method != "PUT" || r.URL.Path != "/v1/admin/schedules/draft" || r.Header.Get("X-Schedule-Admin-ID") != "scheduler" {
			t.Error("unexpected draft edit route or identity")
		}
		_, _ = io.WriteString(w, `{"code":0,"msg":"ok","data":{"schedule":null,"issues":[]}}`)
	}))
	defer upstream.Close()
	g, h, _ := setupWithConfig(t, testScheduleConfig(t, upstream.URL))
	token, err := g.sign(roleScheduleAdmin, "scheduler")
	if err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{
		`{"week_start":"2026-12-21","department":"全科","revision":1,"slots":[{"doctor_id":"DOC_001","date":"2026-12-21","time_slot":"AM","capacity":8}],"locked_assignments":[{"doctor_id":"DOC_001","date":"2026-12-22","time_slot":"AM","capacity":8}]}`,
		`{"week_start":"2026-12-21","department":"全科","revision":1,"slots":[{"doctor_id":"DOC_001","date":"2026-12-21","time_slot":"AM","capacity":8}],"locked_assignments":[{"doctor_id":"DOC_001","date":"2026-12-21","time_slot":"AM","capacity":8,"unknown":true}]}`,
		`{"week_start":"2026-12-21","department":"全科","revision":1,"slots":[{"doctor_id":"DOC_001","date":"2026-12-21","time_slot":"AM","capacity":8,"unknown":true}]}`,
	} {
		if r := send(h, "PUT", "/v1/admin/schedules/draft", token, body); r.Code != 400 || upstreamCalls.Load() != 0 {
			t.Fatal(r.Code, r.Body.String())
		}
	}
	valid := `{"week_start":"2026-12-21","department":"全科","revision":1,"slots":[{"doctor_id":"DOC_001","date":"2026-12-21","time_slot":"AM","capacity":8}],"locked_assignments":[{"doctor_id":"DOC_001","date":"2026-12-21","time_slot":"AM","capacity":8}]}`
	if r := send(h, "PUT", "/v1/admin/schedules/draft", token, valid); r.Code != 200 || upstreamCalls.Load() != 1 {
		t.Fatal(r.Code, r.Body.String())
	}
}
