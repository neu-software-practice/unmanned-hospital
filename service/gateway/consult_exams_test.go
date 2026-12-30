package gateway

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/bytedance/gopkg/cloud/metainfo"
	"github.com/cloudwego/kitex/client/callopt"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/consult"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/record"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
	"github.com/neu-software-practice/unmanned-hospital/pkg/contract"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type examArchive struct {
	records
	snap contract.SessionSnapshot
}

func (a *examArchive) GetSessionSnapshot(_ context.Context, q *record.GetSessionSnapshotReq, _ ...callopt.Option) (*record.GetSessionSnapshotResp, error) {
	raw, _ := json.Marshal(a.snap)
	return &record.GetSessionSnapshotResp{Base: errno.OkBaseResp(), SessionId: q.SessionId, SnapshotJson: string(raw)}, nil
}

type examConsult struct {
	consultations
	step    *consult.ConsultStepResp
	catalog string
}

func (m *examConsult) GetLiveSession(context.Context, *consult.GetLiveSessionReq, ...callopt.Option) (*consult.ConsultStepResp, error) {
	return m.step, nil
}
func (m *examConsult) Chat(ctx context.Context, _ *consult.ChatReq, _ ...callopt.Option) (*consult.ConsultStepResp, error) {
	m.catalog, _ = metainfo.GetPersistentValue(ctx, contract.ExamCatalogHeader)
	return m.step, nil
}

func TestOnlineExamConfirmation(t *testing.T) {
	var requests []map[string]any
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/ai-triage/exam-catalog" {
			if r.Header.Get("X-Patient-ID") != "P1" {
				t.Error("missing patient identity")
			}
			_, _ = w.Write([]byte(`{"code":0,"msg":"ok","data":{"items":[{"code":"CBC","name":"血常规","price_cents":2000}]}}`))
			return
		}
		if r.URL.Path != "/internal/outpatient/exams/online" || r.Header.Get("X-Triage-Token") != "internal" {
			t.Error("wrong upstream")
		}
		var data map[string]any
		if err := json.NewDecoder(r.Body).Decode(&data); err != nil {
			t.Error(err)
		}
		requests = append(requests, data)
		_, _ = w.Write([]byte(`{"code":0,"msg":"ok","data":{"orders":[]}}`))
	}))
	defer upstream.Close()
	g, h, _ := setupWithConfig(t, config.GatewayConfig{JWTSecret: "test", TriageHTTPURL: upstream.URL, TriageInternalToken: "internal", RateLimitBurst: 30})
	token := field(t, send(h, "POST", "/v1/auth/patient/login", "", "{}"), "patient_token")
	step := &consult.ConsultStepResp{Base: errno.OkBaseResp(), SessionId: "SES_1", ConsultMode: "HUMAN", DoctorId: "D1", FsmState: "S_WAIT_EXAM", ActionKind: "ADVISE_EXAM", ExamAdvice: &consult.ExamAdviceDTO{SuggestedExams: []string{"血常规"}}}
	raw, _ := json.Marshal(map[string]any{"last": step})
	a := &examArchive{snap: contract.SessionSnapshot{PatientID: "P1", SessionID: "SES_1", TurnCount: 3, ConsultMode: "AI", FSMState: "S_WAIT_EXAM", Transcript: raw}}
	m := &examConsult{step: step}
	g.clients.Record = a
	g.clients.Consult = m
	const path = "/v1/consult/sessions/SES_1/exams"
	const body = `{"code":"CBC","turn_no":3,"price_cents":2000,"doctor_id":"fake","patient_id":"other","names":["CT"]}`
	if r := send(h, "POST", path, token, body); r.Code != 409 {
		t.Fatal(r.Body.String())
	}
	a.snap.ConsultMode = "HUMAN"
	a.snap.DoctorID = "D1"
	a.snap.DoctorName = "医生"
	a.snap.PatientID = "P2"
	if r := send(h, "POST", path, token, body); r.Code != 404 {
		t.Fatal(r.Body.String())
	}
	a.snap.PatientID = "P1"
	step.FsmState = "S4_COMPLETED"
	if r := send(h, "POST", path, token, body); r.Code != 409 {
		t.Fatal(r.Body.String())
	}
	step.FsmState = "S_WAIT_EXAM"
	if r := send(h, "POST", path, token, body); r.Code != 200 {
		t.Fatal(r.Body.String())
	}
	if len(requests) != 1 || requests[0]["doctor_id"] != "D1" || requests[0]["patient_id"] != "P1" || requests[0]["names"].([]any)[0] != "血常规" {
		t.Fatal(requests)
	}
	g.clients.ConsultSlow = m
	h = g.Public(":8080")
	if r := send(h, "POST", "/v1/consult/sessions/SES_1/chat", token, `{"message":"测试"}`); r.Code != 200 || m.catalog != `[{"code":"CBC","name":"血常规","price_cents":2000}]` {
		t.Fatal(r.Body.String(), m.catalog)
	}
}
