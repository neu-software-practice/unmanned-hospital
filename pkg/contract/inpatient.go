package contract

import "encoding/json"

// InpatientEventEnvelope is the versioned cross-service event for inpatient
// domain facts. Aggregate state remains authoritative in the inpatient service.
type InpatientEventEnvelope struct {
	EventID       string          `json:"event_id"`
	AggregateType string          `json:"aggregate_type"`
	AggregateID   string          `json:"aggregate_id"`
	EventType     string          `json:"event_type"`
	OccurredAtMs  int64           `json:"occurred_at_ms"`
	PublishedAtMs int64           `json:"published_at_ms"`
	Payload       json.RawMessage `json:"payload"`
}

type InpatientOutboxEvent struct {
	OutboxID      string
	AggregateType string
	AggregateID   string
	EventType     string
	PayloadJSON   []byte
	Attempts      int
	MaxAttempts   int
	CreatedAtMs   int64
}

// InpatientBillingDimensions is the historical pricing context resolved at
// the effective time of an inpatient price resolution or charge.
type InpatientBillingDimensions struct {
	Department        string
	WardID            string
	BedID             string
	BedClass          string
	NursingLevel      string
	AttendingDoctorID string
	DoctorTitle       string
}

type InpatientBillingCycle struct {
	EncounterNo    string
	PatientID      string
	WardID         string
	AdmittedAtMs   int64
	DischargedAtMs int64
	UpdatedAtMs    int64
	Status         string
}

type InpatientBillingJob struct {
	JobID         string
	EncounterNo   string
	PatientID     string
	BillingDate   string
	TriggerType   string
	SourceType    string
	SourceID      string
	EffectiveAtMs int64
	AdmissionDay  bool
	DischargeDay  bool
	TransferDay   bool
	Status        string
	Attempts      int
	MaxAttempts   int
	RequestID     string
	LeaseOwner    string
	LastError     string
}
