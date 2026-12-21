package biz

import (
	"context"
	"encoding/json"

	c "github.com/neu-software-practice/unmanned-hospital/kitex_gen/consult"
	"github.com/neu-software-practice/unmanned-hospital/pkg/contract"
	"github.com/neu-software-practice/unmanned-hospital/pkg/idgen"
	"github.com/neu-software-practice/unmanned-hospital/service/consult/fsm"
)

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
	// The recovery snapshot must never embed its own pending EXAM_ADVISED event.
	t.Transcript = encode(t.history)
	add := func(kind string, v any) {
		t.Pending = append(t.Pending, contract.ConsultEventEnvelope{
			EventID:      idgen.NewEventID(),
			EventType:    kind,
			PatientID:    t.PatientID,
			SessionID:    t.SessionID,
			OccurredAtMs: t.UpdatedAtMs,
			TraceID:      metadata(ctx, "traceparent"),
			Payload:      encode(v),
		})
	}
	add(contract.EventSessionTurn, payload)
	if len(t.exams) > 0 || t.input != nil && t.input.Role == "exam_upload" {
		p := contract.ExamUploadedPayload{TurnNo: t.TurnCount, MediaIDs: t.input.MediaIds}
		for _, x := range t.exams {
			p.Exams = append(p.Exams, contract.ExamItemPayload{ExamName: x.ExamName, ReportedAt: x.ReportedAt, Summary: x.Summary})
		}
		add(contract.EventExamUploaded, p)
	}
	if a := step.ExamAdvice; a != nil {
		add(contract.EventExamAdvised, contract.ExamAdvisedPayload{
			ExamAdvice:   contract.ExamAdvicePayload{PreliminaryJudgment: a.PreliminaryJudgment, SuggestedExams: a.SuggestedExams, Advice: a.Advice},
			SnapshotJSON: string(encode(t.SessionSnapshot)),
		})
	}
	closePayload := contract.SessionClosedPayload{FinalState: t.FSMState, Diagnosis: t.diagnosis, Advice: t.advice}
	if rx := step.Prescription; rx != nil {
		var p contract.PrescriptionPayload
		if err := json.Unmarshal(encode(rx), &p); err != nil {
			return err
		}
		add(contract.EventPrescriptionIssued, contract.PrescriptionIssuedPayload{Prescription: p})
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
	if t.ConsultMode == fsm.Human {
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
