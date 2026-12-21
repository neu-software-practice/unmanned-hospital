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
)

func (s *Service) infer(ctx context.Context, t *turn) error {
	in := engine.Input{Record: t.PatientRecordSummary, Messages: t.Messages, Remaining: 8 + t.Bonus - t.Questions}
	queried := false
	for swaps := 0; ; {
		step, err := s.Engine.Step(ctx, in)
		if err != nil {
			return err
		}
		if step.Action == nil {
			return errors.New("missing model decision")
		}
		t.audit = append(t.audit, step.Audit)
		if step.Action.ActionKind == "QUERY" {
			if queried {
				return errno.ErrInvalidParam
			}
			queried = true
			in.Drugs, err = s.query(ctx, t, step.DrugNames)
			if err != nil {
				return err
			}
			t.audit[len(t.audit)-1].ResultJSON = string(t.VerifiedDrugs)
			continue
		}
		err = s.ApplyDecision(ctx, t, step.Action, in.Drugs)
		if !errors.Is(err, errno.ErrInsufficientStock) || swaps >= 2 {
			return err
		}
		swaps++
		in.Feedback = "库存不足，请从已核实的其他药品中换药，或重新查询，失败处方：" + string(encode(step.Action.RxItems))
		t.audit[len(t.audit)-1].ResultJSON = string(encode(errno.ToBaseResp(err)))
		queried = false
		t.FSMState = fsm.Prescribing
	}
}

// ApplyDecision is shared by model tool calls and doctor actions under the session lock.
func (s *Service) ApplyDecision(ctx context.Context, t *turn, d *c.DoctorDecideReq, drugs []*pharmacy.DrugSpecInfo) error {
	if t.ConsultMode == fsm.AI && d.ActionKind == "EMERGENCY" {
		t.respond(fsm.Emergency, "EMERGENCY", "可能存在紧急情况，请立即联系当地急救服务。")
		t.advice = t.Last.ReplyText
		return nil
	}
	if err := fsm.Validate(d); err != nil {
		return err
	}
	switch d.ActionKind {
	case "ASK":
		if t.ConsultMode == fsm.AI {
			if t.Questions >= 8+t.Bonus {
				return errno.ErrInvalidParam.WithMsg("追问次数已达上限")
			}
			t.Questions++
		}
		t.respond(fsm.Consulting, "ASK", d.Question)
	case "ADVISE_EXAM":
		a := d.ExamAdvice
		t.respond(fsm.Exam, "ADVISE_EXAM", a.PreliminaryJudgment+"\n"+strings.Join(a.SuggestedExams, "、")+"\n"+a.Advice)
		t.Last.ExamAdvice = a
	case "ADVICE_ONLY":
		t.diagnosis, t.advice = d.Diagnosis, d.Advice
		t.respond(fsm.Completed, d.ActionKind, d.Diagnosis+"\n"+d.Advice)
	case "PRESCRIBE":
		if t.ConsultMode == fsm.Human {
			var names []string
			for _, x := range d.RxItems {
				names = append(names, catalog[x.DrugId].Name)
			}
			var err error
			drugs, err = s.query(ctx, t, names)
			if err != nil {
				return err
			}
		} else if t.FSMState != fsm.Prescribing {
			return errno.ErrInvalidParam
		}
		return s.prescribe(ctx, t, d, drugs)
	}
	return nil
}

var catalog = func() map[int64]drugcatalog.CatalogItem {
	m := map[int64]drugcatalog.CatalogItem{}
	for _, x := range drugcatalog.All() {
		m[x.DrugID] = x
	}
	return m
}()

func (s *Service) query(ctx context.Context, t *turn, names []string) ([]*pharmacy.DrugSpecInfo, error) {
	if len(names) == 0 || len(names) > 20 {
		return nil, errno.ErrInvalidParam
	}
	allowed := map[string]bool{}
	for _, x := range catalog {
		allowed[x.Name] = true
	}
	requested := map[string]bool{}
	for _, n := range names {
		if !allowed[n] || requested[n] {
			return nil, errno.ErrInvalidParam
		}
		requested[n] = true
	}
	t.FSMState = fsm.Query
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
		if x == nil || !requested[x.Name] || catalog[x.DrugId].Name != x.Name || blank(x.Spec) || x.UnitPriceCents <= 0 {
			return nil, errors.New("invalid pharmacy result")
		}
		drugs = append(drugs, x)
	}
	t.VerifiedDrugs = encode(drugs)
	t.FSMState = fsm.Prescribing
	return drugs, nil
}

func (s *Service) prescribe(ctx context.Context, t *turn, d *c.DoctorDecideReq, drugs []*pharmacy.DrugSpecInfo) error {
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
	rx := &c.PrescriptionDTO{PrescriptionId: idgen.NewPrescriptionID(), Diagnosis: d.Diagnosis, Basis: d.Basis, Advice: d.Advice}
	for _, item := range d.RxItems {
		x := specs[item.DrugId]
		if x == nil || x.Status != 1 || x.Stock < item.Boxes {
			return errno.ErrInsufficientStock
		}
		for _, a := range allergies {
			for _, tag := range catalog[x.DrugId].ContraindicatedAllergens {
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
	prev.Transcript = encode(prev.history)
	if err = s.Sessions.Save(ctx, &prev.SessionSnapshot); err != nil {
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
			prev.Transcript = encode(prev.history)
			if e = s.Sessions.Save(ctx, &prev.SessionSnapshot); e != nil {
				return e
			}
			t.original = prev.SessionSnapshot
		}
		return err
	}
	if order.OrderNo == "" || order.SessionId != t.SessionID || order.PrescriptionId != rx.PrescriptionId || order.TotalAmountCents != rx.TotalAmountCents {
		return errors.New("inconsistent billing result")
	}
	state := fsm.WaitPay
	switch order.Status {
	case "PAID":
		if order.PickupCode == "" {
			return errors.New("missing pickup code")
		}
		state = fsm.Paid
		rx.PickupCode = order.PickupCode
	case "UNPAID":
	default:
		return errors.New("unexpected billing status")
	}
	rx.PayOrderNo, rx.PayStatus = order.OrderNo, order.Status
	rx.BalancePaidCents, rx.CurrentBalanceCents = order.BalancePaidCents, order.CurrentBalanceCents
	t.Settlement = nil
	t.diagnosis, t.advice = rx.Diagnosis, rx.Advice
	t.respond(state, "PRESCRIBE", rx.Diagnosis+"\n"+rx.Advice)
	t.Last.Prescription = rx
	return nil
}
