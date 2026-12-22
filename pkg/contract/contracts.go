package contract

import (
	"context"
	"encoding/json"
)

// SessionSnapshot is the cross-service consultation snapshot persisted by
// consult in Redis and archived/restored by record via Kafka and RPC.
type SessionSnapshot struct {
	SessionID            string          `json:"session_id"`
	PatientID            string          `json:"patient_id"`
	ConsultMode          string          `json:"consult_mode"` // "AI" / "HUMAN"（创建后不可变）
	DoctorID             string          `json:"doctor_id,omitempty"`
	DoctorName           string          `json:"doctor_name,omitempty"`
	ChiefComplaint       string          `json:"chief_complaint"`
	FSMState             string          `json:"fsm_state"`
	TurnCount            int32           `json:"turn_count"`
	PatientRecordSummary json.RawMessage `json:"patient_record_summary"`
	ExamResults          json.RawMessage `json:"exam_results,omitempty"`
	VerifiedDrugs        json.RawMessage `json:"verified_drugs,omitempty"`
	Transcript           json.RawMessage `json:"transcript"`
	UpdatedAtMs          int64           `json:"updated_at_ms"`
}

// EventPublisher publishes consultation domain events to the shared event bus.
type EventPublisher interface {
	PublishConsultEvent(ctx context.Context, evt ConsultEventEnvelope) error
}
