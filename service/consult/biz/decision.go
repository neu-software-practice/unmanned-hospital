package biz

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"time"

	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing"
	c "github.com/neu-software-practice/unmanned-hospital/kitex_gen/consult"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/record"
	"github.com/neu-software-practice/unmanned-hospital/pkg/drugcatalog"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/pkg/idgen"
	"github.com/neu-software-practice/unmanned-hospital/service/consult/engine"
	"github.com/neu-software-practice/unmanned-hospital/service/consult/fsm"
	"github.com/neu-software-practice/unmanned-hospital/service/consult/openaicompat"
)

type clinicalDecision struct {
	kind       string
	question   string
	diagnosis  string
	basis      string
	advice     string
	examAdvice *c.ExamAdviceDTO
	rxItems    []engine.RxItem
}

func decisionFromDoctor(q *c.DoctorDecideReq) clinicalDecision {
	items := make([]engine.RxItem, 0, len(q.RxItems))
	for _, x := range q.RxItems {
		if x == nil {
			items = append(items, engine.RxItem{})
			continue
		}
		items = append(items, engine.RxItem{
			DrugID:    x.DrugId,
			Boxes:     x.Boxes,
			Dosage:    x.Dosage,
			Frequency: x.Frequency,
			Duration:  x.Duration,
		})
	}
	return clinicalDecision{
		kind:       q.ActionKind,
		question:   q.Question,
		diagnosis:  q.Diagnosis,
		basis:      q.Basis,
		advice:     q.Advice,
		examAdvice: q.ExamAdvice,
		rxItems:    items,
	}
}

func decisionFromEngine(d engine.Decision) clinicalDecision {
	out := clinicalDecision{
		kind:      d.Kind,
		question:  d.Question,
		diagnosis: d.Diagnosis,
		basis:     d.Basis,
		advice:    d.Advice,
		rxItems:   d.RxItems,
	}
	if d.ExamAdvice != nil {
		out.examAdvice = &c.ExamAdviceDTO{
			PreliminaryJudgment: d.ExamAdvice.PreliminaryJudgment,
			SuggestedExams:      d.ExamAdvice.SuggestedExams,
			Advice:              d.ExamAdvice.Advice,
		}
	}
	return out
}

func toEngineMessages(msgs []*c.DoctorSessionMessage) []engine.Message {
	out := make([]engine.Message, 0, len(msgs))
	for _, m := range msgs {
		if m == nil {
			continue
		}
		out = append(out, engine.Message{
			Role:        m.Role,
			Content:     m.Content,
			MediaIDs:    m.MediaIds,
			CreatedAtMs: m.CreatedAtMs,
		})
	}
	return out
}

func toEngineDrugs(drugs []*pharmacy.DrugSpecInfo) []engine.DrugSpec {
	out := make([]engine.DrugSpec, 0, len(drugs))
	for _, x := range drugs {
		if x == nil {
			continue
		}
		out = append(out, engine.DrugSpec{
			DrugID:         x.DrugId,
			Name:           x.Name,
			Spec:           x.Spec,
			UnitPriceCents: x.UnitPriceCents,
			Stock:          x.Stock,
			Status:         x.Status,
		})
	}
	return out
}

func validateDecision(d clinicalDecision) error {
	switch d.kind {
	case engine.KindAsk:
		if !blank(d.question) {
			return nil
		}
	case engine.KindAdviseExam:
		a := d.examAdvice
		if a != nil && len(a.SuggestedExams) > 0 && !blank(a.PreliminaryJudgment) && !blank(a.Advice) {
			for _, e := range a.SuggestedExams {
				if blank(e) {
					return errno.ErrInvalidParam
				}
			}
			return nil
		}
	case engine.KindAdviceOnly:
		if !blank(d.diagnosis) && !blank(d.advice) {
			return nil
		}
	case engine.KindPrescribe:
		if blank(d.diagnosis) || blank(d.advice) || len(d.rxItems) == 0 || len(d.rxItems) > 20 {
			return errno.ErrInvalidParam
		}
		seen := map[int64]bool{}
		for _, x := range d.rxItems {
			if x.DrugID <= 0 || seen[x.DrugID] || x.Boxes <= 0 || blank(x.Dosage) || blank(x.Duration) || blank(x.Frequency) {
				return errno.ErrInvalidParam
			}
			seen[x.DrugID] = true
		}
		return nil
	}
	return errno.ErrInvalidParam
}

func (s *Service) infer(ctx context.Context, t *turn) error {
	ctx = openaicompat.WithAuditSession(ctx, t.SessionID)
	var turnMedia []string
	if t.input != nil {
		turnMedia = t.input.MediaIds
	}
	in := engine.Input{
		Record:    t.PatientRecordSummary,
		Messages:  toEngineMessages(t.Messages),
		MediaIDs:  turnMedia,
		Remaining: 8 + t.Bonus - t.Questions,
	}
	var verified []*pharmacy.DrugSpecInfo
	for swaps, fixes := 0, 0; ; {
		step, err := s.Engine.Step(ctx, in)
		if err != nil {
			if errors.Is(err, openaicompat.ErrInvalidToolOutput) && fixes < s.SelfFixLimit && ctx.Err() == nil {
				fixes++
				in.Feedback = "上一次输出格式无效（必须调用恰好一个可用工具并返回合法 JSON 对象参数），请严格按工具定义重试。"
				continue
			}
			return mapLLMError(err)
		}
		if step.Kind == "" {
			return errors.New("missing model decision")
		}
		t.audit = append(t.audit, step.Audit)
		if step.Kind == engine.KindQuery {
			if in.DrugQueryUsed {
				return errno.ErrInvalidParam
			}
			verified, err = s.query(ctx, t, step.DrugNames)
			if err != nil {
				if errors.Is(err, errno.ErrInvalidParam) && fixes < s.SelfFixLimit && ctx.Err() == nil {
					fixes++
					in.Feedback = "查药参数无效：请仅从药房白名单中选择 1-20 种不重复的标准药品通用名重试。"
					t.audit[len(t.audit)-1].ResultJSON = string(encode(errno.ToBaseResp(err)))
					continue
				}
				return err
			}
			in.DrugQueryUsed = true
			in.Drugs = toEngineDrugs(verified)
			in.DrugsVerified = true
			t.audit[len(t.audit)-1].ResultJSON = string(t.VerifiedDrugs)
			continue
		}
		if step.Kind == engine.KindEmergency {
			t.respond(fsm.StateEmergency, engine.KindEmergency, "可能存在紧急情况，请立即联系当地急救服务。")
			t.advice = t.Last.ReplyText
			return nil
		}
		err = s.applyDecision(ctx, t, decisionFromEngine(step), verified)
		if errors.Is(err, errno.ErrInsufficientStock) && swaps < 2 {
			swaps++
			in.Feedback = "库存不足，请从已核实的其他药品中换药，或重新查询，失败处方：" + string(encode(step.RxItems))
			t.audit[len(t.audit)-1].ResultJSON = string(encode(errno.ToBaseResp(err)))
			in.DrugQueryUsed = false
			t.FSMState = fsm.StatePrescribing
			continue
		}
		if errors.Is(err, errno.ErrInvalidParam) && fixes < s.SelfFixLimit && ctx.Err() == nil {
			fixes++
			in.Feedback = "处方或决策校验未通过（" + err.Error() + "），请修正后重新调用工具（若因过敏禁忌请更换安全替代药或改为 finish_advice_only）。"
			t.audit[len(t.audit)-1].ResultJSON = string(encode(errno.ToBaseResp(err)))
			continue
		}
		return err
	}
}

// applyDecision is shared by model tool calls and human doctor actions under the session lock.
func (s *Service) applyDecision(ctx context.Context, t *turn, d clinicalDecision, drugs []*pharmacy.DrugSpecInfo) error {
	if err := validateDecision(d); err != nil {
		return err
	}
	switch d.kind {
	case engine.KindAsk:
		if t.ConsultMode == fsm.ModeAI {
			if t.Questions >= 8+t.Bonus {
				return errno.ErrInvalidParam.WithMsg("追问次数已达上限")
			}
			t.Questions++
		}
		t.respond(fsm.StateConsulting, engine.KindAsk, d.question)
	case engine.KindAdviseExam:
		a := d.examAdvice
		t.respond(fsm.StateWaitExam, engine.KindAdviseExam, a.PreliminaryJudgment+"\n"+strings.Join(a.SuggestedExams, "、")+"\n"+a.Advice)
		t.Last.ExamAdvice = a
	case engine.KindAdviceOnly:
		t.diagnosis, t.advice = d.diagnosis, d.advice
		t.respond(fsm.StateCompleted, d.kind, d.diagnosis+"\n"+d.advice)
	case engine.KindPrescribe:
		if t.ConsultMode == fsm.ModeHuman {
			var names []string
			for _, x := range d.rxItems {
				names = append(names, catalogByID[x.DrugID].Name)
			}
			var err error
			drugs, err = s.query(ctx, t, names)
			if err != nil {
				return err
			}
		} else if t.FSMState != fsm.StatePrescribing {
			return errno.ErrInvalidParam
		}
		return s.prescribe(ctx, t, d, drugs)
	}
	return nil
}

var catalogByID, allowedNames = func() (map[int64]drugcatalog.CatalogItem, map[string]bool) {
	byID := map[int64]drugcatalog.CatalogItem{}
	names := map[string]bool{}
	for _, d := range drugcatalog.All() {
		byID[d.DrugID] = d
		names[d.Name] = true
	}
	return byID, names
}()

func (s *Service) query(ctx context.Context, t *turn, names []string) ([]*pharmacy.DrugSpecInfo, error) {
	if len(names) == 0 || len(names) > 20 {
		return nil, errno.ErrInvalidParam
	}
	requested := map[string]bool{}
	for _, n := range names {
		if !allowedNames[n] || requested[n] {
			return nil, errno.ErrInvalidParam
		}
		requested[n] = true
	}
	ctx, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
	defer cancel()
	r, err := s.Pharmacy.QueryDrugSpecs(ctx, &pharmacy.QueryDrugSpecsReq{DrugNames: names})
	if err != nil {
		return nil, err
	}
	if r == nil {
		return nil, errors.New("empty pharmacy response")
	}
	if err = check(r.Base); err != nil {
		return nil, err
	}
	drugs := []*pharmacy.DrugSpecInfo{}
	for _, x := range r.Drugs {
		if x == nil || !requested[x.Name] || catalogByID[x.DrugId].Name != x.Name || blank(x.Spec) || x.UnitPriceCents <= 0 {
			return nil, errors.New("invalid pharmacy result")
		}
		drugs = append(drugs, x)
	}
	t.VerifiedDrugs = encode(drugs)
	t.FSMState = fsm.StatePrescribing
	return drugs, nil
}

func (s *Service) prescribe(ctx context.Context, t *turn, d clinicalDecision, drugs []*pharmacy.DrugSpecInfo) error {
	r, err := read(ctx, func(ctx context.Context) (*record.GetPatientProfileResp, error) {
		return s.Record.GetPatientProfile(ctx, &record.GetPatientProfileReq{PatientId: t.PatientID})
	})
	if err != nil {
		return err
	}
	if r.Profile == nil || r.Profile.PatientId != t.PatientID {
		return errors.New("invalid patient profile")
	}
	var summary record.MedicalRecordSummary
	if err = json.Unmarshal(t.PatientRecordSummary, &summary); err != nil {
		return err
	}
	if summary.PatientId != t.PatientID {
		return errno.ErrUnauthorized
	}
	allergies := append(summary.Allergies, r.Profile.Allergies...)
	specs := map[int64]*pharmacy.DrugSpecInfo{}
	for _, x := range drugs {
		specs[x.DrugId] = x
	}
	rx := &c.PrescriptionDTO{PrescriptionId: idgen.NewPrescriptionID(), Diagnosis: d.diagnosis, Basis: d.basis, Advice: d.advice}
	for _, item := range d.rxItems {
		x := specs[item.DrugID]
		if x == nil || x.Status != 1 || x.Stock < item.Boxes {
			return errno.ErrInsufficientStock
		}
		for _, a := range allergies {
			for _, tag := range catalogByID[x.DrugId].ContraindicatedAllergens {
				if strings.Contains(strings.ToLower(a), strings.ToLower(tag)) {
					return errno.ErrInvalidParam.WithMsg(x.Name + " 禁忌过敏原：" + tag)
				}
			}
		}
		if x.UnitPriceCents > (math.MaxInt64-rx.TotalAmountCents)/int64(item.Boxes) {
			return errno.ErrInvalidParam
		}
		rx.TotalAmountCents += int64(item.Boxes) * x.UnitPriceCents
		rx.Items = append(rx.Items, &c.PrescriptionItemDTO{
			DrugId:         x.DrugId,
			DrugName:       x.Name,
			Spec:           x.Spec,
			Boxes:          item.Boxes,
			UnitPriceCents: x.UnitPriceCents,
			Dosage:         item.Dosage,
			Frequency:      item.Frequency,
			Duration:       item.Duration,
		})
	}
	// Preserve the previous visible turn until billing confirms the outcome.
	// A transport failure can mean billing already committed. Replay exactly
	// this prescription ID and body, never generate a second charge.
	prev, err := decode(&t.original)
	if err != nil {
		return err
	}
	prev.Settlement = &settlement{Fingerprint: t.fingerprint, Rx: rx, Audit: t.audit}
	if err = s.save(ctx, prev); err != nil {
		return err
	}
	return s.settle(ctx, t, rx)
}

func (s *Service) settle(ctx context.Context, t *turn, rx *c.PrescriptionDTO) error {
	req := &billing.CreateAndSettleOrderReq{SessionId: t.SessionID, PatientId: t.PatientID, PrescriptionId: rx.PrescriptionId, TotalAmountCents: rx.TotalAmountCents}
	for _, x := range rx.Items {
		req.Items = append(req.Items, &pharmacy.DispenseItem{DrugId: x.DrugId, Boxes: x.Boxes})
	}
	sub, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	order, err := s.Billing.CreateAndSettleOrder(sub, req)
	if err != nil {
		return err
	}
	if order == nil {
		return errors.New("missing billing result")
	}
	if err = check(order.Base); err != nil {
		if errors.Is(err, errno.ErrInsufficientStock) || errors.Is(err, errno.ErrInvalidParam) {
			prev, e := decode(&t.original)
			if e != nil {
				return e
			}
			prev.Settlement = nil
			if e = s.save(ctx, prev); e != nil {
				return e
			}
			t.original = prev.SessionSnapshot
		}
		return err
	}
	if order.OrderNo == "" || order.SessionId != t.SessionID || order.PrescriptionId != rx.PrescriptionId || order.TotalAmountCents != rx.TotalAmountCents {
		return errors.New("inconsistent billing result")
	}
	state := fsm.StateWaitPay
	switch order.Status {
	case "PAID":
		if order.PickupCode == "" {
			return errors.New("missing pickup code")
		}
		state = fsm.StatePaid
		rx.PickupCode = order.PickupCode
	case "UNPAID":
	default:
		return errors.New("unexpected billing status")
	}
	rx.PayOrderNo, rx.PayStatus = order.OrderNo, order.Status
	rx.BalancePaidCents, rx.CurrentBalanceCents = order.BalancePaidCents, order.CurrentBalanceCents
	t.Settlement = nil
	t.diagnosis, t.advice = rx.Diagnosis, rx.Advice
	t.respond(state, engine.KindPrescribe, rx.Diagnosis+"\n"+rx.Advice)
	t.Last.Prescription = rx
	return nil
}
