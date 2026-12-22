package biz

import (
	"context"

	c "github.com/neu-software-practice/unmanned-hospital/kitex_gen/consult"
	"github.com/neu-software-practice/unmanned-hospital/pkg/contract"
	"github.com/neu-software-practice/unmanned-hospital/pkg/idgen"
	"github.com/neu-software-practice/unmanned-hospital/service/consult/fsm"
)

func prescriptionPayload(rx *c.PrescriptionDTO) contract.PrescriptionPayload {
	items := make([]contract.PrescriptionItemPayload, 0, len(rx.Items))
	for _, it := range rx.Items {
		if it == nil {
			continue
		}
		items = append(items, contract.PrescriptionItemPayload{
			DrugID:         it.DrugId,
			DrugName:       it.DrugName,
			Spec:           it.Spec,
			Boxes:          it.Boxes,
			UnitPriceCents: it.UnitPriceCents,
			Dosage:         it.Dosage,
			Frequency:      it.Frequency,
			Duration:       it.Duration,
		})
	}
	return contract.PrescriptionPayload{
		PrescriptionID:      rx.PrescriptionId,
		Diagnosis:           rx.Diagnosis,
		Basis:               rx.Basis,
		Items:               items,
		Advice:              rx.Advice,
		PayOrderNo:          rx.PayOrderNo,
		TotalAmountCents:    rx.TotalAmountCents,
		PayStatus:           rx.PayStatus,
		BalancePaidCents:    rx.BalancePaidCents,
		CurrentBalanceCents: rx.CurrentBalanceCents,
		PickupCode:          rx.PickupCode,
	}
}

func examUpload(items []*c.ExamItemResult_, mediaIDs []string) *contract.ExamUploadedPayload {
	upload := &contract.ExamUploadedPayload{MediaIDs: mediaIDs}
	for _, x := range items {
		upload.Exams = append(upload.Exams, contract.ExamItemPayload{ExamName: x.ExamName, ReportedAt: x.ReportedAt, Summary: x.Summary})
	}
	return upload
}

func (s *Service) commit(ctx context.Context, t *turn) error {
	step := t.Last
	payload := contract.SessionTurnPayload{
		TurnNo:      t.TurnCount,
		ConsultMode: t.ConsultMode,
		DoctorID:    t.DoctorID,
		DoctorName:  t.DoctorName,
		FSMState:    t.FSMState,
		ActionKind:  step.ActionKind,
		ToolCalls:   t.audit,
	}
	if t.TurnCount == 1 {
		payload.ChiefComplaint = t.ChiefComplaint
	}
	if t.input != nil {
		payload.UserMsg = t.input.Content
		payload.MediaIDs = t.input.MediaIds
	}
	if step.ActionKind != "WAIT_DOCTOR" {
		payload.AssistantReply = step.ReplyText
		t.Messages = append(t.Messages, &c.DoctorSessionMessage{Role: "assistant", Content: step.ReplyText, CreatedAtMs: t.UpdatedAtMs})
	}
	add := func(kind string, v any) {
		t.Pending = append(t.Pending, contract.ConsultEventEnvelope{
			EventID:      idgen.NewEventID(),
			EventType:    kind,
			PatientID:    t.PatientID,
			SessionID:    t.SessionID,
			OccurredAtMs: t.UpdatedAtMs,
			TraceID:      requestMeta(ctx).TraceID,
			Payload:      encode(v),
		})
	}
	add(contract.EventSessionTurn, payload)
	if t.upload != nil {
		t.upload.TurnNo = t.TurnCount
		add(contract.EventExamUploaded, t.upload)
	}
	if a := step.ExamAdvice; a != nil {
		// A recovery snapshot contains the completed turn, not its own pending events.
		snap := t.SessionSnapshot
		h := t.history
		h.Pending = nil
		snap.Transcript = encode(h)
		add(contract.EventExamAdvised, contract.ExamAdvisedPayload{
			ExamAdvice:   contract.ExamAdvicePayload{PreliminaryJudgment: a.PreliminaryJudgment, SuggestedExams: a.SuggestedExams, Advice: a.Advice},
			SnapshotJSON: string(encode(snap)),
		})
	}
	closePayload := contract.SessionClosedPayload{FinalState: t.FSMState, Diagnosis: t.diagnosis, Advice: t.advice}
	if rx := step.Prescription; rx != nil {
		add(contract.EventPrescriptionIssued, contract.PrescriptionIssuedPayload{Prescription: prescriptionPayload(rx)})
		closePayload.OrderNo, closePayload.PrescriptionID, closePayload.PickupCode = rx.PayOrderNo, rx.PrescriptionId, rx.PickupCode
	}
	if fsm.Closed(t.FSMState) {
		add(contract.EventSessionClosed, closePayload)
	}
	if err := s.save(ctx, t); err != nil {
		return err
	}
	return s.flush(ctx, t)
}

func (s *Service) save(ctx context.Context, t *turn) error {
	t.Transcript = encode(t.history)
	snap := t.SessionSnapshot
	return s.Sessions.Save(ctx, &snap)
}

// Queue updates are idempotent. On interruption a subsequent write replays
// the same event IDs, including any prefix already delivered to record.
func (s *Service) flush(ctx context.Context, t *turn) error {
	if t.ConsultMode == fsm.ModeHuman {
		var err error
		if fsm.Active(t.FSMState) {
			err = s.Queue.AddActiveSession(ctx, t.DoctorID, t.SessionID, t.UpdatedAtMs)
		} else {
			err = s.Queue.RemoveActiveSession(ctx, t.DoctorID, t.SessionID)
		}
		if err != nil {
			return err
		}
	}
	for _, event := range t.Pending {
		if err := s.Events.PublishConsultEvent(ctx, event); err != nil {
			return err
		}
	}
	t.Pending = nil
	return s.save(ctx, t)
}
