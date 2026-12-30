package handler_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/bytedance/gopkg/cloud/metainfo"
	"github.com/cloudwego/kitex/client/callopt"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing"
	c "github.com/neu-software-practice/unmanned-hospital/kitex_gen/consult"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/record"
	"github.com/neu-software-practice/unmanned-hospital/pkg/contract"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/service/consult/biz"
	"github.com/neu-software-practice/unmanned-hospital/service/consult/engine"
	"github.com/neu-software-practice/unmanned-hospital/service/consult/fsm"
	"github.com/neu-software-practice/unmanned-hospital/service/consult/handler"
	"github.com/neu-software-practice/unmanned-hospital/service/consult/openaicompat"
)

type evalResult struct {
	ranking engine.Ranking
	err     error
}

type mock struct {
	*handler.Handler
	sessions                                   map[string]contract.SessionSnapshot
	active                                     map[string]string
	events                                     []contract.ConsultEventEnvelope
	archived                                   string
	latest, prior                              []string
	steps                                      []engine.Decision
	inputs                                     []engine.Input
	evals                                      []evalResult
	evalCalls                                  int
	orders                                     []*billing.CreateAndSettleOrderReq
	sold                                       int
	busy, locked, timeout, failPublish, unpaid bool
	reads, queries                             int
}

func setup() *mock {
	m := &mock{sessions: map[string]contract.SessionSnapshot{}, active: map[string]string{}}
	m.Handler = &handler.Handler{Service: &biz.Service{Sessions: m, Locks: m, Events: m, Queue: m, Record: m, Pharmacy: m, Billing: m, Engine: m}}
	return m
}

func (m *mock) TryLock(ctx context.Context, _ string) (func(), error) {
	if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > contract.ConsultTurnTimeout {
		return nil, errors.New("missing consult deadline before session lock")
	}
	if m.locked {
		return nil, errno.ErrSessionBusy
	}
	m.locked = true
	return func() { m.locked = false }, nil
}

func (m *mock) Save(_ context.Context, s *contract.SessionSnapshot) error {
	m.sessions[s.SessionID] = *s
	return nil
}

func (m *mock) Load(_ context.Context, id string) (*contract.SessionSnapshot, error) {
	s, ok := m.sessions[id]
	if !ok {
		return nil, errno.ErrNotFound
	}
	return &s, nil
}

func (m *mock) AddActiveSession(_ context.Context, d, id string, _ int64) error {
	m.active[id] = d
	return nil
}

func (m *mock) RemoveActiveSession(_ context.Context, d, id string) error {
	delete(m.active, id)
	return nil
}

func (m *mock) ListActiveSessionIDs(_ context.Context, d string) ([]string, error) {
	var ids []string
	for id, doc := range m.active {
		if doc == d {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

func (m *mock) CountActiveByDoctors(context.Context, []string) (map[string]int32, error) {
	return map[string]int32{"A": 4, "B": 1, "C": 2}, nil
}

func (m *mock) PublishConsultEvent(_ context.Context, e contract.ConsultEventEnvelope) error {
	m.events = append(m.events, e)
	if m.failPublish {
		return errors.New("kafka")
	}
	if e.EventType == contract.EventExamAdvised {
		var p contract.ExamAdvisedPayload
		if err := json.Unmarshal(e.Payload, &p); err != nil {
			return err
		}
		m.archived = p.SnapshotJSON
	}
	return nil
}

func (m *mock) ListDoctors(_ context.Context, q *record.ListDoctorsReq, _ ...callopt.Option) (*record.ListDoctorsResp, error) {
	if !q.OnlineOnly {
		panic("offline")
	}
	return &record.ListDoctorsResp{Base: errno.OkBaseResp(), Doctors: []*record.DoctorInfoDTO{{DoctorId: "A", OnlineStatus: 1}, {DoctorId: "B", Name: "李", Title: "医师", OnlineStatus: 1}, {DoctorId: "C", OnlineStatus: 1}, {DoctorId: "D"}}}, nil
}

func (m *mock) GetPatientMedicalRecord(_ context.Context, q *record.GetPatientMedicalRecordReq, _ ...callopt.Option) (*record.GetPatientMedicalRecordResp, error) {
	m.reads++
	return &record.GetPatientMedicalRecordResp{Base: errno.OkBaseResp(), Record: &record.MedicalRecordSummary{PatientId: q.PatientId, Allergies: m.prior, PastVisits: []*record.PastVisitSummary{{ChiefComplaint: "上次主诉"}}}}, nil
}

func (m *mock) GetPatientProfile(_ context.Context, q *record.GetPatientProfileReq, _ ...callopt.Option) (*record.GetPatientProfileResp, error) {
	return &record.GetPatientProfileResp{Base: errno.OkBaseResp(), Profile: &record.PatientProfileDTO{PatientId: q.PatientId, Allergies: m.latest}}, nil
}

func (m *mock) GetSessionSnapshot(_ context.Context, q *record.GetSessionSnapshotReq, _ ...callopt.Option) (*record.GetSessionSnapshotResp, error) {
	return &record.GetSessionSnapshotResp{Base: errno.OkBaseResp(), SessionId: q.SessionId, FsmState: fsm.StateWaitExam, SnapshotJson: m.archived}, nil
}

func (m *mock) Evaluate(context.Context, string, []string, []engine.Candidate) (engine.Ranking, error) {
	m.evalCalls++
	if len(m.evals) > 0 {
		res := m.evals[0]
		m.evals = m.evals[1:]
		return res.ranking, res.err
	}
	return engine.Ranking{Matches: []engine.Match{{ID: "A", Score: 90, Reason: "专业"}, {ID: "B", Score: 90, Reason: "专业"}, {ID: "C", Score: 39, Reason: "不匹配"}}}, nil
}

func (m *mock) Step(_ context.Context, i engine.Input) (engine.Decision, error) {
	m.inputs = append(m.inputs, i)
	if len(m.steps) == 0 {
		return engine.Decision{}, errors.New("unexpected Step")
	}
	d := m.steps[0]
	m.steps = m.steps[1:]
	return d, nil
}

func (m *mock) QueryDrugSpecs(_ context.Context, q *pharmacy.QueryDrugSpecsReq, _ ...callopt.Option) (*pharmacy.QueryDrugSpecsResp, error) {
	m.queries++
	if m.busy {
		return &pharmacy.QueryDrugSpecsResp{Base: errno.ToBaseResp(errno.ErrCacheUnavailable)}, nil
	}
	var drugs []*pharmacy.DrugSpecInfo
	for _, n := range q.DrugNames {
		id := map[string]int64{"阿莫西林胶囊": 1, "氯雷他定片": 2}[n]
		drugs = append(drugs, &pharmacy.DrugSpecInfo{DrugId: id, Name: n, Spec: "实时规格", Stock: 3, Status: 1, UnitPriceCents: 123})
	}
	return &pharmacy.QueryDrugSpecsResp{Base: errno.OkBaseResp(), Drugs: drugs}, nil
}

func (m *mock) CreateAndSettleOrder(_ context.Context, q *billing.CreateAndSettleOrderReq, _ ...callopt.Option) (*billing.OrderResp, error) {
	m.orders = append(m.orders, q)
	if m.timeout {
		return nil, context.DeadlineExceeded
	}
	if m.sold > 0 {
		m.sold--
		return &billing.OrderResp{Base: errno.ToBaseResp(errno.ErrInsufficientStock)}, nil
	}
	r := &billing.OrderResp{Base: errno.OkBaseResp(), OrderNo: "ORD_1", PrescriptionId: q.PrescriptionId, SessionId: q.SessionId, TotalAmountCents: q.TotalAmountCents, Status: "PAID", PickupCode: "PICK-123456"}
	if m.unpaid {
		r.Status = "UNPAID"
		r.PickupCode = ""
	}
	return r, nil
}

func start(mode string) *c.StartSessionReq {
	return &c.StartSessionReq{PatientId: "P", ChiefComplaint: "主诉", ConsultMode: mode, MediaIds: []string{"IMG_1"}}
}

func action(id, kind string) *c.DoctorDecideReq {
	return &c.DoctorDecideReq{SessionId: id, DoctorId: "B", ActionKind: kind, Question: "追问", Diagnosis: "模拟", Advice: "建议", ExamAdvice: &c.ExamAdviceDTO{PreliminaryJudgment: "初步", SuggestedExams: []string{"检查"}, Advice: "说明"}, RxItems: []*c.DoctorPrescribeItem{{DrugId: 1, Boxes: 2, Dosage: "模拟", Frequency: "模拟", Duration: "模拟"}}}
}

func step(kind string) engine.Decision {
	return engine.Decision{
		Kind:       kind,
		Question:   "追问",
		Diagnosis:  "模拟",
		Advice:     "建议",
		ExamAdvice: &engine.ExamAdvice{PreliminaryJudgment: "初步", SuggestedExams: []string{"检查"}, Advice: "说明"},
		RxItems:    []engine.RxItem{{DrugID: 1, Boxes: 2, Dosage: "模拟", Frequency: "模拟", Duration: "模拟"}},
		DrugNames:  []string{"阿莫西林胶囊", "氯雷他定片"},
	}
}

func expect(t *testing.T, r *c.ConsultStepResp, e error, state string, code int32) {
	t.Helper()
	if e != nil || r == nil || r.Base.Code != code || r.FsmState != state {
		t.Fatalf("got %v %v, want %s %d", r, e, state, code)
	}
}

func TestHumanWorkflow(t *testing.T) {
	ctx := t.Context()
	m := setup()
	tri, err := m.TriageRecommend(ctx, &c.TriageRecommendReq{PatientId: "P", ChiefComplaint: "主诉"})
	if err != nil || len(tri.Doctors) != 3 || tri.Doctors[0].DoctorId != "B" || tri.Doctors[0].FinalScore != 87 || !tri.Doctors[0].Recommended || tri.Doctors[1].LoadLevel != "BUSY" || tri.Doctors[2].FinalScore != 27 {
		t.Fatal(tri, err)
	}
	r, e := m.StartSession(ctx, start(fsm.ModeHuman))
	expect(t, r, e, fsm.StateWaitDoctor, 0)
	id := r.SessionId
	if m.active[id] != "B" || len(m.events) != 1 || !strings.Contains(string(m.events[0].Payload), `"turn_no":1`) {
		t.Fatal(m.events)
	}
	v, e := m.GetDoctorSessionView(ctx, &c.GetDoctorSessionViewReq{SessionId: id, DoctorId: "A"})
	if e != nil || v.Base.Code != 40101 {
		t.Fatal(v, e)
	}
	v, e = m.GetDoctorSessionView(ctx, &c.GetDoctorSessionViewReq{SessionId: id, DoctorId: "B"})
	if e != nil || !strings.Contains(v.PatientRecordJson, "上次主诉") || v.Messages[0].MediaIds[0] != "IMG_1" {
		t.Fatal(v, e)
	}
	r, e = m.Chat(ctx, &c.ChatReq{PatientId: "P", SessionId: id, Message: "重复"})
	expect(t, r, e, "", 40001)
	r, e = m.DoctorDecide(ctx, action(id, "ASK"))
	expect(t, r, e, fsm.StateConsulting, 0)
	second, e := m.StartSession(ctx, start(fsm.ModeHuman))
	expect(t, second, e, fsm.StateWaitDoctor, 0)
	list, e := m.ListDoctorSessions(ctx, &c.ListDoctorSessionsReq{DoctorId: "B"})
	if e != nil || list.ActiveCount != 2 || list.Sessions[0].SessionId != second.SessionId || !list.Sessions[1].HasImages {
		t.Fatal(list, e)
	}
	r, e = m.Chat(ctx, &c.ChatReq{PatientId: "P", SessionId: id, MediaIds: []string{"IMG_2"}})
	expect(t, r, e, fsm.StateWaitDoctor, 0)
	r, e = m.DoctorDecide(ctx, action(id, "ADVISE_EXAM"))
	expect(t, r, e, fsm.StateWaitExam, 0)
	if m.active[id] != "" || m.archived == "" {
		t.Fatal("exam not archived or still active")
	}
	delete(m.sessions, id)
	r, e = m.SubmitExamResult_(ctx, &c.SubmitExamResultReq{SessionId: id, PatientId: "P", MediaIds: []string{"IMG_3"}})
	expect(t, r, e, fsm.StateWaitDoctor, 0)
	if m.active[id] != "B" {
		t.Fatal(m.active)
	}
	evt := m.events[len(m.events)-1]
	var upload contract.ExamUploadedPayload
	if evt.EventType != contract.EventExamUploaded || json.Unmarshal(evt.Payload, &upload) != nil || len(upload.MediaIDs) != 1 || upload.MediaIDs[0] != "IMG_3" || upload.TurnNo != 5 {
		t.Fatalf("missing image-only exam upload: %+v", evt)
	}
	r, e = m.DoctorDecide(ctx, action(id, "ADVICE_ONLY"))
	expect(t, r, e, fsm.StateCompleted, 0)
	if m.active[id] != "" || len(m.inputs) != 0 || m.reads != 2 || m.events[len(m.events)-1].EventType != contract.EventSessionClosed {
		t.Fatal("mode or queue")
	}
}

func TestHumanGuardsAndSettlementReplay(t *testing.T) {
	ctx := t.Context()
	m := setup()
	r, e := m.StartSession(ctx, start(fsm.ModeHuman))
	expect(t, r, e, fsm.StateWaitDoctor, 0)
	id := r.SessionId
	d := action(id, "PRESCRIBE")
	d.DoctorId = "A"
	r, e = m.DoctorDecide(ctx, d)
	expect(t, r, e, "", 40101)
	d.DoctorId = "B"
	m.locked = true
	r, e = m.DoctorDecide(ctx, d)
	expect(t, r, e, "", 40901)
	m.locked = false
	before := string(m.sessions[id].Transcript)
	m.busy = true
	r, e = m.DoctorDecide(ctx, d)
	expect(t, r, e, fsm.StateBusy, 50301)
	if before != string(m.sessions[id].Transcript) || m.queries != 1 {
		t.Fatal("busy mutated snapshot")
	}
	m.busy = false
	m.latest = []string{"青霉素"}
	r, e = m.DoctorDecide(ctx, d)
	expect(t, r, e, "", 40001)
	if len(m.orders) != 0 || !strings.Contains(r.Base.Msg, "青霉素") {
		t.Fatal(r)
	}
	d.RxItems[0].DrugId = 2
	d.RxItems[0].Boxes = 4
	r, e = m.DoctorDecide(ctx, d)
	expect(t, r, e, "", 40902)
	d.RxItems[0].Boxes = 2
	m.sold = 1
	r, e = m.DoctorDecide(ctx, d)
	expect(t, r, e, "", 40902)
	if m.active[id] != "B" || len(m.orders) != 1 {
		t.Fatal("did not preserve doctor queue")
	}
	m.timeout = true
	if _, e = m.DoctorDecide(ctx, d); !errors.Is(e, context.DeadlineExceeded) {
		t.Fatal(e)
	}
	m.timeout = false
	r, e = m.DoctorDecide(ctx, d)
	expect(t, r, e, fsm.StatePaid, 0)
	if m.orders[1].PrescriptionId != m.orders[2].PrescriptionId || r.Prescription.TotalAmountCents != 246 || r.Prescription.PickupCode != "PICK-123456" || m.active[id] != "" {
		t.Fatal(r)
	}
	for _, req := range m.orders[1:] {
		if len(req.ItemDetails) != 1 || *req.ItemDetails[0] != billing.OrderItem(*r.Prescription.Items[0]) {
			t.Fatal("billing and retry must receive the same signed drug snapshot")
		}
	}
	r, e = m.GetLiveSession(ctx, &c.GetLiveSessionReq{SessionId: id, PatientId: "X"})
	expect(t, r, e, "", 40101)
	r, e = m.GetLiveSession(ctx, &c.GetLiveSessionReq{SessionId: id, PatientId: "P"})
	expect(t, r, e, fsm.StatePaid, 0)
	if r.Prescription.Items[0].Spec != "实时规格" {
		t.Fatal(r)
	}
}

func TestAIStockReplacement(t *testing.T) {
	for _, sold := range []int{1, 3} {
		m := setup()
		m.sold = sold
		m.unpaid = true
		for i := range 3 {
			d := step("PRESCRIBE")
			d.RxItems[0].DrugID = int64(i%2 + 1)
			m.steps = append(m.steps, step("QUERY"), d)
		}
		r, e := m.StartSession(t.Context(), start(""))
		for i, in := range m.inputs {
			if in.DrugQueryUsed != (i%2 == 1) {
				t.Fatalf("query budget inconsistent at call %d", i)
			}
		}
		if sold == 3 {
			expect(t, r, e, "", 40902)
			if len(m.orders) != 3 || len(m.events) != 0 {
				t.Fatal("retry cap")
			}
			continue
		}
		expect(t, r, e, fsm.StateWaitPay, 0)
		if len(m.orders) != 2 || m.inputs[2].Feedback == "" || !strings.Contains(string(m.inputs[0].Record), "上次主诉") || r.Prescription.Items[0].DrugId != 2 || m.events[1].EventType != contract.EventPrescriptionIssued {
			t.Fatal(r)
		}
	}
}

func TestQuestionBudget(t *testing.T) {
	ctx := t.Context()
	m := setup()
	for range 9 {
		m.steps = append(m.steps, step("ASK"))
	}
	r, e := m.StartSession(ctx, start(""))
	expect(t, r, e, fsm.StateConsulting, 0)
	chat := &c.ChatReq{SessionId: r.SessionId, PatientId: "P", Message: "回复"}
	for range 7 {
		r, e = m.Chat(ctx, chat)
		expect(t, r, e, fsm.StateConsulting, 0)
	}
	r, e = m.Chat(ctx, chat)
	expect(t, r, e, "", 40001)
	m.steps = []engine.Decision{step("ADVISE_EXAM"), step("ASK"), step("ASK"), step("EMERGENCY")}
	r, e = m.Chat(ctx, chat)
	expect(t, r, e, fsm.StateWaitExam, 0)
	r, e = m.SubmitExamResult_(ctx, &c.SubmitExamResultReq{SessionId: chat.SessionId, PatientId: "P", ExamResults: []*c.ExamItemResult_{{ExamName: "检查", Summary: "结果", ReportedAt: "2026-01-01"}}})
	expect(t, r, e, fsm.StateConsulting, 0)
	r, e = m.Chat(ctx, chat)
	expect(t, r, e, fsm.StateConsulting, 0)
	r, e = m.Chat(ctx, chat)
	expect(t, r, e, fsm.StateEmergency, 0)
	if m.inputs[len(m.inputs)-1].Remaining != 0 {
		t.Fatal("budget")
	}
}

func TestPublishReplay(t *testing.T) {
	m := setup()
	ctx := metainfo.WithPersistentValue(t.Context(), "x-request-id", "request1")
	m.failPublish = true
	if _, e := m.StartSession(ctx, start(fsm.ModeHuman)); e == nil {
		t.Fatal("expected failure")
	}
	m.failPublish = false
	r, e := m.StartSession(ctx, start(fsm.ModeHuman))
	expect(t, r, e, fsm.StateWaitDoctor, 0)
	if len(m.events) != 2 || m.events[0].EventID != m.events[1].EventID || m.reads != 1 {
		t.Fatal("event replay")
	}
}

func TestAIRejectsUnsafeAndUnverifiedPrescription(t *testing.T) {
	for _, query := range []bool{true, false} {
		m := setup()
		m.prior = []string{"青霉素过敏"}
		if query {
			m.steps = append(m.steps, step("QUERY"))
		}
		m.steps = append(m.steps, step("PRESCRIBE"))
		r, e := m.StartSession(t.Context(), start(""))
		expect(t, r, e, "", 40001)
		if len(m.orders) != 0 || len(m.events) != 0 || len(m.sessions) != 0 {
			t.Fatal("invalid prescription committed")
		}
	}
}

func TestAIPharmacyBusy(t *testing.T) {
	m := setup()
	m.steps = []engine.Decision{step("ASK"), step("QUERY")}
	r, e := m.StartSession(t.Context(), start(""))
	expect(t, r, e, fsm.StateConsulting, 0)
	m.busy = true
	before := m.sessions[r.SessionId]
	r, e = m.Chat(t.Context(), &c.ChatReq{SessionId: r.SessionId, PatientId: "P", Message: "回复"})
	expect(t, r, e, fsm.StateBusy, 50301)
	if string(m.sessions[r.SessionId].Transcript) != string(before.Transcript) || len(m.events) != 1 {
		t.Fatal("changed snapshot on 50301")
	}
}

func TestAISelfCorrectionOnAllergyAndInvalidToolOutput(t *testing.T) {
	m := setup()
	m.Service.SelfFixLimit = 2
	m.prior = []string{"青霉素过敏"}
	// Step 1: query valid whitelist drugs -> Step 2: AI mistakenly prescribes penicillin (drug 1) ->
	// allergy guard rejects & feeds back -> Step 3: AI switches to Loratadine (drug 2) -> succeeds!
	badRx := step("PRESCRIBE")
	badRx.RxItems[0].DrugID = 1
	goodRx := step("PRESCRIBE")
	goodRx.RxItems[0].DrugID = 2
	m.steps = []engine.Decision{step("QUERY"), badRx, goodRx}
	r, e := m.StartSession(t.Context(), start(""))
	expect(t, r, e, fsm.StatePaid, 0)
	if r.Prescription == nil || r.Prescription.Items[0].DrugId != 2 {
		t.Fatalf("expected AI to self-correct to drug 2, got %+v", r)
	}
	if len(m.inputs) != 3 || !strings.Contains(m.inputs[2].Feedback, "青霉素") {
		t.Fatalf("expected allergy feedback on retry, got %+v", m.inputs)
	}
}

func TestTriageRecommendSelfCorrection(t *testing.T) {
	validRanking := engine.Ranking{
		Department: "呼吸内科",
		Summary:    "建议呼吸内科就诊",
		Matches: []engine.Match{
			{ID: "A", Score: 90, Reason: "专业"},
			{ID: "B", Score: 90, Reason: "专业"},
			{ID: "C", Score: 39, Reason: "不匹配"},
		},
	}

	t.Run("retries on ErrInvalidToolOutput", func(t *testing.T) {
		m := setup()
		m.Service.SelfFixLimit = 1
		m.evals = []evalResult{
			{err: fmt.Errorf("unexpected triage tool: %w", openaicompat.ErrInvalidToolOutput)},
			{ranking: validRanking},
		}
		resp, err := m.TriageRecommend(t.Context(), &c.TriageRecommendReq{PatientId: "P", ChiefComplaint: "咳嗽两天"})
		if err != nil || resp == nil || resp.Base.Code != 0 || len(resp.Doctors) != 3 || resp.Doctors[0].DoctorId != "B" {
			t.Fatalf("expected retry success, got resp=%+v err=%v", resp, err)
		}
		if m.evalCalls != 2 {
			t.Fatalf("expected 2 Evaluate calls, got %d", m.evalCalls)
		}
	})

	t.Run("retries on incomplete matches", func(t *testing.T) {
		m := setup()
		m.Service.SelfFixLimit = 1
		m.evals = []evalResult{
			{ranking: engine.Ranking{
				Department: "呼吸内科",
				Matches: []engine.Match{
					{ID: "A", Score: 90, Reason: "专业"},
					{ID: "B", Score: 90, Reason: "专业"},
				},
			}},
			{ranking: validRanking},
		}
		resp, err := m.TriageRecommend(t.Context(), &c.TriageRecommendReq{PatientId: "P", ChiefComplaint: "咳嗽两天"})
		if err != nil || resp == nil || resp.Base.Code != 0 || len(resp.Doctors) != 3 || resp.Doctors[0].DoctorId != "B" {
			t.Fatalf("expected retry success on incomplete matches, got resp=%+v err=%v", resp, err)
		}
		if m.evalCalls != 2 {
			t.Fatalf("expected 2 Evaluate calls, got %d", m.evalCalls)
		}
	})

	t.Run("does not retry when SelfFixLimit is 0", func(t *testing.T) {
		m := setup()
		m.Service.SelfFixLimit = 0
		m.evals = []evalResult{
			{err: fmt.Errorf("bad json: %w", openaicompat.ErrInvalidToolOutput)},
			{ranking: validRanking},
		}
		if _, err := m.TriageRecommend(t.Context(), &c.TriageRecommendReq{PatientId: "P", ChiefComplaint: "咳嗽两天"}); !errors.Is(err, openaicompat.ErrInvalidToolOutput) {
			t.Fatalf("expected ErrInvalidToolOutput without retry, got %v", err)
		}
		if m.evalCalls != 1 {
			t.Fatalf("expected 1 Evaluate call when SelfFixLimit=0, got %d", m.evalCalls)
		}
	})
}

func TestDeterministicEmergencyPreGuard(t *testing.T) {
	ctx := t.Context()

	positives := []string{
		"突发剧烈胸痛，大汗淋漓",
		"左胸压榨性胸痛30分钟",
		"突然呼吸困难，喘不上气",
		"家里老人意识模糊，叫不醒",
		"患者意识丧失两分钟",
		"突发昏迷不醒",
		"外伤后大出血",
		"突然口角歪斜，说话不清",
		"右侧肢体偏瘫",
		"老人突发偏瘫",
		"异物卡喉窒息",
		"非常严重的呼吸困难",
		"无发热但呼吸困难",
	}
	for _, complaint := range positives {
		t.Run("positive/"+complaint, func(t *testing.T) {
			m := setup()
			r, err := m.StartSession(ctx, &c.StartSessionReq{PatientId: "P", ChiefComplaint: complaint})
			expect(t, r, err, fsm.StateEmergency, 0)
			if r.ActionKind != engine.KindEmergency {
				t.Fatalf("expected ActionKind=%s, got %s", engine.KindEmergency, r.ActionKind)
			}
			if len(m.inputs) != 0 {
				t.Fatalf("expected LLM Step not to be called on emergency pre-guard, got %d calls", len(m.inputs))
			}
			if len(m.events) == 0 || m.events[len(m.events)-1].EventType != contract.EventSessionClosed {
				t.Fatalf("expected session closed event, got %+v", m.events)
			}
		})
	}

	t.Run("positive_in_chat_followup", func(t *testing.T) {
		m := setup()
		m.steps = []engine.Decision{step("ASK")}
		r, err := m.StartSession(ctx, &c.StartSessionReq{PatientId: "P", ChiefComplaint: "轻微咳嗽两天"})
		expect(t, r, err, fsm.StateConsulting, 0)
		r, err = m.Chat(ctx, &c.ChatReq{SessionId: r.SessionId, PatientId: "P", Message: "刚突然呼吸困难，喘不过气"})
		expect(t, r, err, fsm.StateEmergency, 0)
		if len(m.inputs) != 1 {
			t.Fatalf("expected no second LLM call on chat emergency pre-guard, got %d", len(m.inputs))
		}
	})

	negated := []string{
		"刚起半天，无胸闷呼吸困难",
		"双侧手臂皮肤红疹瘙痒两天，无发热呼吸困难，既往无其他慢性病",
		"无发热呼吸困难",
		"咳嗽两天，没有呼吸困难，否认剧烈胸痛",
		"外伤擦破皮，未见大出血，不伴意识模糊",
		"头晕，已排除口角歪斜，非昏迷状态",
		"胸闷，并非压榨性胸痛，无肢体偏瘫",
	}
	for _, text := range negated {
		t.Run("negated/"+text, func(t *testing.T) {
			m := setup()
			m.steps = []engine.Decision{step("ASK")}
			r, err := m.StartSession(ctx, &c.StartSessionReq{PatientId: "P", ChiefComplaint: text})
			expect(t, r, err, fsm.StateConsulting, 0)
			if len(m.inputs) != 1 {
				t.Fatalf("expected negated input to proceed to LLM, got %d calls", len(m.inputs))
			}
		})
	}

	t.Run("negated_in_chat_followup", func(t *testing.T) {
		m := setup()
		m.steps = []engine.Decision{step("ASK"), step("ASK")}
		r, err := m.StartSession(ctx, &c.StartSessionReq{PatientId: "P", ChiefComplaint: "皮肤起风团"})
		expect(t, r, err, fsm.StateConsulting, 0)
		r, err = m.Chat(ctx, &c.ChatReq{SessionId: r.SessionId, PatientId: "P", Message: "刚起半天，无胸闷呼吸困难"})
		expect(t, r, err, fsm.StateConsulting, 0)
		if len(m.inputs) != 2 {
			t.Fatalf("expected negated chat message to proceed to LLM, got %d calls", len(m.inputs))
		}
	})
}

type slowModelTransport time.Duration

func (delay slowModelTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	defer req.Body.Close()
	select {
	case <-req.Context().Done():
		return nil, req.Context().Err()
	case <-time.After(time.Duration(delay)):
		const body = `{"choices":[{"message":{"tool_calls":[{"function":{"name":"ask_patient","arguments":"{\"question\":\"追问\"}"}}]}}]}`
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	}
}

func TestSlowAIChat(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := setup()
		m.steps = []engine.Decision{step(engine.KindAsk)}
		r, err := m.StartSession(t.Context(), start(fsm.ModeAI))
		expect(t, r, err, fsm.StateConsulting, 0)
		client := openaicompat.New("https://model.invalid", "test", "test")
		m.Service.Engine = engine.Model{Client: client}
		req := &c.ChatReq{SessionId: r.SessionId, PatientId: "P", Message: "回复"}
		client.HTTP.Transport = slowModelTransport(18 * time.Second)
		r, err = m.Chat(t.Context(), req)
		expect(t, r, err, fsm.StateConsulting, 0)

		turns := m.sessions[req.SessionId].TurnCount
		client.HTTP.Transport = slowModelTransport(time.Minute)
		r, err = m.Chat(t.Context(), req)
		expect(t, r, err, "", 50401)
		if m.sessions[req.SessionId].TurnCount != turns || m.locked {
			t.Fatal("timeout advanced the session or left the lock held")
		}
	})
}

func TestAIUsesHospitalCatalogWithoutIssuingAnOrder(t *testing.T) {
	m := setup()
	m.steps = []engine.Decision{step(engine.KindAdviseExam)}
	ctx := metainfo.WithPersistentValue(t.Context(), contract.ExamCatalogHeader, `[{"code":"CBC","name":"血常规","price_cents":2000}]`)
	r, err := m.StartSession(ctx, start(fsm.ModeAI))
	expect(t, r, err, fsm.StateWaitExam, 0)
	if len(m.inputs) != 1 || len(m.inputs[0].ExamCatalog) != 1 || m.inputs[0].ExamCatalog[0].PriceCents != 2000 || len(m.orders) != 0 {
		t.Fatal("missing catalog or unexpected billing")
	}
}
