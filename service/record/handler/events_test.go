package handler

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/neu-software-practice/unmanned-hospital/pkg/contract"
)

const occurred = 1736985600123

func event(kind, payload string) contract.ConsultEventEnvelope {
	return contract.ConsultEventEnvelope{EventID: "EVT_1", PatientID: "P", SessionID: "S", EventType: kind, OccurredAtMs: occurred, Payload: json.RawMessage(payload)}
}

func beginEvent(m sqlmock.Sqlmock) *sqlmock.ExpectedExec {
	m.ExpectBegin()
	return m.ExpectExec("INSERT INTO processed_events").WithArgs("EVT_1")
}

func expectSession(m sqlmock.Sqlmock, state, owner string) {
	beginEvent(m).WillReturnResult(okResult)
	if state == "" {
		m.ExpectExec("INSERT INTO consult_sessions.*'S0_LOAD_RECORD',0.*ON DUPLICATE KEY UPDATE created_at=LEAST").
			WithArgs("S", "P", occurred).WillReturnResult(okResult)
	} else {
		m.ExpectExec("INSERT INTO consult_sessions.*ON DUPLICATE KEY UPDATE .*fsm_state=CASE WHEN fsm_state IN .'S5_PAID_DISPENSED','S4_COMPLETED','S_EMERGENCY'. THEN fsm_state").
			WithArgs("S", "P", state, occurred, occurred).WillReturnResult(okResult)
	}
	m.ExpectQuery("SELECT patient_id FROM consult_sessions").WithArgs("S").WillReturnRows(row("patient", owner))
}

func TestTurnAndReplay(t *testing.T) {
	h, m := mockDB(t)
	e := event(contract.EventSessionTurn, `{"turn_no":1,"consult_mode":"HUMAN","doctor_id":"D","doctor_name":"张","chief_complaint":"发热","fsm_state":"S_WAIT_DOCTOR","media_ids":["IMG_1"],"tool_calls":[{"tool_name":"lookup","arguments_json":"{}"}],"assistant_reply":"收到"}`)
	expectSession(m, "S_WAIT_DOCTOR", "P")
	m.ExpectExec("UPDATE consult_sessions SET consult_mode").WithArgs("HUMAN", "D", "张", "发热", "S").WillReturnResult(okResult)
	const insert = "INSERT INTO consult_messages"
	m.ExpectExec(insert).WithArgs("S", "EVT_1", 1, "patient", "S_WAIT_DOCTOR", "发热", nil, `["IMG_1"]`, occurred).WillReturnResult(okResult)
	m.ExpectExec(insert).WithArgs("S", "EVT_1", 1, "tool", "S_WAIT_DOCTOR", "", `{"tool_name":"lookup","arguments_json":"{}"}`, "[]", occurred).WillReturnResult(okResult)
	m.ExpectExec(insert).WithArgs("S", "EVT_1", 1, "assistant", "S_WAIT_DOCTOR", "收到", nil, "[]", occurred).WillReturnResult(okResult)
	m.ExpectCommit()
	if err := h.HandleConsultEvent(t.Context(), e); err != nil {
		t.Fatal(err)
	}
	beginEvent(m).WillReturnError(duplicateKey)
	m.ExpectRollback()
	if err := h.HandleConsultEvent(t.Context(), e); err != nil {
		t.Fatal(err)
	}
}

func TestEventRollback(t *testing.T) {
	h, m := mockDB(t)
	ctx := t.Context()
	expectSession(m, "S1_CONSULTING", "other")
	m.ExpectRollback()
	if h.HandleConsultEvent(ctx, event(contract.EventSessionTurn, `{"turn_no":2,"fsm_state":"S1_CONSULTING"}`)) == nil {
		t.Fatal("accepted different patient")
	}
	beginEvent(m).WillReturnResult(okResult)
	m.ExpectRollback()
	if h.HandleConsultEvent(ctx, event(contract.EventSessionTurn, `{`)) == nil {
		t.Fatal("accepted malformed payload")
	}
	expectSession(m, "S4_WAIT_PAY", "P")
	m.ExpectExec("INSERT INTO prescriptions").WillReturnError(duplicateKey)
	m.ExpectRollback()
	if !errors.Is(h.HandleConsultEvent(ctx, event(contract.EventPrescriptionIssued, `{"prescription":{"prescription_id":"RX_1"}}`)), duplicateKey) {
		t.Fatal("only duplicate processed_events may be ignored")
	}
}

func TestArchivePayloads(t *testing.T) {
	for _, tc := range []struct {
		e      contract.ConsultEventEnvelope
		state  string
		expect func(sqlmock.Sqlmock)
	}{
		{event(contract.EventExamUploaded, `{"turn_no":3,"media_ids":["IMG_1"],"exams":[{"exam_name":"血常规","summary":"正常","reported_at":"2025-01-15"}]}`), "", func(m sqlmock.Sqlmock) {
			m.ExpectExec("INSERT INTO exam_reports").WithArgs(anyArg, "P", "S", 3, "血常规", "正常", "2025-01-15", `["IMG_1"]`, occurred).WillReturnResult(okResult)
			m.ExpectExec("INSERT INTO consult_messages").WithArgs("S", "EVT_1", 3, "exam_upload", "S_WAIT_EXAM", anyArg, nil, `["IMG_1"]`, occurred).WillReturnResult(okResult)
		}},
		{event(contract.EventExamAdvised, `{"exam_advice":{"advice":"检查"},"snapshot_json":"{}"}`), "S_WAIT_EXAM", func(m sqlmock.Sqlmock) {
			m.ExpectExec("UPDATE consult_sessions SET exam_advice_json").WithArgs(anyArg, "{}", occurred, "S", occurred).WillReturnResult(okResult)
		}},
		{event(contract.EventPrescriptionIssued, `{"prescription":{"prescription_id":"RX_1","total_amount_cents":109,"diagnosis":"诊断","pay_status":"UNPAID"}}`), "S4_WAIT_PAY", func(m sqlmock.Sqlmock) {
			m.ExpectExec("INSERT INTO prescriptions").WithArgs("RX_1", "S", anyArg, 109, occurred).WillReturnResult(okResult)
			m.ExpectExec("UPDATE consult_sessions SET diagnosis=IF").WithArgs("诊断", "", "", "UNPAID", "", "RX_1", "S").WillReturnResult(okResult)
		}},
		{event(contract.EventSessionClosed, `{"final_state":"S4_COMPLETED","diagnosis":"诊断","advice":"建议"}`), "S4_COMPLETED", func(m sqlmock.Sqlmock) {
			m.ExpectExec("UPDATE consult_sessions SET diagnosis=COALESCE").WithArgs("诊断", "建议", "", "", "", "S", "S4_COMPLETED").WillReturnResult(okResult)
		}},
		{event(contract.EventOrderStatusChanged, `{"order_status":"PICKED_UP","pickup_code":"PICK-ABC123"}`), "", func(m sqlmock.Sqlmock) {
			m.ExpectExec("UPDATE consult_sessions SET order_status").WithArgs("PICKED_UP", "PICK-ABC123", "", "", occurred, "S", occurred).WillReturnResult(okResult)
		}},
	} {
		t.Run(tc.e.EventType, func(t *testing.T) {
			h, m := mockDB(t)
			expectSession(m, tc.state, "P")
			tc.expect(m)
			m.ExpectCommit()
			if err := h.HandleConsultEvent(t.Context(), tc.e); err != nil {
				t.Fatal(err)
			}
		})
	}
}
