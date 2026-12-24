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

	"github.com/cloudwego/kitex/client/callopt"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/record"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type combinedScheduleDirectory struct {
	records
	t     *testing.T
	calls atomic.Int32
}

func (d *combinedScheduleDirectory) ListDoctors(_ context.Context, request *record.ListDoctorsReq, _ ...callopt.Option) (*record.ListDoctorsResp, error) {
	d.calls.Add(1)
	if request.OnlineOnly {
		d.t.Error("combined scheduling requires the full directory")
	}
	return &record.ListDoctorsResp{Base: errno.OkBaseResp(), Doctors: []*record.DoctorInfoDTO{
		{DoctorId: "DOC_001", Name: "林舒宁", Department: "皮肤科"},
		{DoctorId: "DOC_002", Name: "周承远", Department: "全科"},
		{DoctorId: "DOC_003", Name: "程远舟", Department: "外科"},
	}}, nil
}

func TestCombinedScheduleAdminValidatesDirectoriesAndForwardsPlan(t *testing.T) {
	var generated, published atomic.Bool
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		if request.Header.Get("X-Schedule-Admin-ID") != "scheduler" ||
			request.Header.Get("X-Triage-Token") != "internal-test-only" ||
			request.Header.Get("Authorization") != "" {
			t.Error("unexpected upstream authorization or identity")
		}
		switch request.Method + " " + request.URL.Path {
		case "POST /v1/admin/schedules/combined/draft":
			var input struct {
				combinedScheduleDraftInput
				Departments []combinedScheduleDepartmentWithDoctors `json:"departments"`
			}
			err := json.NewDecoder(request.Body).Decode(&input)
			if err != nil || len(input.Departments) != 2 ||
				input.Departments[0].Department != "皮肤科" || input.Departments[1].Department != "全科" ||
				!slices.Equal(input.Departments[0].CandidateDoctorIDs, []string{"DOC_001"}) ||
				!slices.Equal(input.Departments[1].CandidateDoctorIDs, []string{"DOC_002", "DOC_003"}) ||
				!slices.Equal(input.Departments[0].Doctors, []scheduleDoctor{{DoctorID: "DOC_001", Name: "林舒宁"}}) ||
				!slices.Equal(input.Departments[1].Doctors, []scheduleDoctor{{DoctorID: "DOC_002", Name: "周承远"}, {DoctorID: "DOC_003", Name: "程远舟"}}) ||
				input.WeekStart != "2026-12-28" || input.PlanRevision == nil || *input.PlanRevision != 1 ||
				input.RestConstraints.MaxConsecutiveWorkDays == nil || *input.RestConstraints.MaxConsecutiveWorkDays != 5 ||
				input.RestConstraints.MinRestDaysPerWeek == nil || *input.RestConstraints.MinRestDaysPerWeek != 1 ||
				!slices.Equal(input.Preferences, []combinedSchedulePreference{{Type: "BALANCE_WORKLOAD", Weight: 2}}) ||
				!slices.Equal(input.LockedAssignments, []combinedScheduleLock{{
					Department: "全科", scheduleAssignment: scheduleAssignment{DoctorID: "DOC_003", Date: "2026-12-28", TimeSlot: "AM", Capacity: 5},
				}}) {
				t.Errorf("unexpected canonical combined plan: %+v, %v", input, err)
			}
			generated.Store(true)
		case "POST /v1/admin/schedules/combined/publish":
			var input combinedSchedulePublishInput
			if err := json.NewDecoder(request.Body).Decode(&input); err != nil || input.WeekStart != "2026-12-28" || input.PlanRevision != 2 {
				t.Errorf("unexpected publish request: %+v, %v", input, err)
			}
			published.Store(true)
		case "GET /v1/admin/schedules/combined":
			if request.URL.Query().Get("week_start") != "2026-12-28" {
				t.Error("missing week start query")
			}
		default:
			t.Errorf("unexpected upstream route %s %s", request.Method, request.URL.Path)
		}
		_, _ = io.WriteString(w, `{"code":0,"msg":"ok","data":{"plan":null,"issues":[],"agent_summary":null}}`)
	}))
	defer upstream.Close()

	g, _, _ := setupWithConfig(t, testScheduleConfig(t, upstream.URL))
	directory := &combinedScheduleDirectory{t: t}
	g.clients.Record = directory
	h := g.Public(":8080")
	token, err := g.sign(roleScheduleAdmin, "scheduler")
	if err != nil {
		t.Fatal(err)
	}
	request := `{"week_start":"2026-12-28","departments":[{"department":"皮肤科","candidate_doctor_ids":["DOC_001"]},{"department":"全科","candidate_doctor_ids":["DOC_002","DOC_003"]}],"rule_text":"两科室各安排一人，每科室每场 5 个号","plan_revision":1,"rest_constraints":{"max_consecutive_work_days":5,"min_rest_days_per_week":1},"preferences":[{"type":"BALANCE_WORKLOAD","weight":2}],"locked_assignments":[{"department":"全科","doctor_id":"DOC_003","date":"2026-12-28","time_slot":"AM","capacity":5}]}`
	if response := send(h, "POST", "/v1/admin/schedules/combined/draft", "", request); response.Code != http.StatusUnauthorized || directory.calls.Load() != 0 {
		t.Fatal(response.Code, response.Body.String())
	}
	if response := send(h, "POST", "/v1/admin/schedules/combined/draft", token, request); response.Code != http.StatusOK {
		t.Fatal(response.Code, response.Body.String())
	}
	if response := send(h, "GET", "/v1/admin/schedules/combined?week_start=2026-12-28", token, ""); response.Code != http.StatusOK {
		t.Fatal(response.Code, response.Body.String())
	}
	if response := send(h, "POST", "/v1/admin/schedules/combined/publish", token,
		`{"week_start":"2026-12-28","plan_revision":2}`); response.Code != http.StatusOK {
		t.Fatal(response.Code, response.Body.String())
	}
	if !generated.Load() || !published.Load() || directory.calls.Load() != 1 {
		t.Fatal("combined draft and publish must reach the service with a single directory lookup")
	}
}

func TestCombinedScheduleAdminRejectsInvalidDirectoryAndLocks(t *testing.T) {
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		_, _ = io.WriteString(w, `{"code":0,"msg":"ok","data":{"plan":null,"issues":[]}}`)
	}))
	defer upstream.Close()
	g, _, _ := setupWithConfig(t, testScheduleConfig(t, upstream.URL))
	directory := &combinedScheduleDirectory{t: t}
	g.clients.Record = directory
	h := g.Public(":8080")
	token, err := g.sign(roleScheduleAdmin, "scheduler")
	if err != nil {
		t.Fatal(err)
	}
	request := `{"week_start":"2026-12-28","departments":[{"department":"皮肤科","candidate_doctor_ids":["DOC_001"]},{"department":"全科","candidate_doctor_ids":["DOC_002"]}],"rule_text":"每科室周一上午一位，每场 5 个号","rest_constraints":{},"preferences":[],"locked_assignments":[{"department":"皮肤科","doctor_id":"DOC_001","date":"2026-12-28","time_slot":"AM","capacity":5}]}`
	for _, testCase := range []struct{ name, oldValue, newValue string }{
		{"unknown lock department", `"locked_assignments":[{"department":"皮肤科"`, `"locked_assignments":[{"department":"急诊科"`},
		{"lock doctor outside department pool", `"doctor_id":"DOC_001"`, `"doctor_id":"DOC_002"`},
		{"unknown doctor", `"department":"全科","candidate_doctor_ids":["DOC_002"]`, `"department":"全科","candidate_doctor_ids":["DOC_004"]`},
		{"unknown department", `"全科"`, `"假科室"`},
		{"client doctor metadata", `"candidate_doctor_ids":["DOC_001"]`, `"candidate_doctor_ids":["DOC_001"],"doctors":[]`},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			body := strings.Replace(request, testCase.oldValue, testCase.newValue, 1)
			response := send(h, "POST", "/v1/admin/schedules/combined/draft", token, body)
			if response.Code != http.StatusBadRequest || calls.Load() != 0 {
				t.Fatal(response.Code, response.Body.String())
			}
		})
	}
	if directory.calls.Load() != 2 {
		t.Fatalf("only unknown doctors or departments should require a directory lookup, got %d", directory.calls.Load())
	}
	if response := send(h, "POST", "/v1/admin/schedules/combined/split", "",
		`{"week_start":"2026-12-28","plan_revision":1}`); response.Code != http.StatusUnauthorized || calls.Load() != 0 {
		t.Fatal(response.Code, response.Body.String())
	}
	if response := send(h, "POST", "/v1/admin/schedules/combined/split", token,
		`{"week_start":"2026-12-28","plan_revision":1}`); response.Code != http.StatusOK || calls.Load() != 1 {
		t.Fatal(response.Code, response.Body.String())
	}
}
