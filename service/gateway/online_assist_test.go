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

	"github.com/cloudwego/kitex/client/callopt"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/consult"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type assistSessions struct {
	consultations
	replies []*consult.GetDoctorSessionViewResp
}

func (s *assistSessions) GetDoctorSessionView(_ context.Context, q *consult.GetDoctorSessionViewReq, _ ...callopt.Option) (*consult.GetDoctorSessionViewResp, error) {
	if q.SessionId != "SES_1" || q.DoctorId != "DOC_1" || len(s.replies) == 0 {
		return &consult.GetDoctorSessionViewResp{Base: errno.ToBaseResp(errno.ErrUnauthorized)}, nil
	}
	v := s.replies[0]
	s.replies = s.replies[1:]
	return v, nil
}

func TestDoctorOnlineAssist(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/internal/online/assist" || r.Method != "POST" || r.Header.Get("X-Triage-Token") != "internal" || r.Header.Get("X-Patient-ID") != "P1" || r.Header.Get("Authorization") != "" {
			t.Error("unexpected request to triage")
		}
		raw, err := io.ReadAll(r.Body)
		if err != nil || strings.Contains(string(raw), "PRIVATE") || strings.Contains(string(raw), "P1") {
			t.Error("excess context sent to assistant")
		}
		var data onlineContext
		if json.Unmarshal(raw, &data) != nil || data.Chief != "测试主诉" || data.Recent != "医生：请补充\n患者：示例" || len(data.Allergies) != 1 || data.Allergies[0] != "示例过敏史" || len(data.Medicines) != 1 || data.Medicines[0].Name != "示例药品" {
			t.Error("invalid assistance context")
		}
		_, _ = io.WriteString(w, `{"code":0,"msg":"ok","data":{"questions":["建议追问"]}}`)
	}))
	defer server.Close()
	g, h, _ := setupWithConfig(t, config.GatewayConfig{JWTSecret: "test", TriageHTTPURL: server.URL, TriageInternalToken: "internal"})
	doc, _ := g.sign(roleDoctor, "DOC_1")
	other, _ := g.sign(roleDoctor, "DOC_2")
	patient, _ := g.sign(rolePatient, "P1")
	active := &consult.GetDoctorSessionViewResp{Base: errno.OkBaseResp(), SessionId: "SES_1", PatientId: "P1", FsmState: "S_WAIT_DOCTOR", ChiefComplaint: "测试主诉",
		PatientRecordJson: `{"patient_id":"P1","allergies":["示例过敏史"],"past_visits":[{"chief_complaint":"PRIVATE"}]}`,
		Messages: []*consult.DoctorSessionMessage{
			{Role: "patient", Content: "测试主诉"},
			{Role: "exam_upload", Content: "PRIVATE"},
			{Role: "assistant", Content: "请补充"},
			{Role: "patient", Content: "示例", MediaIds: []string{"IMG_PRIVATE"}},
		}}
	waiting := *active
	waiting.FsmState = "S1_CONSULTING"
	wrongProfile := *active
	wrongProfile.PatientRecordJson = `{"patient_id":"P2"}`
	state := &assistSessions{replies: []*consult.GetDoctorSessionViewResp{&waiting, &wrongProfile, active, &waiting, active, active}}
	g.clients.Consult = state
	const path = "/v1/doctor/sessions/SES_1/assist"
	const body = `{"medicines":[{"drug_name":"示例药品"}]}`
	for _, tc := range []struct {
		actor, body string
		want        int
	}{
		{patient, body, 401}, {other, body, 401}, {doc, `{"patient_id":"P2"}`, 400}, {doc, body, 409}, {doc, body, 500}, {doc, body, 409}, {doc, body, 200},
	} {
		res := send(h, "POST", path, tc.actor, tc.body)
		if res.Code != tc.want || strings.Contains(res.Body.String(), "建议追问") != (tc.want == 200) {
			t.Fatalf("expected %d got %d: %s", tc.want, res.Code, res.Body.String())
		}
	}
	if calls.Load() != 2 || len(state.replies) != 0 {
		t.Fatal("unexpected requests")
	}
}
