package biz

import (
	"context"
	"time"

	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing"
	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/contract"
	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordassistant/inpatientbilling"
)

type ClinicalWorkflowStore interface {
	CreateInpatientRecord(
		context.Context, *mra.InpatientRecordDTO, string, string, string, string,
	) (*mra.InpatientRecordDTO, error)
	GetInpatientRecord(context.Context, string) (*mra.InpatientRecordDTO, error)
	FindInpatientRecordByRequest(context.Context, string) (*mra.InpatientRecordDTO, error)
	TransitionInpatientRecord(
		context.Context, string, string, string, string, string, string,
		int64, int64, string, string,
	) (*mra.InpatientRecordDTO, error)
	ListInpatientRecords(
		context.Context, string, string, string, string, string, int32, int32,
	) ([]*mra.InpatientRecordDTO, error)
	RecordInpatientObservation(
		context.Context, *mra.InpatientObservationDTO, string, string,
	) (*mra.InpatientObservationDTO, error)
	ListInpatientObservations(
		context.Context, string, string, string, int32, int32,
	) ([]*mra.InpatientObservationDTO, error)
}

type ObservationBatchStore interface {
	RecordInpatientObservationBatch(
		context.Context, []*mra.InpatientObservationDTO, string, string,
	) ([]*mra.InpatientObservationDTO, error)
}

type ScaleRuleStore interface {
	CreateInpatientScaleRule(
		context.Context, *mra.InpatientScaleRuleDTO, string, string,
	) (*mra.InpatientScaleRuleDTO, error)
	GetActiveInpatientScaleRule(
		context.Context, string, string,
	) (*mra.InpatientScaleRuleDTO, error)
	RetireInpatientScaleRule(
		context.Context, string, string, string, string,
	) (*mra.InpatientScaleRuleDTO, error)
	ListInpatientScaleRules(
		context.Context, string, bool, int32, int32,
	) ([]*mra.InpatientScaleRuleDTO, error)
}

type MDTStore interface {
	AppendInpatientMDTOpinion(
		context.Context, string, string, string, int64, string, string,
	) (*mra.InpatientRecordDTO, error)
}

type TransfusionProcessStore interface {
	AppendInpatientTransfusionProcess(
		context.Context, string, int64, float64, float64, string, string,
		int64, string, string,
	) (*mra.InpatientRecordDTO, error)
}

type DemoAdapterStore interface {
	EmitInpatientDemoAdapterEvent(
		context.Context, string, string, string, int64, int64, string, string, string,
	) (*mra.InpatientRecordDTO, error)
}

type ClinicalResultStore interface {
	PublishClinicalResult(
		context.Context, *mra.ClinicalResultDTO, string, string,
	) (*mra.ClinicalResultDTO, error)
	ListClinicalResults(
		context.Context, string, string, bool, int32, int32,
	) ([]*mra.ClinicalResultDTO, error)
}

type InpatientBilling interface {
	CreatePriceRule(
		context.Context, *mra.CreateInpatientPriceRuleReq,
	) (*mra.InpatientPriceRuleDTO, error)
	ResolvePrice(
		context.Context, inpatientbilling.ChargeInput,
	) (*mra.ResolveInpatientPriceResp, error)
	CreateCharge(
		context.Context, inpatientbilling.ChargeInput,
	) (*mra.InpatientChargeDTO, error)
	CreateAdjustment(
		context.Context, inpatientbilling.AdjustmentInput,
	) (*mra.InpatientChargeAdjustmentDTO, error)
	CreateAutomaticCharges(
		context.Context, inpatientbilling.AutomaticInput,
	) ([]*mra.InpatientChargeDTO, error)
	CreateSettlement(
		context.Context, inpatientbilling.SettlementInput,
	) (*mra.InpatientSettlementDTO, error)
	RefundBillingOrder(
		context.Context, string, string, string, string,
	) (*billing.OrderResp, error)
	List(
		context.Context, string, string, int32, int32,
	) (*mra.ListInpatientBillingResp, error)
}

type PatientMergeStore interface {
	CreatePatientMergeCandidate(
		context.Context, *mra.PatientMergeCandidateDTO, string,
	) (*mra.PatientMergeCandidateDTO, error)
	DecidePatientMergeCandidate(
		context.Context, string, string, int64, string, string, string, string,
	) (*mra.PatientMergeCandidateDTO, error)
	ListPatientMergeCandidates(
		context.Context, string, int32, int32,
	) ([]*mra.PatientMergeCandidateDTO, error)
}

type ComplianceQueryStore interface {
	ListInpatientAudit(
		context.Context, int64, int64, string, string, string, int32, int32,
	) ([]*mra.InpatientAuditEventDTO, error)
	ListCaseRevisions(
		context.Context, string, int32, int32,
	) ([]*mra.CaseRevisionDTO, error)
}

type InpatientRecordBatchStore interface {
	CreateInpatientRecordBatch(
		context.Context, []*mra.InpatientRecordDTO, []string, []string, string,
	) ([]*mra.InpatientRecordDTO, error)
}

type OrderTaskPlannerStore interface {
	ListInpatientOrdersForTaskPlanning(
		context.Context,
	) ([]*mra.InpatientRecordDTO, error)
}

type ConsumableStore interface {
	ListConsumableUsage(
		context.Context, string, string, string, int32, int32,
	) ([]*mra.InpatientRecordDTO, error)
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
	) ([]*mra.InpatientWorkloadRowDTO, int64, error)
	CreateInpatientWorkloadSnapshot(
		context.Context, *mra.InpatientWorkloadSnapshotDTO, []byte, int64, string, string,
	) (*mra.InpatientWorkloadSnapshotDTO, error)
	ListInpatientWorkloadSnapshots(
		context.Context, int64, int64, string, string, int32, int32,
	) ([]*mra.InpatientWorkloadSnapshotDTO, error)
}

type SafetyIncidentStore interface {
	InvestigateInpatientSafetyIncident(
		context.Context, string, string, []string, int64, string, string, string,
	) (*mra.InpatientRecordDTO, []string, error)
}

type NotificationStore interface {
	ListInpatientNotifications(
		context.Context, string, string, string, int32, int32,
	) ([]*mra.InpatientNotificationDTO, error)
	AcknowledgeInpatientNotification(
		context.Context, string, int64, string, string, string,
	) (*mra.InpatientNotificationDTO, error)
}

type ConsultationStore interface {
	EscalateOverdueConsultationsOnce(context.Context) (bool, error)
}

type CareDeviceStore interface {
	PlaceInpatientCareDevice(
		context.Context, *mra.InpatientCareDeviceDTO, string, string, string,
	) (*mra.InpatientCareDeviceDTO, string, error)
	ReviewInpatientCareDevice(
		context.Context, string, int64, int64, string, string, string, string, string,
	) (*mra.InpatientCareDeviceDTO, string, error)
	RemoveInpatientCareDevice(
		context.Context, string, int64, string, string, string, string,
	) (*mra.InpatientCareDeviceDTO, error)
	ListInpatientCareDevices(
		context.Context, string, string, string, int32, int32,
	) ([]*mra.InpatientCareDeviceDTO, error)
	GetInpatientCareDevice(context.Context, string) (*mra.InpatientCareDeviceDTO, error)
}

type TerminalStayStore interface {
	TerminateInpatientStay(
		context.Context, *mra.InpatientRecordDTO, string, int64, string, string, string,
	) (*mra.EncounterDTO, *mra.InpatientRecordDTO, error)
}

type CorrectionStore interface {
	CreateInpatientCorrection(
		context.Context, *mra.InpatientRecordDTO, string, string, string, string,
	) (*mra.InpatientRecordDTO, *mra.EncounterDTO, error)
}

type RescueStore interface {
	AppendInpatientRescue(
		context.Context, string, int64, []string, string, int64, string, string,
	) (*mra.InpatientRecordDTO, error)
}

type CarePlanStore interface {
	CreateInpatientCarePlan(
		context.Context, *mra.InpatientCarePlanDTO, string, string,
	) (*mra.InpatientCarePlanDTO, error)
	CompleteInpatientCarePlan(
		context.Context, string, string, int64, string, string, string,
	) (*mra.InpatientCarePlanDTO, error)
	ListInpatientCarePlans(
		context.Context, string, bool, int32, int32,
	) ([]*mra.InpatientCarePlanDTO, error)
	GetInpatientCarePlan(context.Context, string) (*mra.InpatientCarePlanDTO, error)
	RecordInpatientEducation(
		context.Context, *mra.InpatientEducationDTO, string, string,
	) (*mra.InpatientEducationDTO, error)
	ListInpatientEducation(
		context.Context, string, int32, int32,
	) ([]*mra.InpatientEducationDTO, error)
}
