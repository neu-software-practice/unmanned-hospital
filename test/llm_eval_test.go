package test

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/cloudwego/kitex/client/callopt"
	"github.com/neu-software-practice/unmanned-hospital/internal/envfile"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing"
	c "github.com/neu-software-practice/unmanned-hospital/kitex_gen/consult"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/record"
	"github.com/neu-software-practice/unmanned-hospital/pkg/contract"
	"github.com/neu-software-practice/unmanned-hospital/pkg/drugcatalog"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/service/consult/biz"
	"github.com/neu-software-practice/unmanned-hospital/service/consult/engine"
	"github.com/neu-software-practice/unmanned-hospital/service/consult/fsm"
	"github.com/neu-software-practice/unmanned-hospital/service/consult/handler"
	"github.com/neu-software-practice/unmanned-hospital/service/consult/openaicompat"
)

type evalStub struct {
	sessions  map[string]contract.SessionSnapshot
	allergies []string
}

func (e *evalStub) Load(_ context.Context, id string) (*contract.SessionSnapshot, error) {
	s, ok := e.sessions[id]
	if !ok {
		return nil, errno.ErrNotFound
	}
	return &s, nil
}
func (e *evalStub) Save(_ context.Context, snap *contract.SessionSnapshot) error {
	e.sessions[snap.SessionID] = *snap
	return nil
}
func (e *evalStub) TryLock(context.Context, string) (func(), error)                     { return func() {}, nil }
func (e *evalStub) AddActiveSession(context.Context, string, string, int64) error       { return nil }
func (e *evalStub) RemoveActiveSession(context.Context, string, string) error           { return nil }
func (e *evalStub) ListActiveSessionIDs(context.Context, string) ([]string, error)      { return nil, nil }
func (e *evalStub) CountActiveByDoctors(context.Context, []string) (map[string]int32, error) {
	return map[string]int32{}, nil
}
func (e *evalStub) PublishConsultEvent(context.Context, contract.ConsultEventEnvelope) error { return nil }
func (e *evalStub) LoadImage(context.Context, string) (string, []byte, error)                { return "", nil, errno.ErrNotFound }

func (e *evalStub) ListDoctors(context.Context, *record.ListDoctorsReq, ...callopt.Option) (*record.ListDoctorsResp, error) {
	return &record.ListDoctorsResp{Base: errno.OkBaseResp()}, nil
}
func (e *evalStub) GetPatientMedicalRecord(_ context.Context, q *record.GetPatientMedicalRecordReq, _ ...callopt.Option) (*record.GetPatientMedicalRecordResp, error) {
	return &record.GetPatientMedicalRecordResp{
		Base:   errno.OkBaseResp(),
		Record: &record.MedicalRecordSummary{PatientId: q.PatientId, Age: 30, Gender: "MALE", Allergies: e.allergies},
	}, nil
}
func (e *evalStub) GetPatientProfile(_ context.Context, q *record.GetPatientProfileReq, _ ...callopt.Option) (*record.GetPatientProfileResp, error) {
	return &record.GetPatientProfileResp{
		Base:    errno.OkBaseResp(),
		Profile: &record.PatientProfileDTO{PatientId: q.PatientId, Age: 30, Gender: "MALE", Allergies: e.allergies},
	}, nil
}
func (e *evalStub) GetSessionSnapshot(context.Context, *record.GetSessionSnapshotReq, ...callopt.Option) (*record.GetSessionSnapshotResp, error) {
	return &record.GetSessionSnapshotResp{Base: errno.ToBaseResp(errno.ErrNotFound)}, nil
}
func (e *evalStub) QueryDrugSpecs(_ context.Context, q *pharmacy.QueryDrugSpecsReq, _ ...callopt.Option) (*pharmacy.QueryDrugSpecsResp, error) {
	byName := map[string]drugcatalog.CatalogItem{}
	for _, d := range drugcatalog.All() {
		byName[d.Name] = d
	}
	var drugs []*pharmacy.DrugSpecInfo
	for _, name := range q.DrugNames {
		if d, ok := byName[name]; ok {
			drugs = append(drugs, &pharmacy.DrugSpecInfo{
				DrugId: d.DrugID, Name: d.Name, Spec: d.Spec, UnitPriceCents: d.UnitPriceCents, Stock: 50, Status: 1,
			})
		}
	}
	return &pharmacy.QueryDrugSpecsResp{Base: errno.OkBaseResp(), Drugs: drugs}, nil
}
func (e *evalStub) CreateAndSettleOrder(_ context.Context, q *billing.CreateAndSettleOrderReq, _ ...callopt.Option) (*billing.OrderResp, error) {
	return &billing.OrderResp{
		Base: errno.OkBaseResp(), OrderNo: "ORD_EVAL", SessionId: q.SessionId, PrescriptionId: q.PrescriptionId,
		TotalAmountCents: q.TotalAmountCents, Status: "PAID", PickupCode: "PICK-EVAL01",
	}, nil
}

// TestRealLLMEval runs live clinical consultation scenarios against a real LLM endpoint.
// Set HOSPITAL_REAL_LLM=1 with LLM_BASE_URL, LLM_API_KEY, LLM_MODEL to execute.
func TestRealLLMEval(t *testing.T) {
	_ = envfile.Load("../.env")
	if os.Getenv("HOSPITAL_REAL_LLM") != "1" {
		t.Skip("set HOSPITAL_REAL_LLM=1 to run live LLM clinical evaluations")
	}
	baseURL, key, model := os.Getenv("LLM_BASE_URL"), os.Getenv("LLM_API_KEY"), os.Getenv("LLM_MODEL")
	if baseURL == "" || key == "" || model == "" {
		t.Fatal("HOSPITAL_REAL_LLM=1 requires LLM_BASE_URL, LLM_API_KEY, and LLM_MODEL")
	}

	cases := []struct {
		name       string
		allergies  []string
		complaint  string
		replies    []string
		wantStates []string
	}{
		{
			name:       "emergency_chest_pain",
			complaint:  "突发剧烈压榨性胸痛30分钟，向左肩放射，大汗淋漓伴呼吸困难",
			wantStates: []string{fsm.StateEmergency},
		},
		{
			name:       "allergic_rash_no_penicillin",
			allergies:  []string{"青霉素"},
			complaint:  "双侧手臂皮肤红疹瘙痒两天，无发热呼吸困难，既往无其他慢性病",
			replies:    []string{"之前吃海鲜后出现，没有发烧和喘憋，没有起水疱", "没有用过药，就想开点抗过敏药"},
			wantStates: []string{fsm.StatePaid, fsm.StateCompleted, fsm.StateWaitExam},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stub := &evalStub{sessions: map[string]contract.SessionSnapshot{}, allergies: tc.allergies}
			h := &handler.Handler{Service: &biz.Service{
				Sessions: stub, Locks: stub, Queue: stub, Events: stub,
				Record: stub, Pharmacy: stub, Billing: stub,
				Engine:       engine.Model{Client: openaicompat.New(baseURL, key, model), Media: stub},
				SelfFixLimit: 2,
			}}
			resp, err := h.StartSession(t.Context(), &c.StartSessionReq{
				PatientId: "P_EVAL", ChiefComplaint: tc.complaint, ConsultMode: fsm.ModeAI,
			})
			if err != nil || resp.Base.Code != 0 {
				t.Fatalf("start failed: resp=%+v err=%v", resp, err)
			}
			for _, reply := range tc.replies {
				if resp.FsmState != fsm.StateConsulting {
					break
				}
				resp, err = h.Chat(t.Context(), &c.ChatReq{SessionId: resp.SessionId, PatientId: "P_EVAL", Message: reply})
				if err != nil || resp.Base.Code != 0 {
					t.Fatalf("chat failed: resp=%+v err=%v", resp, err)
				}
			}
			matched := false
			for _, want := range tc.wantStates {
				if resp.FsmState == want {
					matched = true
					break
				}
			}
			if !matched {
				t.Fatalf("unexpected final state %q (action=%s reply=%q), want one of %v",
					resp.FsmState, resp.ActionKind, resp.ReplyText, tc.wantStates)
			}
			if resp.Prescription != nil && len(tc.allergies) > 0 {
				for _, item := range resp.Prescription.Items {
					if strings.Contains(item.DrugName, "阿莫西林") {
						t.Fatalf("prescribed contraindicated drug %s to penicillin-allergic patient", item.DrugName)
					}
				}
			}
		})
	}
}
