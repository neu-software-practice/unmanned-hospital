package biz

import (
	"context"
	"time"

	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing"
	ca "github.com/neu-software-practice/unmanned-hospital/kitex_gen/caseassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/contract"
	"github.com/neu-software-practice/unmanned-hospital/service/caseassistant/inpatientbilling"
)

type ClinicalWorkflowStore interface {
	CreateInpatientRecord(
		context.Context, *ca.InpatientRecordDTO, string, string, string, string,
	) (*ca.InpatientRecordDTO, error)
	GetInpatientRecord(context.Context, string) (*ca.InpatientRecordDTO, error)
	FindInpatientRecordByRequest(context.Context, string) (*ca.InpatientRecordDTO, error)
	TransitionInpatientRecord(
		context.Context, string, string, string, string, string, string,
		int64, int64, string, string,
	) (*ca.InpatientRecordDTO, error)
	ListInpatientRecords(
		context.Context, string, string, string, string, string, int32, int32,
	) ([]*ca.InpatientRecordDTO, error)
	RecordInpatientObservation(
		context.Context, *ca.InpatientObservationDTO, string, string,
	) (*ca.InpatientObservationDTO, error)
	ListInpatientObservations(
		context.Context, string, string, string, int32, int32,
	) ([]*ca.InpatientObservationDTO, error)
}

type ObservationBatchStore interface {
	RecordInpatientObservationBatch(
		context.Context, []*ca.InpatientObservationDTO, string, string,
	) ([]*ca.InpatientObservationDTO, error)
}

type ScaleRuleStore interface {
	CreateInpatientScaleRule(
		context.Context, *ca.InpatientScaleRuleDTO, string, string,
	) (*ca.InpatientScaleRuleDTO, error)
	GetActiveInpatientScaleRule(
		context.Context, string, string,
	) (*ca.InpatientScaleRuleDTO, error)
	RetireInpatientScaleRule(
		context.Context, string, string, string, string,
	) (*ca.InpatientScaleRuleDTO, error)
	ListInpatientScaleRules(
		context.Context, string, bool, int32, int32,
	) ([]*ca.InpatientScaleRuleDTO, error)
}

type MDTStore interface {
	AppendInpatientMDTOpinion(
		context.Context, string, string, string, int64, string, string,
	) (*ca.InpatientRecordDTO, error)
}

type TransfusionProcessStore interface {
	AppendInpatientTransfusionProcess(
		context.Context, string, int64, float64, float64, string, string,
		int64, string, string,
	) (*ca.InpatientRecordDTO, error)
}

type DemoAdapterStore interface {
	EmitInpatientDemoAdapterEvent(
		context.Context, string, string, string, int64, int64, string, string, string,
	) (*ca.InpatientRecordDTO, error)
}

type ClinicalResultStore interface {
	PublishClinicalResult(
		context.Context, *ca.ClinicalResultDTO, string, string,
	) (*ca.ClinicalResultDTO, error)
	ListClinicalResults(
		context.Context, string, string, bool, int32, int32,
	) ([]*ca.ClinicalResultDTO, error)
}

type InpatientBilling interface {
	CreatePriceRule(
		context.Context, *ca.CreateInpatientPriceRuleReq,
	) (*ca.InpatientPriceRuleDTO, error)
	ResolvePrice(
		context.Context, inpatientbilling.ChargeInput,
	) (*ca.ResolveInpatientPriceResp, error)
	CreateCharge(
		context.Context, inpatientbilling.ChargeInput,
	) (*ca.InpatientChargeDTO, error)
	CreateAdjustment(
		context.Context, inpatientbilling.AdjustmentInput,
	) (*ca.InpatientChargeAdjustmentDTO, error)
	CreateAutomaticCharges(
		context.Context, inpatientbilling.AutomaticInput,
	) ([]*ca.InpatientChargeDTO, error)
	CreateSettlement(
		context.Context, inpatientbilling.SettlementInput,
	) (*ca.InpatientSettlementDTO, error)
	RefundBillingOrder(
		context.Context, string, string, string, string,
	) (*billing.OrderResp, error)
	List(
		context.Context, string, string, int32, int32,
	) (*ca.ListInpatientBillingResp, error)
}

type PatientMergeStore interface {
	CreatePatientMergeCandidate(
		context.Context, *ca.PatientMergeCandidateDTO, string,
	) (*ca.PatientMergeCandidateDTO, error)
	DecidePatientMergeCandidate(
		context.Context, string, string, int64, string, string, string, string,
	) (*ca.PatientMergeCandidateDTO, error)
	ListPatientMergeCandidates(
		context.Context, string, int32, int32,
	) ([]*ca.PatientMergeCandidateDTO, error)
}

type ComplianceQueryStore interface {
	ListInpatientAudit(
		context.Context, int64, int64, string, string, string, int32, int32,
	) ([]*ca.InpatientAuditEventDTO, error)
	ListCaseRevisions(
		context.Context, string, int32, int32,
	) ([]*ca.CaseRevisionDTO, error)
}

type InpatientRecordBatchStore interface {
	CreateInpatientRecordBatch(
		context.Context, []*ca.InpatientRecordDTO, []string, []string, string,
	) ([]*ca.InpatientRecordDTO, error)
}

type OrderTaskPlannerStore interface {
	ListInpatientOrdersForTaskPlanning(
		context.Context,
	) ([]*ca.InpatientRecordDTO, error)
}

type ConsumableStore interface {
	ListConsumableUsage(
		context.Context, string, string, string, int32, int32,
	) ([]*ca.InpatientRecordDTO, error)
	RecallConsumableBatch(
		context.Context, string, string, string, string,
	) (int32, []string, error)
}

type OutboxStore interface {
	ClaimInpatientOutboxEvents(
		context.Context, string, int, time.Duration,
	) ([]contract.InpatientOutboxEvent, error)
	MarkInpatientOutboxPublished(context.Context, string, string) error
	MarkInpatientOutboxFailed(
		context.Context, contract.InpatientOutboxEvent, string, string,
	) (bool, error)
	InpatientOutboxCounts(context.Context) (map[string]int, error)
}

type OutboxPublisher interface {
	PublishInpatientOutboxEvent(context.Context, contract.InpatientOutboxEvent) error
}

type WorkloadStore interface {
	QueryInpatientWorkload(
		context.Context, int64, int64, string, string, string, int32, int32,
	) ([]*ca.InpatientWorkloadRowDTO, int64, error)
	CreateInpatientWorkloadSnapshot(
		context.Context, *ca.InpatientWorkloadSnapshotDTO, []byte, int64, string, string,
	) (*ca.InpatientWorkloadSnapshotDTO, error)
	ListInpatientWorkloadSnapshots(
		context.Context, int64, int64, string, string, int32, int32,
	) ([]*ca.InpatientWorkloadSnapshotDTO, error)
}

type SafetyIncidentStore interface {
	InvestigateInpatientSafetyIncident(
		context.Context, string, string, []string, int64, string, string, string,
	) (*ca.InpatientRecordDTO, []string, error)
}

type NotificationStore interface {
	ListInpatientNotifications(
		context.Context, string, string, string, int32, int32,
	) ([]*ca.InpatientNotificationDTO, error)
	AcknowledgeInpatientNotification(
		context.Context, string, int64, string, string, string,
	) (*ca.InpatientNotificationDTO, error)
}

type ConsultationStore interface {
	EscalateOverdueConsultationsOnce(context.Context) (bool, error)
}

type CareDeviceStore interface {
	PlaceInpatientCareDevice(
		context.Context, *ca.InpatientCareDeviceDTO, string, string, string,
	) (*ca.InpatientCareDeviceDTO, string, error)
	ReviewInpatientCareDevice(
		context.Context, string, int64, int64, string, string, string, string, string,
	) (*ca.InpatientCareDeviceDTO, string, error)
	RemoveInpatientCareDevice(
		context.Context, string, int64, string, string, string, string,
	) (*ca.InpatientCareDeviceDTO, error)
	ListInpatientCareDevices(
		context.Context, string, string, string, int32, int32,
	) ([]*ca.InpatientCareDeviceDTO, error)
	GetInpatientCareDevice(context.Context, string) (*ca.InpatientCareDeviceDTO, error)
}

type TerminalStayStore interface {
	TerminateInpatientStay(
		context.Context, *ca.InpatientRecordDTO, string, int64, string, string, string,
	) (*ca.EncounterDTO, *ca.InpatientRecordDTO, error)
}

type CorrectionStore interface {
	CreateInpatientCorrection(
		context.Context, *ca.InpatientRecordDTO, string, string, string, string,
	) (*ca.InpatientRecordDTO, *ca.EncounterDTO, error)
}

type RescueStore interface {
	AppendInpatientRescue(
		context.Context, string, int64, []string, string, int64, string, string,
	) (*ca.InpatientRecordDTO, error)
}

type CarePlanStore interface {
	CreateInpatientCarePlan(
		context.Context, *ca.InpatientCarePlanDTO, string, string,
	) (*ca.InpatientCarePlanDTO, error)
	CompleteInpatientCarePlan(
		context.Context, string, string, int64, string, string, string,
	) (*ca.InpatientCarePlanDTO, error)
	ListInpatientCarePlans(
		context.Context, string, bool, int32, int32,
	) ([]*ca.InpatientCarePlanDTO, error)
	GetInpatientCarePlan(context.Context, string) (*ca.InpatientCarePlanDTO, error)
	RecordInpatientEducation(
		context.Context, *ca.InpatientEducationDTO, string, string,
	) (*ca.InpatientEducationDTO, error)
	ListInpatientEducation(
		context.Context, string, int32, int32,
	) ([]*ca.InpatientEducationDTO, error)
}
