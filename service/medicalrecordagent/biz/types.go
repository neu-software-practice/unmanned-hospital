package biz

import (
	"context"
	"errors"
	"time"

	"github.com/neu-software-practice/unmanned-hospital/pkg/agentcapability"
)

const (
	TaskKindPatientSummary        = "PATIENT_INPATIENT_SUMMARY"
	TaskKindDoctorSummary         = "DOCTOR_INPATIENT_SUMMARY"
	TaskKindDoctorDraft           = "DOCTOR_DOCUMENT_DRAFT"
	TaskKindCareDispatch          = "NURSING_TASK_DISPATCH"
	TaskKindAdminRuntimeBrief     = "ADMIN_WARD_RUNTIME_BRIEF"
	TaskKindAuthorizedAction      = "AUTHORIZED_CAPABILITY_ACTION"
	TaskKindPatientRecordResponse = "PATIENT_RECORD_RESPONSE"
	TaskKindPatientRequestSubmit  = "PATIENT_SERVICE_REQUEST_SUBMIT"
	TaskKindDoctorDraftSave       = "DOCTOR_DOCUMENT_DRAFT_SAVE"
	TaskKindTreatmentWorkflow     = "DOCTOR_TREATMENT_RECORD_WORKFLOW"

	TaskStateCreated                 = "CREATED"
	TaskStateRunning                 = "RUNNING"
	TaskStateWaitingReview           = "WAITING_REVIEW"
	TaskStateWaitingHuman            = "WAITING_HUMAN"
	TaskStateCompleted               = "COMPLETED"
	TaskStateFailed                  = "FAILED"
	TaskStateCancelled               = "CANCELLED"
	TaskStateHumanTakeover           = "HUMAN_TAKEOVER"
	AuthorizationDraft               = "DRAFT"
	AuthorizationActive              = "ACTIVE"
	AuthorizationPaused              = "PAUSED"
	AuthorizationStopped             = "STOPPED"
	AuthorizationRevoked             = "REVOKED"
	AuthorizationFailed              = "FAILED"
	ReviewPending                    = "PENDING"
	ReviewApproved                   = "APPROVED"
	ReviewRejected                   = "REJECTED"
	ReviewInsufficient               = "EVIDENCE_INSUFFICIENT"
	ReviewNeedsChanges               = "NEEDS_CHANGES"
	RiskL0                           = "L0"
	RiskL1                           = "L1"
	RiskL2                           = "L2"
	RiskL3                           = "L3"
	CapabilitySucceeded              = "SUCCEEDED"
	CapabilityPatientRecordsRead     = "patient.inpatient_records.read"
	CapabilityDoctorClinicalRead     = "doctor.inpatient_clinical.read"
	CapabilityCareOrderList          = "inpatient.care_order.list_eligible"
	CapabilityCareTaskCreate         = "inpatient.care_task.create_from_order"
	CapabilityCareTaskGet            = "inpatient.care_task.get"
	CapabilityNursingTaskGet         = "inpatient.nursing_task.get"
	CapabilityBedCandidatesRead      = "inpatient.bed.candidates.read"
	CapabilityNurseAvailabilityRead  = "inpatient.nursing_staff.availability.read"
	CapabilityNursingTaskLoadRead    = "inpatient.nursing_task.load.read"
	CapabilityWorkloadAggregateRead  = "inpatient.workload.aggregate.read"
	CapabilityCareTaskReassign       = "inpatient.care_task.reassign"
	CapabilityCareTaskCancel         = "inpatient.care_task.cancel"
	CapabilityCareTaskPriority       = "inpatient.care_task.priority.update"
	CapabilityCareTaskReschedule     = "inpatient.care_task.station.reschedule"
	CapabilityBedReserve             = "inpatient.bed.reserve"
	CapabilityBedTransfer            = "inpatient.bed.transfer"
	CapabilityBedRearrange           = "inpatient.bed.rearrange"
	CapabilityPatientRecordResponse  = "patient.record.response"
	CapabilityPatientRequestSubmit   = "patient.service_request.submit"
	CapabilityDoctorDraftSave        = "doctor.document.unconfirmed_draft.save"
	CapabilityDoctorTreatmentRead    = "doctor.treatment_context.read"
	CapabilityDoctorTreatmentRecord  = "doctor.treatment_record.generate"
	CapabilityDoctorInpatientArchive = "doctor.inpatient.archive"
	FunctionNursingDispatch          = "NURSING_TASK_DISPATCH"
	FunctionNursingCoordination      = "NURSING_TASK_COORDINATION"
	FunctionBedCoordination          = "BED_COORDINATION"
	FunctionHighRiskClinical         = "HIGH_RISK_CLINICAL"
	ReconciliationRunning            = "RUNNING"
	ReconciliationMatched            = "MATCHED"
	ReconciliationDrift              = "DRIFT"
	ReconciliationUpgraded           = "UPGRADED"
	L3DimensionPermission            = "PERMISSION"
	L3DimensionSafety                = "SAFETY"
	L3DimensionResource              = "RESOURCE"
	L3DimensionRecovery              = "RECOVERY"
	EmergencyStopHospital            = "HOSPITAL"
	EmergencyStopCapability          = "CAPABILITY"
	EmergencyStopAuthorization       = "AUTHORIZATION"
	EmergencyStopTask                = "TASK"
	EmergencyStopActive              = "ACTIVE"
	EmergencyStopCleared             = "CLEARED"
)

var (
	ErrForbidden             = errors.New("medical record agent operation is forbidden")
	ErrNotFound              = errors.New("medical record agent record was not found")
	ErrVersionConflict       = errors.New("medical record agent version conflict")
	ErrNoWork                = errors.New("medical record agent has no due work")
	ErrCapabilityUnavailable = errors.New("medical record agent capability is unavailable")
)

type Actor struct {
	ID                    string
	Role                  string
	HospitalID            string
	DepartmentID          string
	WardID                string
	ShiftID               string
	NurseStationID        string
	AssignedStaffID       string
	ResponsibleDepartment string
}

type EvidenceRef struct {
	Type    string `json:"type"`
	ID      string `json:"id"`
	Version int64  `json:"version"`
	Field   string `json:"field,omitempty"`
}

type Result struct {
	Output              string        `json:"output"`
	Citations           []EvidenceRef `json:"citations"`
	Draft               bool          `json:"draft"`
	Provider            string        `json:"provider,omitempty"`
	Model               string        `json:"model,omitempty"`
	PromptVersion       string        `json:"prompt_version,omitempty"`
	InputTokens         int64         `json:"input_tokens,omitempty"`
	OutputTokens        int64         `json:"output_tokens,omitempty"`
	TotalTokens         int64         `json:"total_tokens,omitempty"`
	EstimatedCostMicros int64         `json:"estimated_cost_micros,omitempty"`
}

type PlanStep struct {
	ActionID        string         `json:"action_id"`
	CapabilityID    string         `json:"capability_id"`
	CapabilityVer   int32          `json:"capability_version"`
	Input           map[string]any `json:"input"`
	ObjectType      string         `json:"object_type"`
	ObjectID        string         `json:"object_id"`
	ExpectedVersion int64          `json:"expected_version"`
}

type Plan struct {
	Version    int                `json:"version"`
	RiskLevel  string             `json:"risk_level"`
	Steps      []PlanStep         `json:"steps"`
	Governance *GovernanceBinding `json:"governance,omitempty"`
}

type GovernanceBinding struct {
	GovernanceID       string `json:"governance_id"`
	Version            int64  `json:"version"`
	CampusID           string `json:"campus_id,omitempty"`
	ShiftID            string `json:"shift_id,omitempty"`
	ModelName          string `json:"model_name"`
	PromptVersion      string `json:"prompt_version"`
	CatalogVersion     string `json:"catalog_version"`
	PolicyVersion      string `json:"policy_version"`
	StopThresholdsJSON string `json:"stop_thresholds_json,omitempty"`
}

type TaskStep struct {
	ActionID     string `json:"action_id"`
	CapabilityID string `json:"capability_id"`
	State        string `json:"state"`
	ResultJSON   string `json:"result_json,omitempty"`
}

type Task struct {
	TaskID               string
	Kind                 string
	State                string
	Goal                 string
	Actor                Actor
	PatientID            string
	EncounterNo          string
	DelegationID         string
	AuthorizationID      string
	AuthorizationVersion int64
	Plan                 *Plan
	PlanHash             string
	Steps                []TaskStep
	Result               Result
	ResultStatus         string
	ErrorCode            string
	RetryCount           int
	StopRequested        bool
	IdempotencyKey       string
	LeaseOwner           string
	LeaseUntilMS         int64
	CreatedAtMS          int64
	UpdatedAtMS          int64
	Version              int64
}

type Delegation struct {
	DelegationID string
	TaskID       string
	Actor        Actor
	Capabilities []string
	ScopeJSON    string
	ExpiresAtMS  int64
	CreatedAtMS  int64
}

type ContinuousAuthorization struct {
	AuthorizationID        string
	FunctionKind           string
	State                  string
	HospitalID             string
	DepartmentID           string
	WardID                 string
	NurseStationID         string
	AllowedNurseStationIDs []string
	AssignedStaffID        string
	ResponsibleDepartment  string
	ResponsibleActorID     string
	CreatedBy              string
	MaxActionsPerBatch     int
	ValidFromMS            int64
	ValidUntilMS           int64
	LastRunAtMS            int64
	RequestID              string
	CreatedAtMS            int64
	UpdatedAtMS            int64
	Version                int64
}

type ReviewRecord struct {
	ReviewID     string
	TaskID       string
	PlanHash     string
	RiskLevel    string
	ReviewerKind string
	ReviewerID   string
	SessionID    string
	Decision     string
	Reason       string
	ChecksJSON   string
	CreatedAtMS  int64
}

type ActionRecord struct {
	TaskID         string
	ActionID       string
	CapabilityID   string
	IdempotencyKey string
	GrantID        string
	State          string
	ResultJSON     string
	CreatedAtMS    int64
	UpdatedAtMS    int64
}

type AuditEvent struct {
	EntityType      string
	EntityID        string
	Action          string
	ActorID         string
	DelegationID    string
	AuthorizationID string
	PayloadJSON     string
	CreatedAtMS     int64
}

type DeadLetter struct {
	TaskID      string
	ActionID    string
	ErrorCode   string
	PayloadJSON string
	CreatedAtMS int64
}

type AgentEventReceipt struct {
	EventID            string
	Topic              string
	AggregateType      string
	AggregateID        string
	EventType          string
	State              string
	Attempts           int
	AuthorizationCount int
	LastError          string
	ReceivedAtMS       int64
	ProcessedAtMS      int64
}

type AgentReconciliation struct {
	ReconciliationID string
	TaskID           string
	ActionID         string
	CapabilityID     string
	ExpectedFactHash string
	ObservedFactHash string
	State            string
	DriftCode        string
	EvidenceJSON     string
	StartedAtMS      int64
	CompletedAtMS    int64
	RequestID        string
}

type L3ReviewRequest struct {
	TaskID        string
	PlanHash      string
	PlanJSON      string
	EvidenceJSON  string
	PolicyVersion string
}

type L3ReviewVote struct {
	TaskID        string
	PlanHash      string
	Dimension     string
	ReviewerKind  string
	ReviewerID    string
	SessionID     string
	ModelName     string
	PromptVersion string
	Decision      string
	Reason        string
	ChecksJSON    string
	CreatedAtMS   int64
}

type L3ComplianceRequest struct {
	TaskID        string
	PlanHash      string
	PlanJSON      string
	ApprovedVotes string
	AtMS          int64
}

type L3ComplianceDecision struct {
	ComplianceID string
	Passed       bool
	Reason       string
	EvidenceHash string
	CheckedAtMS  int64
}

type HumanConfirmation struct {
	RequestID            string
	TaskID               string
	PlanHash             string
	ConfirmerID          string
	ConfirmerRole        string
	HospitalID           string
	DepartmentID         string
	Decision             string
	Reason               string
	EvidenceHash         string
	AuthorityVersion     string
	AuthorityCheckedAtMS int64
	ConfirmedAtMS        int64
}

type EmergencyStop struct {
	StopID          string `db:"stop_id"`
	ScopeType       string `db:"scope_type"`
	ScopeID         string `db:"scope_id"`
	HospitalID      string `db:"hospital_id"`
	CapabilityID    string `db:"capability_id"`
	AuthorizationID string `db:"authorization_id"`
	TaskID          string `db:"task_id"`
	State           string `db:"state"`
	Reason          string `db:"reason"`
	SetBy           string `db:"set_by"`
	SetAtMS         int64  `db:"set_at_ms"`
	ClearedBy       string `db:"cleared_by"`
	ClearedAtMS     int64  `db:"cleared_at_ms"`
	RequestID       string `db:"request_id"`
	Version         int64  `db:"row_version"`
}

type EmergencyStopContext struct {
	HospitalID      string
	CapabilityID    string
	AuthorizationID string
	TaskID          string
}

type TaskFilter struct {
	ActorID            string
	State              string
	AuthorizationID    string
	PatientID          string
	WardID             string
	ResponsibleActorID string
	Limit              int
	Offset             int
}

type AuthorizationFilter struct {
	State              string
	WardID             string
	ResponsibleActorID string
	Limit              int
	Offset             int
}

type CreateTaskInput struct {
	Actor          Actor
	Kind           string
	PatientID      string
	EncounterNo    string
	WardID         string
	NurseStationID string
	FromMS         int64
	ToMS           int64
	InputJSON      string
	Goal           string
	IdempotencyKey string
	ExpiresAtMS    int64
}

type AuthorizedActionInput struct {
	Actor                        Actor
	AuthorizationID              string
	ExpectedAuthorizationVersion int64
	CapabilityID                 string
	TargetType                   string
	TargetID                     string
	ExpectedVersion              int64
	InputJSON                    string
	Goal                         string
	IdempotencyKey               string
	RequestID                    string
	ModelName                    string
	PromptVersion                string
	PolicyVersion                string
}

type ConfirmL3ActionInput struct {
	Actor           Actor
	TaskID          string
	ExpectedVersion int64
	PlanHash        string
	Decision        string
	Reason          string
	EvidenceHash    string
	RequestID       string
}

type CreateAuthorizationInput struct {
	Actor                  Actor
	FunctionKind           string
	HospitalID             string
	DepartmentID           string
	WardID                 string
	NurseStationID         string
	AllowedNurseStationIDs []string
	AssignedStaffID        string
	ResponsibleDepartment  string
	MaxActionsPerBatch     int
	ValidFromMS            int64
	ValidUntilMS           int64
	RequestID              string
}

type SetAuthorizationStateInput struct {
	Actor           Actor
	AuthorizationID string
	ExpectedVersion int64
	Action          string
	Reason          string
	RequestID       string
}

type TaskControlInput struct {
	Actor     Actor
	TaskID    string
	Action    string
	Reason    string
	RequestID string
}

type CapabilityResult struct {
	Outcome       string
	Authoritative bool
	ResultJSON    string
	Evidence      []EvidenceRef
	ObjectType    string
	ObjectID      string
	ObjectVersion int64
	Retryable     bool
}

type Invocation struct {
	Grant         agentcapability.Grant
	CapabilityID  string
	CapabilityVer int32
	Input         map[string]any
}

type GenerationInput struct {
	TaskID   string
	Goal     string
	DataJSON string
	Evidence []EvidenceRef
	Draft    bool
}

type GenerationResult struct {
	Content       string
	Citations     []EvidenceRef
	Provider      string
	Model         string
	PromptVersion string
	InputTokens   int64
	OutputTokens  int64
	TotalTokens   int64
}

type ToolDefinition struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters,omitempty"`
}

type ToolCallRequest struct {
	TaskID           string
	Goal             string
	RuleID           string
	DataJSON         string
	Evidence         []EvidenceRef
	Tools            []ToolDefinition
	DocumentType     string
	DocumentTitle    string
	TemplateSections []string
}

type ToolCall struct {
	ID        string         `json:"id"`
	Name      string         `json:"name"`
	Arguments map[string]any `json:"arguments"`
}

type ToolCallingResult struct {
	Calls         []ToolCall `json:"calls"`
	Provider      string     `json:"provider,omitempty"`
	Model         string     `json:"model,omitempty"`
	PromptVersion string     `json:"prompt_version,omitempty"`
	InputTokens   int64      `json:"input_tokens,omitempty"`
	OutputTokens  int64      `json:"output_tokens,omitempty"`
	TotalTokens   int64      `json:"total_tokens,omitempty"`
}

type ReviewRequest struct {
	TaskID        string
	PlanHash      string
	RiskLevel     string
	PlanJSON      string
	EvidenceJSON  string
	PolicyVersion string
}

type CapabilityGateway interface {
	Invoke(context.Context, Invocation) (CapabilityResult, error)
}

type CapabilityCatalogItem struct {
	CapabilityID       string
	Version            int32
	RiskLevel          string
	Enabled            bool
	UnavailableReason  string
	GovernanceID       string
	GovernanceVersion  int64
	ModelName          string
	PromptVersion      string
	PolicyVersion      string
	StopThresholdsJSON string
}

type GovernedCapabilityResolutionQuery struct {
	CapabilityID      string
	CapabilityVersion int64
	ActorRole         string
	HospitalID        string
	CampusID          string
	DepartmentID      string
	WardID            string
	NurseStationID    string
	ShiftID           string
	ModelName         string
	PromptVersion     string
	CatalogVersion    string
	PolicyVersion     string
}

type GovernedCapabilityCatalog interface {
	ResolveAgentGovernedCapability(
		context.Context, GovernedCapabilityResolutionQuery,
	) (CapabilityCatalogItem, error)
}

type CapabilityCatalog interface {
	ListAgentCapabilities(context.Context, string) ([]CapabilityCatalogItem, error)
}

type Generator interface {
	Generate(context.Context, GenerationInput) (GenerationResult, error)
}

type ToolCaller interface {
	SelectTools(context.Context, ToolCallRequest) (ToolCallingResult, error)
}

type Reviewer interface {
	Review(context.Context, ReviewRequest) (ReviewRecord, error)
}

type L3Reviewer interface {
	ReviewL3(context.Context, L3ReviewRequest) ([]L3ReviewVote, error)
}

type ComplianceChecker interface {
	CheckCompliance(context.Context, L3ComplianceRequest) (L3ComplianceDecision, error)
}

type Authority interface {
	IsActive(context.Context, string, string) (bool, error)
}

// AuthorityRequest identifies the exact institutional responsibility being
// checked. Hospital and department are part of the request so a person who is
// an administrator in one institution cannot accidentally authorize another.
type AuthorityRequest struct {
	ActorID               string `json:"actor_id"`
	HospitalID            string `json:"hospital_id"`
	DepartmentID          string `json:"department_id"`
	ResponsibleDepartment string `json:"responsible_department"`
	Action                string `json:"action"`
	AtMS                  int64  `json:"at_ms"`
}

type AuthorityDecision struct {
	Active           bool   `json:"active"`
	Reason           string `json:"reason"`
	AuthorityVersion string `json:"authority_version"`
	CheckedAtMS      int64  `json:"checked_at_ms"`
}

// ScopedAuthority is the R2 authority contract. Implementations must query the
// current institutional account source on every call and must not cache a
// successful decision.
type ScopedAuthority interface {
	CheckAuthority(context.Context, AuthorityRequest) (AuthorityDecision, error)
}

type Store interface {
	CreateTask(context.Context, *Task, *Delegation) (*Task, error)
	GetDelegation(context.Context, string) (*Delegation, error)
	GetTask(context.Context, string) (*Task, error)
	ListTasks(context.Context, TaskFilter) ([]*Task, error)
	ClaimTask(context.Context, string, int64, int64) (*Task, error)
	RenewTaskLease(context.Context, string, string, int64, int64) (bool, error)
	SaveTask(context.Context, *Task, int64) (*Task, error)
	CreateAuthorization(context.Context, *ContinuousAuthorization) (*ContinuousAuthorization, error)
	GetAuthorization(context.Context, string) (*ContinuousAuthorization, error)
	ListAuthorizations(context.Context, AuthorizationFilter) ([]*ContinuousAuthorization, error)
	SaveAuthorization(context.Context, *ContinuousAuthorization, int64) (*ContinuousAuthorization, error)
	SaveReview(context.Context, *ReviewRecord) (*ReviewRecord, error)
	GetReview(context.Context, string, string) (*ReviewRecord, error)
	GetAction(context.Context, string) (*ActionRecord, error)
	SaveAction(context.Context, *ActionRecord) (*ActionRecord, error)
	AppendAudit(context.Context, AuditEvent) error
	AppendDeadLetter(context.Context, DeadLetter) error
	ClaimAgentEvent(context.Context, *AgentEventReceipt) (bool, error)
	CompleteAgentEvent(context.Context, string, int, int64) error
	GetAgentEventReceipt(context.Context, string) (*AgentEventReceipt, error)
	ClaimAgentReconciliation(context.Context, *AgentReconciliation) (bool, error)
	CompleteAgentReconciliation(
		context.Context, string, string, string, string, string, int64,
	) error
	GetAgentReconciliation(context.Context, string) (*AgentReconciliation, error)
	SaveL3ReviewVotes(context.Context, []*L3ReviewVote) ([]*L3ReviewVote, error)
	ListL3ReviewVotes(context.Context, string, string) ([]*L3ReviewVote, error)
	SaveHumanConfirmation(context.Context, *HumanConfirmation) error
	GetHumanConfirmation(
		context.Context, string, string,
	) (*HumanConfirmation, error)
	SaveEmergencyStop(context.Context, *EmergencyStop) (*EmergencyStop, error)
	GetActiveEmergencyStops(
		context.Context, EmergencyStopContext,
	) ([]*EmergencyStop, error)
	IncrementPilotMetric(context.Context, string, string, int64) error
	GetPilotMetric(context.Context, string, string) (int64, error)
}

type L3ReviewTaskStore interface {
	ClaimL3ReviewTask(
		context.Context, string, int64, int64,
	) (*Task, error)
}

type Options struct {
	CredentialSecret                 string
	Now                              func() time.Time
	NewID                            func(string) string
	MaxActiveTasksPerAuthorization   int
	MaxTaskRetries                   int
	MaxModelTokensPerTask            int64
	InputCostMicrosPerMillionTokens  int64
	OutputCostMicrosPerMillionTokens int64
	MaxModelCostMicrosPerTask        int64
	LeaseDuration                    time.Duration
	LeaseRenewInterval               time.Duration
}

type Dependencies struct {
	Store           Store
	Core            CapabilityGateway
	Generator       Generator
	ToolCaller      ToolCaller
	Reviewer        Reviewer
	Authority       Authority
	ScopedAuthority ScopedAuthority
	Catalog         CapabilityCatalog
	L3Reviewer      L3Reviewer
	Compliance      ComplianceChecker
	Options         Options
}
