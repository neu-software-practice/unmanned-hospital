package handler

import (
	"context"
	"reflect"

	"github.com/bytedance/gopkg/cloud/metainfo"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/base"
	ca "github.com/neu-software-practice/unmanned-hospital/kitex_gen/caseassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/service/caseassistant/biz"
)

type Handler struct {
	service *biz.Service
}

func New(service *biz.Service) *Handler {
	return &Handler{service: service}
}

func metaValue(ctx context.Context, key string) string {
	value, _ := metainfo.GetPersistentValue(ctx, key)
	if value == "" {
		value, _ = metainfo.GetValue(ctx, key)
	}
	return value
}

type doctorRequest interface {
	SetDoctorId(string)
	GetDoctorId() string
}

type operatorRequest interface {
	SetOperatorId(string)
	GetOperatorId() string
}

type patientRequest interface {
	SetPatientId(string)
	GetPatientId() string
}

type actorRequest interface {
	SetActorId(string)
	GetActorId() string
}

type baseResponse interface {
	SetBase(*base.BaseResp)
}

func dispatch[Q doctorRequest, P baseResponse](
	ctx context.Context,
	service *biz.Service,
	req Q,
	fn func(*biz.Service, context.Context, Q) (P, error),
) (P, error) {
	var zero P
	doctorID := metaValue(ctx, "x-doctor-id")
	if doctorID == "" {
		doctorID = metaValue(ctx, "x-staff-id")
	}
	if doctorID == "" || isNil(req) {
		zero = newResponse[P]()
		zero.SetBase(errno.ToBaseResp(errno.ErrUnauthorized))
		return zero, nil
	}
	req.SetDoctorId(doctorID)
	resp, err := fn(service, ctx, req)
	if err == nil {
		return resp, nil
	}
	if !errno.IsBusiness(err) {
		return zero, err
	}
	if isNil(resp) {
		resp = newResponse[P]()
	}
	resp.SetBase(errno.ToBaseResp(err))
	return resp, nil
}

func dispatchOperator[Q operatorRequest, P baseResponse](
	ctx context.Context,
	service *biz.Service,
	req Q,
	fn func(*biz.Service, context.Context, Q) (P, error),
) (P, error) {
	var zero P
	operatorID := metaValue(ctx, "x-staff-id")
	if operatorID == "" {
		operatorID = metaValue(ctx, "x-doctor-id")
	}
	if operatorID == "" || isNil(req) {
		zero = newResponse[P]()
		zero.SetBase(errno.ToBaseResp(errno.ErrUnauthorized))
		return zero, nil
	}
	req.SetOperatorId(operatorID)
	resp, err := fn(service, ctx, req)
	if err == nil {
		return resp, nil
	}
	if !errno.IsBusiness(err) {
		return zero, err
	}
	if isNil(resp) {
		resp = newResponse[P]()
	}
	resp.SetBase(errno.ToBaseResp(err))
	return resp, nil
}

func dispatchPatient[Q patientRequest, P baseResponse](
	ctx context.Context,
	service *biz.Service,
	req Q,
	fn func(*biz.Service, context.Context, Q) (P, error),
) (P, error) {
	var zero P
	patientID := metaValue(ctx, "x-patient-id")
	if patientID == "" || isNil(req) {
		zero = newResponse[P]()
		zero.SetBase(errno.ToBaseResp(errno.ErrUnauthorized))
		return zero, nil
	}
	req.SetPatientId(patientID)
	resp, err := fn(service, ctx, req)
	if err == nil {
		return resp, nil
	}
	if !errno.IsBusiness(err) {
		return zero, err
	}
	if isNil(resp) {
		resp = newResponse[P]()
	}
	resp.SetBase(errno.ToBaseResp(err))
	return resp, nil
}

func dispatchActor[Q actorRequest, P baseResponse](
	ctx context.Context,
	service *biz.Service,
	req Q,
	fn func(*biz.Service, context.Context, Q) (P, error),
) (P, error) {
	var zero P
	actorID := metaValue(ctx, "x-staff-id")
	if actorID == "" {
		actorID = metaValue(ctx, "x-doctor-id")
	}
	if actorID == "" || isNil(req) {
		zero = newResponse[P]()
		zero.SetBase(errno.ToBaseResp(errno.ErrUnauthorized))
		return zero, nil
	}
	req.SetActorId(actorID)
	resp, err := fn(service, ctx, req)
	if err == nil {
		return resp, nil
	}
	if !errno.IsBusiness(err) {
		return zero, err
	}
	if isNil(resp) {
		resp = newResponse[P]()
	}
	resp.SetBase(errno.ToBaseResp(err))
	return resp, nil
}

func isNil(value any) bool {
	if value == nil {
		return true
	}
	v := reflect.ValueOf(value)
	return v.Kind() == reflect.Pointer && v.IsNil()
}

func newResponse[P baseResponse]() P {
	var zero P
	responseType := reflect.TypeOf(zero).Elem()
	return reflect.New(responseType).Interface().(P)
}

func (h *Handler) CreateCase(ctx context.Context, req *ca.CreateCaseReq) (*ca.CreateCaseResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CreateCase)
}
func (h *Handler) GetCase(ctx context.Context, req *ca.GetCaseReq) (*ca.GetCaseResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).GetCase)
}
func (h *Handler) ListCases(ctx context.Context, req *ca.ListCasesReq) (*ca.ListCasesResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ListCases)
}
func (h *Handler) UpdateCase(ctx context.Context, req *ca.UpdateCaseReq) (*ca.UpdateCaseResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).UpdateCase)
}
func (h *Handler) CreateImportCandidate(ctx context.Context, req *ca.CreateImportCandidateReq) (*ca.CreateImportCandidateResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CreateImportCandidate)
}
func (h *Handler) GetImportCandidate(ctx context.Context, req *ca.GetImportCandidateReq) (*ca.GetImportCandidateResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).GetImportCandidate)
}
func (h *Handler) AcceptImportCandidate(ctx context.Context, req *ca.AcceptImportCandidateReq) (*ca.AcceptImportCandidateResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).AcceptImportCandidate)
}
func (h *Handler) DiscardImportCandidate(ctx context.Context, req *ca.DiscardImportCandidateReq) (*ca.DiscardImportCandidateResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).DiscardImportCandidate)
}
func (h *Handler) CreatePatientMergeCandidate(ctx context.Context, req *ca.CreatePatientMergeCandidateReq) (*ca.CreatePatientMergeCandidateResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).CreatePatientMergeCandidate)
}
func (h *Handler) DecidePatientMergeCandidate(ctx context.Context, req *ca.DecidePatientMergeCandidateReq) (*ca.DecidePatientMergeCandidateResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).DecidePatientMergeCandidate)
}
func (h *Handler) ListPatientMergeCandidates(ctx context.Context, req *ca.ListPatientMergeCandidatesReq) (*ca.ListPatientMergeCandidatesResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).ListPatientMergeCandidates)
}
func (h *Handler) CreateWard(ctx context.Context, req *ca.CreateWardReq) (*ca.CreateWardResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CreateWard)
}
func (h *Handler) ListWards(ctx context.Context, req *ca.ListWardsReq) (*ca.ListWardsResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ListWards)
}
func (h *Handler) CreateCampus(ctx context.Context, req *ca.CreateCampusReq) (*ca.CreateCampusResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).CreateCampus)
}
func (h *Handler) ListCampuses(ctx context.Context, req *ca.ListCampusesReq) (*ca.ListCampusesResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).ListCampuses)
}
func (h *Handler) CreateDepartment(ctx context.Context, req *ca.CreateDepartmentReq) (*ca.CreateDepartmentResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).CreateDepartment)
}
func (h *Handler) SetDepartmentDisabled(ctx context.Context, req *ca.SetDepartmentDisabledReq) (*ca.SetDepartmentDisabledResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).SetDepartmentDisabled)
}
func (h *Handler) ListDepartments(ctx context.Context, req *ca.ListDepartmentsReq) (*ca.ListDepartmentsResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).ListDepartments)
}
func (h *Handler) CreateBed(ctx context.Context, req *ca.CreateBedReq) (*ca.CreateBedResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CreateBed)
}
func (h *Handler) ListBeds(ctx context.Context, req *ca.ListBedsReq) (*ca.ListBedsResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ListBeds)
}
func (h *Handler) UpdateBedStatus(ctx context.Context, req *ca.UpdateBedStatusReq) (*ca.UpdateBedStatusResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).UpdateBedStatus)
}
func (h *Handler) AdmitPatient(ctx context.Context, req *ca.AdmitPatientReq) (*ca.AdmitPatientResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).AdmitPatient)
}
func (h *Handler) GetEncounter(ctx context.Context, req *ca.GetEncounterReq) (*ca.GetEncounterResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).GetEncounter)
}
func (h *Handler) ListEncounters(ctx context.Context, req *ca.ListEncountersReq) (*ca.ListEncountersResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ListEncounters)
}
func (h *Handler) UpdateEncounter(ctx context.Context, req *ca.UpdateEncounterReq) (*ca.UpdateEncounterResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).UpdateEncounter)
}
func (h *Handler) TransferBed(ctx context.Context, req *ca.TransferBedReq) (*ca.TransferBedResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).TransferBed)
}
func (h *Handler) DischargeEncounter(ctx context.Context, req *ca.DischargeEncounterReq) (*ca.DischargeEncounterResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).DischargeEncounter)
}
func (h *Handler) ListEncounterEvents(ctx context.Context, req *ca.ListEncounterEventsReq) (*ca.ListEncounterEventsResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ListEncounterEvents)
}
func (h *Handler) CreatePreAdmission(ctx context.Context, req *ca.CreatePreAdmissionReq) (*ca.CreatePreAdmissionResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CreatePreAdmission)
}
func (h *Handler) GetPreAdmission(ctx context.Context, req *ca.GetPreAdmissionReq) (*ca.GetPreAdmissionResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).GetPreAdmission)
}
func (h *Handler) ListPreAdmissions(ctx context.Context, req *ca.ListPreAdmissionsReq) (*ca.ListPreAdmissionsResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ListPreAdmissions)
}
func (h *Handler) ReservePreAdmissionBed(ctx context.Context, req *ca.ReservePreAdmissionBedReq) (*ca.ReservePreAdmissionBedResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ReservePreAdmissionBed)
}
func (h *Handler) CancelPreAdmission(ctx context.Context, req *ca.CancelPreAdmissionReq) (*ca.CancelPreAdmissionResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CancelPreAdmission)
}
func (h *Handler) AdmitPreAdmission(ctx context.Context, req *ca.AdmitPreAdmissionReq) (*ca.AdmitPreAdmissionResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).AdmitPreAdmission)
}
func (h *Handler) ListBedWaitlist(ctx context.Context, req *ca.ListBedWaitlistReq) (*ca.ListBedWaitlistResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ListBedWaitlist)
}
func (h *Handler) ListBedCleaningTasks(ctx context.Context, req *ca.ListBedCleaningTasksReq) (*ca.ListBedCleaningTasksResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ListBedCleaningTasks)
}
func (h *Handler) CompleteBedCleaning(ctx context.Context, req *ca.CompleteBedCleaningReq) (*ca.CompleteBedCleaningResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CompleteBedCleaning)
}
func (h *Handler) ListBedOccupancyHistory(ctx context.Context, req *ca.ListBedOccupancyHistoryReq) (*ca.ListBedOccupancyHistoryResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ListBedOccupancyHistory)
}
func (h *Handler) CreateNurseStation(ctx context.Context, req *ca.CreateNurseStationReq) (*ca.CreateNurseStationResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).CreateNurseStation)
}
func (h *Handler) ListNurseStations(ctx context.Context, req *ca.ListNurseStationsReq) (*ca.ListNurseStationsResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).ListNurseStations)
}
func (h *Handler) AssignBedNurseStation(ctx context.Context, req *ca.AssignBedNurseStationReq) (*ca.AssignBedNurseStationResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).AssignBedNurseStation)
}
func (h *Handler) UpsertStaffCredential(ctx context.Context, req *ca.UpsertStaffCredentialReq) (*ca.UpsertStaffCredentialResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).UpsertStaffCredential)
}
func (h *Handler) GetStaffAuthorization(ctx context.Context, req *ca.GetStaffAuthorizationReq) (*ca.GetStaffAuthorizationResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).GetStaffAuthorization)
}
func (h *Handler) CreateCoverageAssignment(ctx context.Context, req *ca.CreateCoverageAssignmentReq) (*ca.CreateCoverageAssignmentResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).CreateCoverageAssignment)
}
func (h *Handler) CancelCoverageAssignment(ctx context.Context, req *ca.CancelCoverageAssignmentReq) (*ca.CancelCoverageAssignmentResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).CancelCoverageAssignment)
}
func (h *Handler) ListCoverageAssignments(ctx context.Context, req *ca.ListCoverageAssignmentsReq) (*ca.ListCoverageAssignmentsResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).ListCoverageAssignments)
}
func (h *Handler) CreateWardStandard(ctx context.Context, req *ca.CreateWardStandardReq) (*ca.CreateWardStandardResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).CreateWardStandard)
}
func (h *Handler) PublishWardStandard(ctx context.Context, req *ca.PublishWardStandardReq) (*ca.PublishWardStandardResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).PublishWardStandard)
}
func (h *Handler) ListWardStandards(ctx context.Context, req *ca.ListWardStandardsReq) (*ca.ListWardStandardsResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).ListWardStandards)
}
func (h *Handler) PreviewWardStandardImpact(ctx context.Context, req *ca.PreviewWardStandardImpactReq) (*ca.PreviewWardStandardImpactResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).PreviewWardStandardImpact)
}
func (h *Handler) MigrateInpatientWardStandard(ctx context.Context, req *ca.MigrateInpatientWardStandardReq) (*ca.MigrateInpatientWardStandardResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).MigrateInpatientWardStandard)
}
func (h *Handler) SetPatientNursingLevel(ctx context.Context, req *ca.SetPatientNursingLevelReq) (*ca.SetPatientNursingLevelResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).SetPatientNursingLevel)
}
func (h *Handler) ListPatientNursingLevels(ctx context.Context, req *ca.ListPatientNursingLevelsReq) (*ca.ListPatientNursingLevelsResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ListPatientNursingLevels)
}
func (h *Handler) CreateNursingTask(ctx context.Context, req *ca.CreateNursingTaskReq) (*ca.CreateNursingTaskResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CreateNursingTask)
}
func (h *Handler) AssignNursingTask(ctx context.Context, req *ca.AssignNursingTaskReq) (*ca.AssignNursingTaskResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).AssignNursingTask)
}
func (h *Handler) CompleteNursingTask(ctx context.Context, req *ca.CompleteNursingTaskReq) (*ca.CompleteNursingTaskResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CompleteNursingTask)
}
func (h *Handler) ListNursingTasks(ctx context.Context, req *ca.ListNursingTasksReq) (*ca.ListNursingTasksResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ListNursingTasks)
}
func (h *Handler) CreateClinicalHandover(ctx context.Context, req *ca.CreateClinicalHandoverReq) (*ca.CreateClinicalHandoverResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CreateClinicalHandover)
}
func (h *Handler) AcknowledgeClinicalHandover(ctx context.Context, req *ca.AcknowledgeClinicalHandoverReq) (*ca.AcknowledgeClinicalHandoverResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).AcknowledgeClinicalHandover)
}
func (h *Handler) ListClinicalHandovers(ctx context.Context, req *ca.ListClinicalHandoversReq) (*ca.ListClinicalHandoversResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).ListClinicalHandovers)
}
func (h *Handler) CreateWardShift(ctx context.Context, req *ca.CreateWardShiftReq) (*ca.CreateWardShiftResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).CreateWardShift)
}
func (h *Handler) SetWardShiftPublished(ctx context.Context, req *ca.SetWardShiftPublishedReq) (*ca.SetWardShiftPublishedResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).SetWardShiftPublished)
}
func (h *Handler) ListWardShifts(ctx context.Context, req *ca.ListWardShiftsReq) (*ca.ListWardShiftsResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).ListWardShifts)
}
func (h *Handler) ChangeAttendingDoctor(ctx context.Context, req *ca.ChangeAttendingDoctorReq) (*ca.ChangeAttendingDoctorResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ChangeAttendingDoctor)
}
func (h *Handler) AcceptAttendingDoctorChange(ctx context.Context, req *ca.AcceptAttendingDoctorChangeReq) (*ca.AcceptAttendingDoctorChangeResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).AcceptAttendingDoctorChange)
}
func (h *Handler) GetNurseStationBoard(ctx context.Context, req *ca.GetNurseStationBoardReq) (*ca.GetNurseStationBoardResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).GetNurseStationBoard)
}
func (h *Handler) CreateInpatientRecord(ctx context.Context, req *ca.CreateInpatientRecordReq) (*ca.CreateInpatientRecordResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CreateInpatientRecord)
}
func (h *Handler) TransitionInpatientRecord(ctx context.Context, req *ca.TransitionInpatientRecordReq) (*ca.TransitionInpatientRecordResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).TransitionInpatientRecord)
}
func (h *Handler) ListInpatientRecords(ctx context.Context, req *ca.ListInpatientRecordsReq) (*ca.ListInpatientRecordsResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ListInpatientRecords)
}
func (h *Handler) RecordInpatientObservation(ctx context.Context, req *ca.RecordInpatientObservationReq) (*ca.RecordInpatientObservationResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).RecordInpatientObservation)
}
func (h *Handler) RecordInpatientObservationBatch(ctx context.Context, req *ca.RecordInpatientObservationBatchReq) (*ca.RecordInpatientObservationBatchResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).RecordInpatientObservationBatch)
}
func (h *Handler) ListInpatientObservations(ctx context.Context, req *ca.ListInpatientObservationsReq) (*ca.ListInpatientObservationsResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ListInpatientObservations)
}
func (h *Handler) GetInpatientFluidBalance(ctx context.Context, req *ca.GetInpatientFluidBalanceReq) (*ca.GetInpatientFluidBalanceResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).GetInpatientFluidBalance)
}
func (h *Handler) CalculateInpatientEarlyWarningScore(ctx context.Context, req *ca.CalculateInpatientEarlyWarningScoreReq) (*ca.CalculateInpatientEarlyWarningScoreResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CalculateInpatientEarlyWarningScore)
}
func (h *Handler) GetPatientInpatientPortal(ctx context.Context, req *ca.GetPatientInpatientPortalReq) (*ca.GetPatientInpatientPortalResp, error) {
	return dispatchPatient(ctx, h.service, req, (*biz.Service).GetPatientInpatientPortal)
}
func (h *Handler) ListPatientInpatientRecords(ctx context.Context, req *ca.ListPatientInpatientRecordsReq) (*ca.ListPatientInpatientRecordsResp, error) {
	return dispatchPatient(ctx, h.service, req, (*biz.Service).ListPatientInpatientRecords)
}
func (h *Handler) RespondPatientRecord(ctx context.Context, req *ca.RespondPatientRecordReq) (*ca.RespondPatientRecordResp, error) {
	return dispatchPatient(ctx, h.service, req, (*biz.Service).RespondPatientRecord)
}
func (h *Handler) SubmitPatientRequest(ctx context.Context, req *ca.SubmitPatientRequestReq) (*ca.SubmitPatientRequestResp, error) {
	return dispatchPatient(ctx, h.service, req, (*biz.Service).SubmitPatientRequest)
}
func (h *Handler) PublishClinicalResultVersion(ctx context.Context, req *ca.PublishClinicalResultReq) (*ca.PublishClinicalResultResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).PublishClinicalResult)
}
func (h *Handler) ListClinicalResults(ctx context.Context, req *ca.ListClinicalResultsReq) (*ca.ListClinicalResultsResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ListClinicalResults)
}
func (h *Handler) DispenseInpatientMedication(ctx context.Context, req *ca.DispenseInpatientMedicationReq) (*ca.DispenseInpatientMedicationResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).DispenseInpatientMedication)
}
func (h *Handler) CreateInpatientPriceRule(ctx context.Context, req *ca.CreateInpatientPriceRuleReq) (*ca.CreateInpatientPriceRuleResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).CreateInpatientPriceRule)
}
func (h *Handler) ResolveInpatientPrice(ctx context.Context, req *ca.ResolveInpatientPriceReq) (*ca.ResolveInpatientPriceResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).ResolveInpatientPrice)
}
func (h *Handler) CreateInpatientCharge(ctx context.Context, req *ca.CreateInpatientChargeReq) (*ca.CreateInpatientChargeResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).CreateInpatientCharge)
}
func (h *Handler) CreateAutomaticInpatientCharge(ctx context.Context, req *ca.CreateAutomaticInpatientChargeReq) (*ca.CreateAutomaticInpatientChargeResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).CreateAutomaticInpatientCharge)
}
func (h *Handler) CreateInpatientSettlement(ctx context.Context, req *ca.CreateInpatientSettlementReq) (*ca.CreateInpatientSettlementResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).CreateInpatientSettlement)
}
func (h *Handler) ListInpatientBilling(ctx context.Context, req *ca.ListInpatientBillingReq) (*ca.ListInpatientBillingResp, error) {
	return dispatchPatient(ctx, h.service, req, (*biz.Service).ListInpatientBilling)
}
func (h *Handler) CreateInpatientFinancialTransaction(ctx context.Context, req *ca.CreateInpatientFinancialTransactionReq) (*ca.CreateInpatientFinancialTransactionResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).CreateInpatientFinancialTransaction)
}
func (h *Handler) CompleteInpatientFinancialTransaction(ctx context.Context, req *ca.CompleteInpatientFinancialTransactionReq) (*ca.CompleteInpatientFinancialTransactionResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).CompleteInpatientFinancialTransaction)
}
func (h *Handler) RefundInpatientBillingOrder(ctx context.Context, req *ca.RefundInpatientBillingOrderReq) (*ca.RefundInpatientBillingOrderResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).RefundInpatientBillingOrder)
}
func (h *Handler) CreateInpatientVerbalOrder(ctx context.Context, req *ca.CreateInpatientVerbalOrderReq) (*ca.CreateInpatientVerbalOrderResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CreateInpatientVerbalOrder)
}
func (h *Handler) ConfirmInpatientVerbalOrder(ctx context.Context, req *ca.ConfirmInpatientVerbalOrderReq) (*ca.ConfirmInpatientVerbalOrderResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ConfirmInpatientVerbalOrder)
}
func (h *Handler) CreateInpatientMedicationReconciliation(ctx context.Context, req *ca.CreateInpatientMedicationReconciliationReq) (*ca.CreateInpatientMedicationReconciliationResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CreateInpatientMedicationReconciliation)
}
func (h *Handler) ConfirmInpatientMedicationReconciliation(ctx context.Context, req *ca.ConfirmInpatientMedicationReconciliationReq) (*ca.ConfirmInpatientMedicationReconciliationResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ConfirmInpatientMedicationReconciliation)
}
func (h *Handler) ReviewInpatientMedicationOrder(ctx context.Context, req *ca.ReviewInpatientMedicationOrderReq) (*ca.ReviewInpatientMedicationOrderResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).ReviewInpatientMedicationOrder)
}
func (h *Handler) ReturnInpatientMedication(ctx context.Context, req *ca.ReturnInpatientMedicationReq) (*ca.ReturnInpatientMedicationResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).ReturnInpatientMedication)
}
func (h *Handler) CreateInpatientOrderSetTemplate(ctx context.Context, req *ca.CreateInpatientOrderSetTemplateReq) (*ca.CreateInpatientOrderSetTemplateResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CreateInpatientOrderSetTemplate)
}
func (h *Handler) ApplyInpatientOrderSet(ctx context.Context, req *ca.ApplyInpatientOrderSetReq) (*ca.ApplyInpatientOrderSetResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ApplyInpatientOrderSet)
}
func (h *Handler) ListConsumableUsage(ctx context.Context, req *ca.ListConsumableUsageReq) (*ca.ListConsumableUsageResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ListConsumableUsage)
}
func (h *Handler) RecallConsumableBatch(ctx context.Context, req *ca.RecallConsumableBatchReq) (*ca.RecallConsumableBatchResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).RecallConsumableBatch)
}
func (h *Handler) QueryInpatientWorkload(ctx context.Context, req *ca.QueryInpatientWorkloadReq) (*ca.QueryInpatientWorkloadResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).QueryInpatientWorkload)
}
func (h *Handler) CreateInpatientWorkloadSnapshot(ctx context.Context, req *ca.CreateInpatientWorkloadSnapshotReq) (*ca.CreateInpatientWorkloadSnapshotResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).CreateInpatientWorkloadSnapshot)
}
func (h *Handler) ListInpatientWorkloadSnapshots(ctx context.Context, req *ca.ListInpatientWorkloadSnapshotsReq) (*ca.ListInpatientWorkloadSnapshotsResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).ListInpatientWorkloadSnapshots)
}
func (h *Handler) ExportInpatientWorkloadCsv(ctx context.Context, req *ca.ExportInpatientWorkloadCsvReq) (*ca.ExportInpatientWorkloadCsvResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).ExportInpatientWorkloadCsv)
}
func (h *Handler) ReportInpatientSafetyIncident(ctx context.Context, req *ca.ReportInpatientSafetyIncidentReq) (*ca.ReportInpatientSafetyIncidentResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).ReportInpatientSafetyIncident)
}
func (h *Handler) InvestigateInpatientSafetyIncident(ctx context.Context, req *ca.InvestigateInpatientSafetyIncidentReq) (*ca.InvestigateInpatientSafetyIncidentResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).InvestigateInpatientSafetyIncident)
}
func (h *Handler) ListInpatientNotifications(ctx context.Context, req *ca.ListInpatientNotificationsReq) (*ca.ListInpatientNotificationsResp, error) {
	return dispatchActor(ctx, h.service, req, (*biz.Service).ListInpatientNotifications)
}
func (h *Handler) AcknowledgeInpatientNotification(ctx context.Context, req *ca.AcknowledgeInpatientNotificationReq) (*ca.AcknowledgeInpatientNotificationResp, error) {
	return dispatchActor(ctx, h.service, req, (*biz.Service).AcknowledgeInpatientNotification)
}
func (h *Handler) CreateInpatientConsultation(ctx context.Context, req *ca.CreateInpatientConsultationReq) (*ca.CreateInpatientConsultationResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CreateInpatientConsultation)
}
func (h *Handler) TransitionInpatientConsultation(ctx context.Context, req *ca.TransitionInpatientConsultationReq) (*ca.TransitionInpatientConsultationResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).TransitionInpatientConsultation)
}
func (h *Handler) CreateInpatientMDT(ctx context.Context, req *ca.CreateInpatientMDTReq) (*ca.CreateInpatientMDTResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CreateInpatientMDT)
}
func (h *Handler) AppendInpatientMDTOpinion(ctx context.Context, req *ca.AppendInpatientMDTOpinionReq) (*ca.AppendInpatientMDTOpinionResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).AppendInpatientMDTOpinion)
}
func (h *Handler) CloseInpatientMDT(ctx context.Context, req *ca.CloseInpatientMDTReq) (*ca.CloseInpatientMDTResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CloseInpatientMDT)
}
func (h *Handler) CreateInpatientSurgery(ctx context.Context, req *ca.CreateInpatientSurgeryReq) (*ca.CreateInpatientSurgeryResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CreateInpatientSurgery)
}
func (h *Handler) TransitionInpatientSurgery(ctx context.Context, req *ca.TransitionInpatientSurgeryReq) (*ca.TransitionInpatientSurgeryResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).TransitionInpatientSurgery)
}
func (h *Handler) CreateInpatientTransfusion(ctx context.Context, req *ca.CreateInpatientTransfusionReq) (*ca.CreateInpatientTransfusionResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CreateInpatientTransfusion)
}
func (h *Handler) TransitionInpatientTransfusion(ctx context.Context, req *ca.TransitionInpatientTransfusionReq) (*ca.TransitionInpatientTransfusionResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).TransitionInpatientTransfusion)
}
func (h *Handler) AppendInpatientTransfusionProcess(ctx context.Context, req *ca.AppendInpatientTransfusionProcessReq) (*ca.AppendInpatientTransfusionProcessResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).AppendInpatientTransfusionProcess)
}
func (h *Handler) EmitInpatientDemoAdapterEvent(ctx context.Context, req *ca.EmitInpatientDemoAdapterEventReq) (*ca.EmitInpatientDemoAdapterEventResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).EmitInpatientDemoAdapterEvent)
}
func (h *Handler) CreateInpatientScaleRule(ctx context.Context, req *ca.CreateInpatientScaleRuleReq) (*ca.CreateInpatientScaleRuleResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).CreateInpatientScaleRule)
}
func (h *Handler) RetireInpatientScaleRule(ctx context.Context, req *ca.RetireInpatientScaleRuleReq) (*ca.RetireInpatientScaleRuleResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).RetireInpatientScaleRule)
}
func (h *Handler) ListInpatientScaleRules(ctx context.Context, req *ca.ListInpatientScaleRulesReq) (*ca.ListInpatientScaleRulesResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).ListInpatientScaleRules)
}
func (h *Handler) ListInpatientAudit(ctx context.Context, req *ca.ListInpatientAuditReq) (*ca.ListInpatientAuditResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).ListInpatientAudit)
}
func (h *Handler) ListCaseRevisions(ctx context.Context, req *ca.ListCaseRevisionsReq) (*ca.ListCaseRevisionsResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).ListCaseRevisions)
}
func (h *Handler) CalculateInpatientRiskScale(ctx context.Context, req *ca.CalculateInpatientRiskScaleReq) (*ca.CalculateInpatientRiskScaleResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CalculateInpatientRiskScale)
}
func (h *Handler) PlaceInpatientCareDevice(ctx context.Context, req *ca.PlaceInpatientCareDeviceReq) (*ca.PlaceInpatientCareDeviceResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).PlaceInpatientCareDevice)
}
func (h *Handler) ReviewInpatientCareDevice(ctx context.Context, req *ca.ReviewInpatientCareDeviceReq) (*ca.ReviewInpatientCareDeviceResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ReviewInpatientCareDevice)
}
func (h *Handler) RemoveInpatientCareDevice(ctx context.Context, req *ca.RemoveInpatientCareDeviceReq) (*ca.RemoveInpatientCareDeviceResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).RemoveInpatientCareDevice)
}
func (h *Handler) ListInpatientCareDevices(ctx context.Context, req *ca.ListInpatientCareDevicesReq) (*ca.ListInpatientCareDevicesResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ListInpatientCareDevices)
}
func (h *Handler) TerminateInpatientStay(ctx context.Context, req *ca.TerminateInpatientStayReq) (*ca.TerminateInpatientStayResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).TerminateInpatientStay)
}
func (h *Handler) CreateInpatientCorrection(ctx context.Context, req *ca.CreateInpatientCorrectionReq) (*ca.CreateInpatientCorrectionResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).CreateInpatientCorrection)
}
func (h *Handler) CreateInpatientRescue(ctx context.Context, req *ca.CreateInpatientRescueReq) (*ca.CreateInpatientRescueResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CreateInpatientRescue)
}
func (h *Handler) AppendInpatientRescue(ctx context.Context, req *ca.AppendInpatientRescueReq) (*ca.AppendInpatientRescueResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).AppendInpatientRescue)
}
func (h *Handler) CompleteInpatientRescue(ctx context.Context, req *ca.CompleteInpatientRescueReq) (*ca.CompleteInpatientRescueResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CompleteInpatientRescue)
}
func (h *Handler) CreateInpatientCarePlan(ctx context.Context, req *ca.CreateInpatientCarePlanReq) (*ca.CreateInpatientCarePlanResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CreateInpatientCarePlan)
}
func (h *Handler) CompleteInpatientCarePlan(ctx context.Context, req *ca.CompleteInpatientCarePlanReq) (*ca.CompleteInpatientCarePlanResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CompleteInpatientCarePlan)
}
func (h *Handler) ListInpatientCarePlans(ctx context.Context, req *ca.ListInpatientCarePlansReq) (*ca.ListInpatientCarePlansResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ListInpatientCarePlans)
}
func (h *Handler) RecordInpatientEducation(ctx context.Context, req *ca.RecordInpatientEducationReq) (*ca.RecordInpatientEducationResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).RecordInpatientEducation)
}
func (h *Handler) ListInpatientEducation(ctx context.Context, req *ca.ListInpatientEducationReq) (*ca.ListInpatientEducationResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ListInpatientEducation)
}
func (h *Handler) CreateCareSource(ctx context.Context, req *ca.CreateCareSourceReq) (*ca.CreateCareSourceResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CreateCareSource)
}
func (h *Handler) UpdateCareSource(ctx context.Context, req *ca.UpdateCareSourceReq) (*ca.UpdateCareSourceResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).UpdateCareSource)
}
func (h *Handler) ListCareSources(ctx context.Context, req *ca.ListCareSourcesReq) (*ca.ListCareSourcesResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ListCareSources)
}
func (h *Handler) CreateCareTask(ctx context.Context, req *ca.CreateCareTaskReq) (*ca.CreateCareTaskResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CreateCareTask)
}
func (h *Handler) ConfirmCareTask(ctx context.Context, req *ca.ConfirmCareTaskReq) (*ca.ConfirmCareTaskResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ConfirmCareTask)
}
func (h *Handler) ListCareTasks(ctx context.Context, req *ca.ListCareTasksReq) (*ca.ListCareTasksResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ListCareTasks)
}
func (h *Handler) CreateDocumentTemplate(ctx context.Context, req *ca.CreateDocumentTemplateReq) (*ca.CreateDocumentTemplateResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CreateDocumentTemplate)
}
func (h *Handler) ListDocumentTemplates(ctx context.Context, req *ca.ListDocumentTemplatesReq) (*ca.ListDocumentTemplatesResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ListDocumentTemplates)
}
func (h *Handler) SetDocumentTemplatePublished(ctx context.Context, req *ca.SetDocumentTemplatePublishedReq) (*ca.SetDocumentTemplatePublishedResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).SetDocumentTemplatePublished)
}
func (h *Handler) RollbackDocumentTemplate(ctx context.Context, req *ca.RollbackDocumentTemplateReq) (*ca.RollbackDocumentTemplateResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).RollbackDocumentTemplate)
}
func (h *Handler) CreateDocumentDraft(ctx context.Context, req *ca.CreateDocumentDraftReq) (*ca.CreateDocumentDraftResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CreateDocumentDraft)
}
func (h *Handler) GetDocument(ctx context.Context, req *ca.GetDocumentReq) (*ca.GetDocumentResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).GetDocument)
}
func (h *Handler) ListDocuments(ctx context.Context, req *ca.ListDocumentsReq) (*ca.ListDocumentsResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ListDocuments)
}
func (h *Handler) UpdateDocumentVersion(ctx context.Context, req *ca.UpdateDocumentVersionReq) (*ca.UpdateDocumentVersionResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).UpdateDocumentVersion)
}
func (h *Handler) SubmitDocument(ctx context.Context, req *ca.SubmitDocumentReq) (*ca.SubmitDocumentResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).SubmitDocument)
}
func (h *Handler) SignDocument(ctx context.Context, req *ca.SignDocumentReq) (*ca.SignDocumentResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).SignDocument)
}
func (h *Handler) ReviseDocument(ctx context.Context, req *ca.ReviseDocumentReq) (*ca.ReviseDocumentResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ReviseDocument)
}
func (h *Handler) ListDocumentVersions(ctx context.Context, req *ca.ListDocumentVersionsReq) (*ca.ListDocumentVersionsResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ListDocumentVersions)
}
func (h *Handler) ListDocumentDeadlines(ctx context.Context, req *ca.ListDocumentDeadlinesReq) (*ca.ListDocumentDeadlinesResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ListDocumentDeadlines)
}
func (h *Handler) CreateDocumentGenerationTask(ctx context.Context, req *ca.CreateDocumentGenerationTaskReq) (*ca.CreateDocumentGenerationTaskResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CreateDocumentGenerationTask)
}
func (h *Handler) GetDocumentGenerationTask(ctx context.Context, req *ca.GetDocumentGenerationTaskReq) (*ca.GetDocumentGenerationTaskResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).GetDocumentGenerationTask)
}
func (h *Handler) CreateQualityRun(ctx context.Context, req *ca.CreateQualityRunReq) (*ca.CreateQualityRunResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CreateQualityRun)
}
func (h *Handler) GetQualityRun(ctx context.Context, req *ca.GetQualityRunReq) (*ca.GetQualityRunResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).GetQualityRun)
}
func (h *Handler) ListQualityDefects(ctx context.Context, req *ca.ListQualityDefectsReq) (*ca.ListQualityDefectsResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ListQualityDefects)
}
func (h *Handler) SubmitDefectRemediation(ctx context.Context, req *ca.SubmitDefectRemediationReq) (*ca.SubmitDefectRemediationResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).SubmitDefectRemediation)
}
func (h *Handler) AdjudicateQualityDefect(ctx context.Context, req *ca.AdjudicateQualityDefectReq) (*ca.AdjudicateQualityDefectResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).AdjudicateQualityDefect)
}
func (h *Handler) GetHomepage(ctx context.Context, req *ca.GetHomepageReq) (*ca.GetHomepageResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).GetHomepage)
}
func (h *Handler) RefreshHomepage(ctx context.Context, req *ca.RefreshHomepageReq) (*ca.RefreshHomepageResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).RefreshHomepage)
}
func (h *Handler) UpdateHomepage(ctx context.Context, req *ca.UpdateHomepageReq) (*ca.UpdateHomepageResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).UpdateHomepage)
}
func (h *Handler) ConfirmHomepage(ctx context.Context, req *ca.ConfirmHomepageReq) (*ca.ConfirmHomepageResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ConfirmHomepage)
}
func (h *Handler) ImportStandardPackage(ctx context.Context, req *ca.ImportStandardPackageReq) (*ca.ImportStandardPackageResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ImportStandardPackage)
}
func (h *Handler) ListStandardPackages(ctx context.Context, req *ca.ListStandardPackagesReq) (*ca.ListStandardPackagesResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ListStandardPackages)
}
func (h *Handler) SuggestIcdMappings(ctx context.Context, req *ca.SuggestIcdMappingsReq) (*ca.SuggestIcdMappingsResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).SuggestIcdMappings)
}
func (h *Handler) ConfirmIcdMapping(ctx context.Context, req *ca.ConfirmIcdMappingReq) (*ca.ConfirmIcdMappingResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ConfirmIcdMapping)
}
func (h *Handler) CreateArchive(ctx context.Context, req *ca.CreateArchiveReq) (*ca.CreateArchiveResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CreateArchive)
}
func (h *Handler) GetArchive(ctx context.Context, req *ca.GetArchiveReq) (*ca.GetArchiveResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).GetArchive)
}
func (h *Handler) SearchArchives(ctx context.Context, req *ca.SearchArchivesReq) (*ca.SearchArchivesResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).SearchArchives)
}
func (h *Handler) CreateExportTask(ctx context.Context, req *ca.CreateExportTaskReq) (*ca.CreateExportTaskResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CreateExportTask)
}
func (h *Handler) GetExportTask(ctx context.Context, req *ca.GetExportTaskReq) (*ca.GetExportTaskResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).GetExportTask)
}
func (h *Handler) GetExportContent(ctx context.Context, req *ca.GetExportContentReq) (*ca.GetExportContentResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).GetExportContent)
}
func (h *Handler) GetStatistics(ctx context.Context, req *ca.GetStatisticsReq) (*ca.GetStatisticsResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).GetStatistics)
}
func (h *Handler) GetStatisticsCsv(ctx context.Context, req *ca.GetStatisticsReq) (*ca.GetStatisticsCsvResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).GetStatisticsCsv)
}
func (h *Handler) UpsertDoctorWardAssignment(ctx context.Context, req *ca.UpsertDoctorWardAssignmentReq) (*ca.UpsertDoctorWardAssignmentResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).UpsertDoctorWardAssignment)
}
func (h *Handler) UpsertDoctorPatientGrant(ctx context.Context, req *ca.UpsertDoctorPatientGrantReq) (*ca.UpsertDoctorPatientGrantResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).UpsertDoctorPatientGrant)
}
func (h *Handler) RebuildArchiveSearchIndex(ctx context.Context, req *ca.RebuildArchiveSearchIndexReq) (*ca.RebuildArchiveSearchIndexResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).RebuildArchiveSearchIndex)
}
func (h *Handler) SuggestTerminology(ctx context.Context, req *ca.SuggestTerminologyReq) (*ca.SuggestTerminologyResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).SuggestTerminology)
}

func (h *Handler) ListPatientArchives(
	ctx context.Context, req *ca.ListPatientArchivesReq,
) (*ca.ListPatientArchivesResp, error) {
	patientID := metaValue(ctx, "x-patient-id")
	if patientID == "" || isNil(req) {
		return &ca.ListPatientArchivesResp{
			Base: errno.ToBaseResp(errno.ErrUnauthorized),
		}, nil
	}
	req.PatientId = patientID
	resp, err := h.service.ListPatientArchives(ctx, req)
	if err == nil {
		return resp, nil
	}
	if !errno.IsBusiness(err) {
		return nil, err
	}
	if isNil(resp) {
		resp = &ca.ListPatientArchivesResp{}
	}
	resp.Base = errno.ToBaseResp(err)
	return resp, nil
}

func (h *Handler) CreateDualControlApproval(
	ctx context.Context, req *ca.CreateDualControlApprovalReq,
) (*ca.CreateDualControlApprovalResp, error) {
	return dispatchOperator(ctx, h.service, req,
		(*biz.Service).CreateDualControlApproval)
}

func (h *Handler) DecideDualControlApproval(
	ctx context.Context, req *ca.DecideDualControlApprovalReq,
) (*ca.DecideDualControlApprovalResp, error) {
	return dispatchOperator(ctx, h.service, req,
		(*biz.Service).DecideDualControlApproval)
}

func (h *Handler) VerifyDualControlApproval(
	ctx context.Context, req *ca.VerifyDualControlApprovalReq,
) (*ca.VerifyDualControlApprovalResp, error) {
	return dispatchOperator(ctx, h.service, req,
		(*biz.Service).VerifyDualControlApproval)
}

func (h *Handler) MarkDualControlApprovalApplied(
	ctx context.Context, req *ca.MarkDualControlApprovalAppliedReq,
) (*ca.MarkDualControlApprovalAppliedResp, error) {
	return dispatchOperator(ctx, h.service, req,
		(*biz.Service).MarkDualControlApprovalApplied)
}

func (h *Handler) CreateInpatientChargeAdjustment(
	ctx context.Context, req *ca.CreateInpatientChargeAdjustmentReq,
) (*ca.CreateInpatientChargeAdjustmentResp, error) {
	return dispatchOperator(ctx, h.service, req,
		(*biz.Service).CreateInpatientChargeAdjustment)
}
