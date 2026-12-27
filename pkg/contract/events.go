package contract

import (
	"encoding/json"
	"errors"
)

// ErrNonRetryable marks permanent consumer validation errors that should go
// straight to the dead-letter queue instead of retrying.
var ErrNonRetryable = errors.New("non-retryable consult event")

// DeadLetterEnvelope wraps a failed Kafka record routed to ConsultDLQTopic.
type DeadLetterEnvelope struct {
	SourceTopic string `json:"source_topic"`
	Partition   int32  `json:"partition"`
	Offset      int64  `json:"offset"`
	Group       string `json:"consumer_group"`
	EventID     string `json:"event_id,omitempty"`
	EventType   string `json:"event_type,omitempty"`
	Error       string `json:"error"`
	Attempts    int    `json:"attempts"`
	RawValue    string `json:"raw_value"`
	FailedAtMs  int64  `json:"failed_at_ms"`
}

type ConsultEventEnvelope struct {
	EventID      string          `json:"event_id"`
	EventType    string          `json:"event_type"`
	SessionID    string          `json:"session_id"`
	PatientID    string          `json:"patient_id"`
	OccurredAtMs int64           `json:"occurred_at_ms"`
	TraceID      string          `json:"trace_id"`
	Payload      json.RawMessage `json:"payload"`
}

// 1. SESSION_TURN (consult -> record，AI 与真人坐诊共用)
type ToolCallAudit struct {
	ToolName      string `json:"tool_name"`
	ArgumentsJSON string `json:"arguments_json"`
	ResultJSON    string `json:"result_json,omitempty"`
}

type SessionTurnPayload struct {
	TurnNo         int32           `json:"turn_no"`                // StartSession 固定从 1 开始递增
	ConsultMode    string          `json:"consult_mode,omitempty"` // "AI" / "HUMAN"
	DoctorID       string          `json:"doctor_id,omitempty"`    // HUMAN 模式接诊医生 ID
	DoctorName     string          `json:"doctor_name,omitempty"`
	ChiefComplaint string          `json:"chief_complaint,omitempty"` // turn_no==1 时必填落入 consult_sessions
	FSMState       string          `json:"fsm_state"`
	ActionKind     string          `json:"action_kind"`
	UserMsg        string          `json:"user_msg"`
	MediaIDs       []string        `json:"media_ids,omitempty"`
	AssistantReply string          `json:"assistant_reply"` // AI 或真人医生的回复文本
	ToolCalls      []ToolCallAudit `json:"tool_calls,omitempty"`
}

// 2. EXAM_UPLOADED / 3. EXAM_ADVISED / 4. PRESCRIPTION_ISSUED / 5. SESSION_CLOSED / 6. ORDER_STATUS_CHANGED
// （结构体字段与 v3.5 完全一致，保持向后兼容）
type ExamItemPayload struct {
	ExamName   string `json:"exam_name"`
	Summary    string `json:"summary"`
	ReportedAt string `json:"reported_at"`
}
type ExamUploadedPayload struct {
	TurnNo   int32             `json:"turn_no"`
	Exams    []ExamItemPayload `json:"exams,omitempty"`
	MediaIDs []string          `json:"media_ids,omitempty"`
}
type ExamAdvicePayload struct {
	PreliminaryJudgment string   `json:"preliminary_judgment"`
	SuggestedExams      []string `json:"suggested_exams"`
	Advice              string   `json:"advice"`
}
type ExamAdvisedPayload struct {
	ExamAdvice   ExamAdvicePayload `json:"exam_advice"`
	SnapshotJSON string            `json:"snapshot_json"`
}
type PrescriptionItemPayload struct {
	DrugID         int64  `json:"drug_id"`
	DrugName       string `json:"drug_name"`
	Spec           string `json:"spec"`
	Boxes          int32  `json:"boxes"`
	UnitPriceCents int64  `json:"unit_price_cents"`
	Dosage         string `json:"dosage"`
	Frequency      string `json:"frequency"`
	Duration       string `json:"duration"`
}
type PrescriptionPayload struct {
	PrescriptionID      string                    `json:"prescription_id"`
	Diagnosis           string                    `json:"diagnosis"`
	Basis               string                    `json:"basis"`
	Items               []PrescriptionItemPayload `json:"items"`
	Advice              string                    `json:"advice"`
	PayOrderNo          string                    `json:"pay_order_no"`
	TotalAmountCents    int64                     `json:"total_amount_cents"`
	PayStatus           string                    `json:"pay_status"`
	BalancePaidCents    int64                     `json:"balance_paid_cents"`
	CurrentBalanceCents int64                     `json:"current_balance_cents"`
	PickupCode          string                    `json:"pickup_code,omitempty"`
}
type PrescriptionIssuedPayload struct {
	Prescription PrescriptionPayload `json:"prescription"`
}
type SessionClosedPayload struct {
	FinalState     string `json:"final_state"`
	Diagnosis      string `json:"diagnosis,omitempty"`
	Advice         string `json:"advice,omitempty"`
	OrderNo        string `json:"order_no,omitempty"`
	PrescriptionID string `json:"prescription_id,omitempty"`
	PickupCode     string `json:"pickup_code,omitempty"`
}
type OrderStatusChangedPayload struct {
	OrderNo        string `json:"order_no"`
	PrescriptionID string `json:"prescription_id"`
	OrderStatus    string `json:"order_status"` // "PICKED_UP" / "REFUNDED"
	PickupCode     string `json:"pickup_code,omitempty"`
}

const (
	ConsultTopic            = "consult.events"
	ConsultDLQTopic         = "consult.events.dlq"
	InpatientEventsTopic    = "inpatient.events"
	InpatientDLQTopic       = "inpatient.events.dlq"
	EventSessionTurn        = "SESSION_TURN"
	EventExamUploaded       = "EXAM_UPLOADED"
	EventExamAdvised        = "EXAM_ADVISED"
	EventPrescriptionIssued = "PRESCRIPTION_ISSUED"
	EventSessionClosed      = "SESSION_CLOSED"
	EventOrderStatusChanged = "ORDER_STATUS_CHANGED"
)
