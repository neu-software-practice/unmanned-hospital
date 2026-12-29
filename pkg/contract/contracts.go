package contract

import (
	"context"
	"encoding/json"
	"time"
)

// Patient turns may require multiple model calls. Keep the RPC deadline
// outside the turn budget, and the lock alive past both deadlines.
const (
	ConsultRPCDeadline = 40 * time.Second
	ConsultTurnTimeout = ConsultRPCDeadline - time.Second
	ConsultLockTTL     = ConsultRPCDeadline + 10*time.Second
)

const ExamCatalogHeader = "x-consult-exam-catalog"

type ConsultExamItem struct {
	Code       string `json:"code"`
	Name       string `json:"name"`
	PriceCents int64  `json:"price_cents"`
}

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
