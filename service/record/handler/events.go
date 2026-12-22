package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/neu-software-practice/unmanned-hospital/pkg/contract"
	"github.com/neu-software-practice/unmanned-hospital/pkg/idgen"
)

func (h *Handler) HandleConsultEvent(ctx context.Context, e contract.ConsultEventEnvelope) error {
	if !valid(e.EventID, 64) || !valid(e.PatientID, 64) || !valid(e.SessionID, 64) || e.OccurredAtMs <= 0 {
		return fmt.Errorf("invalid consult envelope: %w", contract.ErrNonRetryable)
	}
	tx, err := h.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, "INSERT INTO processed_events(event_id) VALUES (?)", e.EventID)
	if duplicate(err) {
		return nil
	}
	if err != nil {
		return err
	}
	a := archive{ctx, tx, e}
	if err := a.apply(); err != nil {
		return fmt.Errorf("archive %s: %w", e.EventType, err)
	}
	return tx.Commit()
}

type archive struct {
	ctx context.Context
	tx  *sql.Tx
	contract.ConsultEventEnvelope
}

func (a archive) exec(q string, args ...any) error {
	_, err := a.tx.ExecContext(a.ctx, q, args...)
	return err
}

// ensureSession creates a session placeholder (or backdates created_at on out-of-order
// events) without altering FSM state, then verifies patient ownership under the row lock.
const ensureSessionSQL = `INSERT INTO consult_sessions(session_id,patient_id,fsm_state,state_at_ms,created_at)
 VALUES (?,?,'S0_LOAD_RECORD',0,FROM_UNIXTIME(?/1000.000))
 ON DUPLICATE KEY UPDATE
 created_at=LEAST(created_at,VALUES(created_at))`

// advanceSessionSQL upserts a session and monotonically advances fsm_state by timestamp,
// preserving terminal states once reached.
const advanceSessionSQL = `INSERT INTO consult_sessions(session_id,patient_id,fsm_state,state_at_ms,created_at)
 VALUES (?,?,?,?,FROM_UNIXTIME(?/1000.000))
 ON DUPLICATE KEY UPDATE
 created_at=LEAST(created_at,VALUES(created_at)),
 fsm_state=CASE
 WHEN fsm_state IN ('S5_PAID_DISPENSED','S4_COMPLETED','S_EMERGENCY') THEN fsm_state
 WHEN VALUES(fsm_state) IN ('S5_PAID_DISPENSED','S4_COMPLETED','S_EMERGENCY') THEN VALUES(fsm_state)
 WHEN VALUES(state_at_ms)<state_at_ms THEN fsm_state
 ELSE VALUES(fsm_state) END,
 state_at_ms=GREATEST(state_at_ms,VALUES(state_at_ms))`

func (a archive) verifySessionOwner() error {
	// The upsert holds an exclusive lock until commit. Reject mismatched
	// ownership before attaching any patient data to an existing session.
	var owner string
	if err := a.tx.QueryRowContext(a.ctx, "SELECT patient_id FROM consult_sessions WHERE session_id=?", a.SessionID).Scan(&owner); err != nil {
		return err
	}
	if owner != a.PatientID {
		return fmt.Errorf("session patient mismatch: %w", contract.ErrNonRetryable)
	}
	return nil
}

func (a archive) ensureSession() error {
	if err := a.exec(ensureSessionSQL, a.SessionID, a.PatientID, a.OccurredAtMs); err != nil {
		return err
	}
	return a.verifySessionOwner()
}

func (a archive) advanceSessionState(state string) error {
	if err := a.exec(advanceSessionSQL, a.SessionID, a.PatientID, state, a.OccurredAtMs, a.OccurredAtMs); err != nil {
		return err
	}
	return a.verifySessionOwner()
}

func (a archive) apply() error {
	if !json.Valid(a.Payload) {
		return fmt.Errorf("invalid payload JSON: %w", contract.ErrNonRetryable)
	}
	switch a.EventType {
	case contract.EventSessionTurn:
		var p contract.SessionTurnPayload
		if err := json.Unmarshal(a.Payload, &p); err != nil {
			return err
		}
		if p.TurnNo < 1 || !valid(p.FSMState, 32) {
			return errors.New("invalid turn")
		}
		if err := a.advanceSessionState(p.FSMState); err != nil {
			return err
		}
		return a.turn(p)
	case contract.EventExamUploaded:
		var p contract.ExamUploadedPayload
		if err := json.Unmarshal(a.Payload, &p); err != nil {
			return err
		}
		if p.TurnNo < 1 || len(p.Exams)+len(p.MediaIDs) == 0 {
			return errors.New("empty exam upload")
		}
		if err := a.ensureSession(); err != nil {
			return err
		}
		return a.exams(p)
	case contract.EventExamAdvised:
		var p contract.ExamAdvisedPayload
		if err := json.Unmarshal(a.Payload, &p); err != nil {
			return err
		}
		var snap contract.SessionSnapshot
		if err := json.Unmarshal([]byte(p.SnapshotJSON), &snap); err != nil {
			return err
		}
		if snap.PatientID != "" && snap.PatientID != a.PatientID || snap.SessionID != "" && snap.SessionID != a.SessionID {
			return fmt.Errorf("snapshot identity mismatch: %w", contract.ErrNonRetryable)
		}
		if err := a.advanceSessionState("S_WAIT_EXAM"); err != nil {
			return err
		}
		advice, err := json.Marshal(p.ExamAdvice)
		if err != nil {
			return err
		}
		return a.exec(`UPDATE consult_sessions SET exam_advice_json=?,snapshot_json=?,exam_at_ms=?
 WHERE session_id=? AND exam_at_ms<=?`, string(advice), p.SnapshotJSON, a.OccurredAtMs, a.SessionID, a.OccurredAtMs)
	case contract.EventPrescriptionIssued:
		var p contract.PrescriptionIssuedPayload
		if err := json.Unmarshal(a.Payload, &p); err != nil {
			return err
		}
		rx := p.Prescription
		if !valid(rx.PrescriptionID, 64) {
			return errors.New("missing prescription id")
		}
		state := "S4_WAIT_PAY"
		if rx.PayStatus == "PAID" && rx.PickupCode != "" {
			state = "S5_PAID_DISPENSED"
		}
		if err := a.advanceSessionState(state); err != nil {
			return err
		}
		raw, err := json.Marshal(rx)
		if err != nil {
			return err
		}
		if err = a.exec(`INSERT INTO prescriptions(prescription_id,session_id,prescription_json,total_amount_cents,created_at_ms)
 VALUES (?,?,?,?,?)`, rx.PrescriptionID, a.SessionID, string(raw), rx.TotalAmountCents, a.OccurredAtMs); err != nil {
			return err
		}
		return a.exec(`UPDATE consult_sessions SET diagnosis=IF(diagnosis='',?,diagnosis),
 advice=COALESCE(NULLIF(advice,''),?),pickup_code=IF(pickup_code='',?,pickup_code),
 order_status=IF(order_status='',?,order_status),order_no=IF(order_no='',?,order_no),
 prescription_id=IF(prescription_id='',?,prescription_id) WHERE session_id=?`,
			rx.Diagnosis, rx.Advice, rx.PickupCode, rx.PayStatus, rx.PayOrderNo, rx.PrescriptionID, a.SessionID)
	case contract.EventSessionClosed:
		var p contract.SessionClosedPayload
		if err := json.Unmarshal(a.Payload, &p); err != nil {
			return err
		}
		if !valid(p.FinalState, 32) {
			return errors.New("missing final state")
		}
		if err := a.advanceSessionState(p.FinalState); err != nil {
			return err
		}
		return a.exec(`UPDATE consult_sessions SET diagnosis=COALESCE(NULLIF(?,''),diagnosis),
 advice=COALESCE(NULLIF(?,''),advice),pickup_code=COALESCE(NULLIF(?,''),pickup_code),
 order_no=COALESCE(NULLIF(?,''),order_no),prescription_id=COALESCE(NULLIF(?,''),prescription_id)
 WHERE session_id=? AND fsm_state=?`, p.Diagnosis, p.Advice, p.PickupCode, p.OrderNo, p.PrescriptionID, a.SessionID, p.FinalState)
	case contract.EventOrderStatusChanged:
		var p contract.OrderStatusChangedPayload
		if err := json.Unmarshal(a.Payload, &p); err != nil {
			return err
		}
		if !valid(p.OrderStatus, 32) {
			return errors.New("missing order status")
		}
		if err := a.ensureSession(); err != nil {
			return err
		}
		return a.exec(`UPDATE consult_sessions SET order_status=?,pickup_code=COALESCE(NULLIF(?,''),pickup_code),
 order_no=COALESCE(NULLIF(?,''),order_no),prescription_id=COALESCE(NULLIF(?,''),prescription_id),order_at_ms=?
 WHERE session_id=? AND order_at_ms<=?`, p.OrderStatus, p.PickupCode, p.OrderNo, p.PrescriptionID, a.OccurredAtMs, a.SessionID, a.OccurredAtMs)
	default:
		return errors.New("unknown consult event")
	}
}

func (a archive) message(turn int32, role, state, content string, tool any, media []string) error {
	return a.exec(`INSERT INTO consult_messages
 (session_id,event_id,turn_no,role,fsm_state,content,tool_call_json,media_ids_json,created_at_ms)
 VALUES (?,?,?,?,?,?,?,?,?)`, a.SessionID, a.EventID, turn, role, state, content, tool, listJSON(media), a.OccurredAtMs)
}

func (a archive) turn(p contract.SessionTurnPayload) error {
	if p.TurnNo == 1 {
		if p.ConsultMode == "" {
			p.ConsultMode = "AI"
		}
		if p.ConsultMode == "AI" && p.DoctorName == "" {
			p.DoctorName = "AI诊疗引擎"
		}
		if err := a.exec(`UPDATE consult_sessions SET consult_mode=?,doctor_id=?,doctor_name=?,chief_complaint=? WHERE session_id=?`,
			p.ConsultMode, p.DoctorID, p.DoctorName, p.ChiefComplaint, a.SessionID); err != nil {
			return err
		}
		if p.UserMsg == "" {
			p.UserMsg = p.ChiefComplaint
		}
	}
	if p.UserMsg != "" || len(p.MediaIDs) > 0 {
		if err := a.message(p.TurnNo, "patient", p.FSMState, p.UserMsg, nil, p.MediaIDs); err != nil {
			return err
		}
	}
	for _, call := range p.ToolCalls {
		raw, err := json.Marshal(call)
		if err != nil {
			return err
		}
		if err := a.message(p.TurnNo, "tool", p.FSMState, "", string(raw), nil); err != nil {
			return err
		}
	}
	if p.AssistantReply != "" {
		return a.message(p.TurnNo, "assistant", p.FSMState, p.AssistantReply, nil, nil)
	}
	return nil
}

func (a archive) exams(p contract.ExamUploadedPayload) error {
	for _, e := range p.Exams {
		if e.ReportedAt != "" {
			if _, err := time.Parse(time.DateOnly, e.ReportedAt); err != nil {
				return err
			}
		}
		if err := a.exec(`INSERT INTO exam_reports
 (report_id,patient_id,session_id,turn_no,exam_name,summary,reported_at,media_ids_json,created_at_ms)
 VALUES (?,?,?,?,?,?,NULLIF(?,''),?,?)`, idgen.NewReportID(), a.PatientID, a.SessionID, p.TurnNo, e.ExamName, e.Summary, e.ReportedAt, listJSON(p.MediaIDs), a.OccurredAtMs); err != nil {
			return err
		}
	}
	raw, err := json.Marshal(p.Exams)
	if err != nil {
		return err
	}
	return a.message(p.TurnNo, "exam_upload", "S_WAIT_EXAM", string(raw), nil, p.MediaIDs)
}
