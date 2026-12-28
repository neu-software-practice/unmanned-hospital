package handler

import (
	"context"
	"reflect"

	"github.com/bytedance/gopkg/cloud/metainfo"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/base"
	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordassistant/biz"
)

type Handler struct {
	service               *biz.Service
	agentCredentialSecret string
}

func New(service *biz.Service) *Handler {
	return &Handler{service: service}
}

func (h *Handler) WithAgentCredentialSecret(secret string) *Handler {
	h.agentCredentialSecret = secret
	return h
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
	if err := service.CheckConvergence(req); err != nil {
		zero = newResponse[P]()
		zero.SetBase(errno.ToBaseResp(err))
		return zero, nil
	}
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
	if err := service.CheckConvergence(req); err != nil {
		zero = newResponse[P]()
		zero.SetBase(errno.ToBaseResp(err))
		return zero, nil
	}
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
	if err := service.CheckConvergence(req); err != nil {
		zero = newResponse[P]()
		zero.SetBase(errno.ToBaseResp(err))
		return zero, nil
	}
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
	if err := service.CheckConvergence(req); err != nil {
		zero = newResponse[P]()
		zero.SetBase(errno.ToBaseResp(err))
		return zero, nil
	}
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

func (h *Handler) CreateCase(ctx context.Context, req *mra.CreateCaseReq) (*mra.CreateCaseResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CreateCase)
}
func (h *Handler) GetCase(ctx context.Context, req *mra.GetCaseReq) (*mra.GetCaseResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).GetCase)
}
func (h *Handler) ListCases(ctx context.Context, req *mra.ListCasesReq) (*mra.ListCasesResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ListCases)
}
func (h *Handler) UpdateCase(ctx context.Context, req *mra.UpdateCaseReq) (*mra.UpdateCaseResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).UpdateCase)
}
func (h *Handler) CreateImportCandidate(ctx context.Context, req *mra.CreateImportCandidateReq) (*mra.CreateImportCandidateResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CreateImportCandidate)
}
func (h *Handler) GetImportCandidate(ctx context.Context, req *mra.GetImportCandidateReq) (*mra.GetImportCandidateResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).GetImportCandidate)
}
func (h *Handler) AcceptImportCandidate(ctx context.Context, req *mra.AcceptImportCandidateReq) (*mra.AcceptImportCandidateResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).AcceptImportCandidate)
}
func (h *Handler) DiscardImportCandidate(ctx context.Context, req *mra.DiscardImportCandidateReq) (*mra.DiscardImportCandidateResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).DiscardImportCandidate)
}
func (h *Handler) CreatePatientMergeCandidate(ctx context.Context, req *mra.CreatePatientMergeCandidateReq) (*mra.CreatePatientMergeCandidateResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).CreatePatientMergeCandidate)
}
func (h *Handler) DecidePatientMergeCandidate(ctx context.Context, req *mra.DecidePatientMergeCandidateReq) (*mra.DecidePatientMergeCandidateResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).DecidePatientMergeCandidate)
}
func (h *Handler) ListPatientMergeCandidates(ctx context.Context, req *mra.ListPatientMergeCandidatesReq) (*mra.ListPatientMergeCandidatesResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).ListPatientMergeCandidates)
}
func (h *Handler) CreateWard(ctx context.Context, req *mra.CreateWardReq) (*mra.CreateWardResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CreateWard)
}
func (h *Handler) ListWards(ctx context.Context, req *mra.ListWardsReq) (*mra.ListWardsResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ListWards)
}
func (h *Handler) CreateCampus(ctx context.Context, req *mra.CreateCampusReq) (*mra.CreateCampusResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).CreateCampus)
}
func (h *Handler) ListCampuses(ctx context.Context, req *mra.ListCampusesReq) (*mra.ListCampusesResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).ListCampuses)
}
func (h *Handler) CreateDepartment(ctx context.Context, req *mra.CreateDepartmentReq) (*mra.CreateDepartmentResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).CreateDepartment)
}
func (h *Handler) SetDepartmentDisabled(ctx context.Context, req *mra.SetDepartmentDisabledReq) (*mra.SetDepartmentDisabledResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).SetDepartmentDisabled)
}
func (h *Handler) ListDepartments(ctx context.Context, req *mra.ListDepartmentsReq) (*mra.ListDepartmentsResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).ListDepartments)
}
func (h *Handler) CreateBed(ctx context.Context, req *mra.CreateBedReq) (*mra.CreateBedResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CreateBed)
}
func (h *Handler) ListBeds(ctx context.Context, req *mra.ListBedsReq) (*mra.ListBedsResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ListBeds)
}
func (h *Handler) UpdateBedStatus(ctx context.Context, req *mra.UpdateBedStatusReq) (*mra.UpdateBedStatusResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).UpdateBedStatus)
}
func (h *Handler) AdmitPatient(ctx context.Context, req *mra.AdmitPatientReq) (*mra.AdmitPatientResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).AdmitPatient)
}
func (h *Handler) GetEncounter(ctx context.Context, req *mra.GetEncounterReq) (*mra.GetEncounterResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).GetEncounter)
}
func (h *Handler) ListEncounters(ctx context.Context, req *mra.ListEncountersReq) (*mra.ListEncountersResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ListEncounters)
}
func (h *Handler) UpdateEncounter(ctx context.Context, req *mra.UpdateEncounterReq) (*mra.UpdateEncounterResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).UpdateEncounter)
}
func (h *Handler) TransferBed(ctx context.Context, req *mra.TransferBedReq) (*mra.TransferBedResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).TransferBed)
}
func (h *Handler) DischargeEncounter(ctx context.Context, req *mra.DischargeEncounterReq) (*mra.DischargeEncounterResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).DischargeEncounter)
}
func (h *Handler) ListEncounterEvents(ctx context.Context, req *mra.ListEncounterEventsReq) (*mra.ListEncounterEventsResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ListEncounterEvents)
}
func (h *Handler) CreatePreAdmission(ctx context.Context, req *mra.CreatePreAdmissionReq) (*mra.CreatePreAdmissionResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CreatePreAdmission)
}
func (h *Handler) GetPreAdmission(ctx context.Context, req *mra.GetPreAdmissionReq) (*mra.GetPreAdmissionResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).GetPreAdmission)
}
func (h *Handler) ListPreAdmissions(ctx context.Context, req *mra.ListPreAdmissionsReq) (*mra.ListPreAdmissionsResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ListPreAdmissions)
}
func (h *Handler) ReservePreAdmissionBed(ctx context.Context, req *mra.ReservePreAdmissionBedReq) (*mra.ReservePreAdmissionBedResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ReservePreAdmissionBed)
}
func (h *Handler) CancelPreAdmission(ctx context.Context, req *mra.CancelPreAdmissionReq) (*mra.CancelPreAdmissionResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CancelPreAdmission)
}
func (h *Handler) AdmitPreAdmission(ctx context.Context, req *mra.AdmitPreAdmissionReq) (*mra.AdmitPreAdmissionResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).AdmitPreAdmission)
}
func (h *Handler) ListBedWaitlist(ctx context.Context, req *mra.ListBedWaitlistReq) (*mra.ListBedWaitlistResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ListBedWaitlist)
}
func (h *Handler) ListBedCleaningTasks(ctx context.Context, req *mra.ListBedCleaningTasksReq) (*mra.ListBedCleaningTasksResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ListBedCleaningTasks)
}
func (h *Handler) CompleteBedCleaning(ctx context.Context, req *mra.CompleteBedCleaningReq) (*mra.CompleteBedCleaningResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CompleteBedCleaning)
}
func (h *Handler) ListBedOccupancyHistory(ctx context.Context, req *mra.ListBedOccupancyHistoryReq) (*mra.ListBedOccupancyHistoryResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ListBedOccupancyHistory)
}
func (h *Handler) CreateNurseStation(ctx context.Context, req *mra.CreateNurseStationReq) (*mra.CreateNurseStationResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).CreateNurseStation)
}
func (h *Handler) ListNurseStations(ctx context.Context, req *mra.ListNurseStationsReq) (*mra.ListNurseStationsResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).ListNurseStations)
}
func (h *Handler) AssignBedNurseStation(ctx context.Context, req *mra.AssignBedNurseStationReq) (*mra.AssignBedNurseStationResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).AssignBedNurseStation)
}
func (h *Handler) UpsertStaffCredential(ctx context.Context, req *mra.UpsertStaffCredentialReq) (*mra.UpsertStaffCredentialResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).UpsertStaffCredential)
}
func (h *Handler) GetStaffAuthorization(ctx context.Context, req *mra.GetStaffAuthorizationReq) (*mra.GetStaffAuthorizationResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).GetStaffAuthorization)
}
func (h *Handler) CreateCoverageAssignment(ctx context.Context, req *mra.CreateCoverageAssignmentReq) (*mra.CreateCoverageAssignmentResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).CreateCoverageAssignment)
}
func (h *Handler) CancelCoverageAssignment(ctx context.Context, req *mra.CancelCoverageAssignmentReq) (*mra.CancelCoverageAssignmentResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).CancelCoverageAssignment)
}
func (h *Handler) ListCoverageAssignments(ctx context.Context, req *mra.ListCoverageAssignmentsReq) (*mra.ListCoverageAssignmentsResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).ListCoverageAssignments)
}
func (h *Handler) CreateWardStandard(ctx context.Context, req *mra.CreateWardStandardReq) (*mra.CreateWardStandardResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).CreateWardStandard)
}
func (h *Handler) PublishWardStandard(ctx context.Context, req *mra.PublishWardStandardReq) (*mra.PublishWardStandardResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).PublishWardStandard)
}
func (h *Handler) ListWardStandards(ctx context.Context, req *mra.ListWardStandardsReq) (*mra.ListWardStandardsResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).ListWardStandards)
}
func (h *Handler) PreviewWardStandardImpact(ctx context.Context, req *mra.PreviewWardStandardImpactReq) (*mra.PreviewWardStandardImpactResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).PreviewWardStandardImpact)
}
func (h *Handler) MigrateInpatientWardStandard(ctx context.Context, req *mra.MigrateInpatientWardStandardReq) (*mra.MigrateInpatientWardStandardResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).MigrateInpatientWardStandard)
}
func (h *Handler) SetPatientNursingLevel(ctx context.Context, req *mra.SetPatientNursingLevelReq) (*mra.SetPatientNursingLevelResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).SetPatientNursingLevel)
}
func (h *Handler) ListPatientNursingLevels(ctx context.Context, req *mra.ListPatientNursingLevelsReq) (*mra.ListPatientNursingLevelsResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ListPatientNursingLevels)
}
func (h *Handler) CreateNursingTask(ctx context.Context, req *mra.CreateNursingTaskReq) (*mra.CreateNursingTaskResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CreateNursingTask)
}
func (h *Handler) AssignNursingTask(ctx context.Context, req *mra.AssignNursingTaskReq) (*mra.AssignNursingTaskResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).AssignNursingTask)
}
func (h *Handler) CompleteNursingTask(ctx context.Context, req *mra.CompleteNursingTaskReq) (*mra.CompleteNursingTaskResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CompleteNursingTask)
}
func (h *Handler) ListNursingTasks(ctx context.Context, req *mra.ListNursingTasksReq) (*mra.ListNursingTasksResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ListNursingTasks)
}
func (h *Handler) CreateClinicalHandover(ctx context.Context, req *mra.CreateClinicalHandoverReq) (*mra.CreateClinicalHandoverResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CreateClinicalHandover)
}
func (h *Handler) AcknowledgeClinicalHandover(ctx context.Context, req *mra.AcknowledgeClinicalHandoverReq) (*mra.AcknowledgeClinicalHandoverResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).AcknowledgeClinicalHandover)
}
func (h *Handler) ListClinicalHandovers(ctx context.Context, req *mra.ListClinicalHandoversReq) (*mra.ListClinicalHandoversResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).ListClinicalHandovers)
}
func (h *Handler) CreateWardShift(ctx context.Context, req *mra.CreateWardShiftReq) (*mra.CreateWardShiftResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).CreateWardShift)
}
func (h *Handler) SetWardShiftPublished(ctx context.Context, req *mra.SetWardShiftPublishedReq) (*mra.SetWardShiftPublishedResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).SetWardShiftPublished)
}
func (h *Handler) ListWardShifts(ctx context.Context, req *mra.ListWardShiftsReq) (*mra.ListWardShiftsResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).ListWardShifts)
}
func (h *Handler) ChangeAttendingDoctor(ctx context.Context, req *mra.ChangeAttendingDoctorReq) (*mra.ChangeAttendingDoctorResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ChangeAttendingDoctor)
}
func (h *Handler) AcceptAttendingDoctorChange(ctx context.Context, req *mra.AcceptAttendingDoctorChangeReq) (*mra.AcceptAttendingDoctorChangeResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).AcceptAttendingDoctorChange)
}
func (h *Handler) GetNurseStationBoard(ctx context.Context, req *mra.GetNurseStationBoardReq) (*mra.GetNurseStationBoardResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).GetNurseStationBoard)
}
func (h *Handler) CreateInpatientRecord(ctx context.Context, req *mra.CreateInpatientRecordReq) (*mra.CreateInpatientRecordResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CreateInpatientRecord)
}
func (h *Handler) TransitionInpatientRecord(ctx context.Context, req *mra.TransitionInpatientRecordReq) (*mra.TransitionInpatientRecordResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).TransitionInpatientRecord)
}
func (h *Handler) ListInpatientRecords(ctx context.Context, req *mra.ListInpatientRecordsReq) (*mra.ListInpatientRecordsResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ListInpatientRecords)
}
func (h *Handler) RecordInpatientObservation(ctx context.Context, req *mra.RecordInpatientObservationReq) (*mra.RecordInpatientObservationResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).RecordInpatientObservation)
}
func (h *Handler) RecordInpatientObservationBatch(ctx context.Context, req *mra.RecordInpatientObservationBatchReq) (*mra.RecordInpatientObservationBatchResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).RecordInpatientObservationBatch)
}
func (h *Handler) ListInpatientObservations(ctx context.Context, req *mra.ListInpatientObservationsReq) (*mra.ListInpatientObservationsResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ListInpatientObservations)
}
func (h *Handler) GetInpatientFluidBalance(ctx context.Context, req *mra.GetInpatientFluidBalanceReq) (*mra.GetInpatientFluidBalanceResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).GetInpatientFluidBalance)
}
func (h *Handler) CalculateInpatientEarlyWarningScore(ctx context.Context, req *mra.CalculateInpatientEarlyWarningScoreReq) (*mra.CalculateInpatientEarlyWarningScoreResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CalculateInpatientEarlyWarningScore)
}
func (h *Handler) GetPatientInpatientPortal(ctx context.Context, req *mra.GetPatientInpatientPortalReq) (*mra.GetPatientInpatientPortalResp, error) {
	return dispatchPatient(ctx, h.service, req, (*biz.Service).GetPatientInpatientPortal)
}
func (h *Handler) ListPatientInpatientRecords(ctx context.Context, req *mra.ListPatientInpatientRecordsReq) (*mra.ListPatientInpatientRecordsResp, error) {
	return dispatchPatient(ctx, h.service, req, (*biz.Service).ListPatientInpatientRecords)
}
func (h *Handler) RespondPatientRecord(ctx context.Context, req *mra.RespondPatientRecordReq) (*mra.RespondPatientRecordResp, error) {
	return dispatchPatient(ctx, h.service, req, (*biz.Service).RespondPatientRecord)
}
func (h *Handler) SubmitPatientRequest(ctx context.Context, req *mra.SubmitPatientRequestReq) (*mra.SubmitPatientRequestResp, error) {
	return dispatchPatient(ctx, h.service, req, (*biz.Service).SubmitPatientRequest)
}
func (h *Handler) PublishClinicalResultVersion(ctx context.Context, req *mra.PublishClinicalResultReq) (*mra.PublishClinicalResultResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).PublishClinicalResult)
}
func (h *Handler) ListClinicalResults(ctx context.Context, req *mra.ListClinicalResultsReq) (*mra.ListClinicalResultsResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ListClinicalResults)
}
func (h *Handler) DispenseInpatientMedication(ctx context.Context, req *mra.DispenseInpatientMedicationReq) (*mra.DispenseInpatientMedicationResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).DispenseInpatientMedication)
}
func (h *Handler) CreateInpatientPriceRule(ctx context.Context, req *mra.CreateInpatientPriceRuleReq) (*mra.CreateInpatientPriceRuleResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).CreateInpatientPriceRule)
}
func (h *Handler) ResolveInpatientPrice(ctx context.Context, req *mra.ResolveInpatientPriceReq) (*mra.ResolveInpatientPriceResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).ResolveInpatientPrice)
}
func (h *Handler) CreateInpatientCharge(ctx context.Context, req *mra.CreateInpatientChargeReq) (*mra.CreateInpatientChargeResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).CreateInpatientCharge)
}
func (h *Handler) CreateAutomaticInpatientCharge(ctx context.Context, req *mra.CreateAutomaticInpatientChargeReq) (*mra.CreateAutomaticInpatientChargeResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).CreateAutomaticInpatientCharge)
}
func (h *Handler) CreateInpatientSettlement(ctx context.Context, req *mra.CreateInpatientSettlementReq) (*mra.CreateInpatientSettlementResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).CreateInpatientSettlement)
}
func (h *Handler) ListInpatientBilling(ctx context.Context, req *mra.ListInpatientBillingReq) (*mra.ListInpatientBillingResp, error) {
	return dispatchPatient(ctx, h.service, req, (*biz.Service).ListInpatientBilling)
}
func (h *Handler) CreateInpatientFinancialTransaction(ctx context.Context, req *mra.CreateInpatientFinancialTransactionReq) (*mra.CreateInpatientFinancialTransactionResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).CreateInpatientFinancialTransaction)
}
func (h *Handler) CompleteInpatientFinancialTransaction(ctx context.Context, req *mra.CompleteInpatientFinancialTransactionReq) (*mra.CompleteInpatientFinancialTransactionResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).CompleteInpatientFinancialTransaction)
}
func (h *Handler) RefundInpatientBillingOrder(ctx context.Context, req *mra.RefundInpatientBillingOrderReq) (*mra.RefundInpatientBillingOrderResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).RefundInpatientBillingOrder)
}
func (h *Handler) CreateInpatientVerbalOrder(ctx context.Context, req *mra.CreateInpatientVerbalOrderReq) (*mra.CreateInpatientVerbalOrderResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CreateInpatientVerbalOrder)
}
func (h *Handler) ConfirmInpatientVerbalOrder(ctx context.Context, req *mra.ConfirmInpatientVerbalOrderReq) (*mra.ConfirmInpatientVerbalOrderResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ConfirmInpatientVerbalOrder)
}
func (h *Handler) CreateInpatientMedicationReconciliation(ctx context.Context, req *mra.CreateInpatientMedicationReconciliationReq) (*mra.CreateInpatientMedicationReconciliationResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CreateInpatientMedicationReconciliation)
}
func (h *Handler) ConfirmInpatientMedicationReconciliation(ctx context.Context, req *mra.ConfirmInpatientMedicationReconciliationReq) (*mra.ConfirmInpatientMedicationReconciliationResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ConfirmInpatientMedicationReconciliation)
}
func (h *Handler) ReviewInpatientMedicationOrder(ctx context.Context, req *mra.ReviewInpatientMedicationOrderReq) (*mra.ReviewInpatientMedicationOrderResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).ReviewInpatientMedicationOrder)
}
func (h *Handler) ReturnInpatientMedication(ctx context.Context, req *mra.ReturnInpatientMedicationReq) (*mra.ReturnInpatientMedicationResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).ReturnInpatientMedication)
}
func (h *Handler) CreateInpatientOrderSetTemplate(ctx context.Context, req *mra.CreateInpatientOrderSetTemplateReq) (*mra.CreateInpatientOrderSetTemplateResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CreateInpatientOrderSetTemplate)
}
func (h *Handler) ApplyInpatientOrderSet(ctx context.Context, req *mra.ApplyInpatientOrderSetReq) (*mra.ApplyInpatientOrderSetResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ApplyInpatientOrderSet)
}
func (h *Handler) ListConsumableUsage(ctx context.Context, req *mra.ListConsumableUsageReq) (*mra.ListConsumableUsageResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ListConsumableUsage)
}
func (h *Handler) RecallConsumableBatch(ctx context.Context, req *mra.RecallConsumableBatchReq) (*mra.RecallConsumableBatchResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).RecallConsumableBatch)
}
func (h *Handler) QueryInpatientWorkload(ctx context.Context, req *mra.QueryInpatientWorkloadReq) (*mra.QueryInpatientWorkloadResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).QueryInpatientWorkload)
}
func (h *Handler) CreateInpatientWorkloadSnapshot(ctx context.Context, req *mra.CreateInpatientWorkloadSnapshotReq) (*mra.CreateInpatientWorkloadSnapshotResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).CreateInpatientWorkloadSnapshot)
}
func (h *Handler) ListInpatientWorkloadSnapshots(ctx context.Context, req *mra.ListInpatientWorkloadSnapshotsReq) (*mra.ListInpatientWorkloadSnapshotsResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).ListInpatientWorkloadSnapshots)
}
func (h *Handler) ExportInpatientWorkloadCsv(ctx context.Context, req *mra.ExportInpatientWorkloadCsvReq) (*mra.ExportInpatientWorkloadCsvResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).ExportInpatientWorkloadCsv)
}
func (h *Handler) ReportInpatientSafetyIncident(ctx context.Context, req *mra.ReportInpatientSafetyIncidentReq) (*mra.ReportInpatientSafetyIncidentResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).ReportInpatientSafetyIncident)
}
func (h *Handler) InvestigateInpatientSafetyIncident(ctx context.Context, req *mra.InvestigateInpatientSafetyIncidentReq) (*mra.InvestigateInpatientSafetyIncidentResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).InvestigateInpatientSafetyIncident)
}
func (h *Handler) ListInpatientNotifications(ctx context.Context, req *mra.ListInpatientNotificationsReq) (*mra.ListInpatientNotificationsResp, error) {
	return dispatchActor(ctx, h.service, req, (*biz.Service).ListInpatientNotifications)
}
func (h *Handler) AcknowledgeInpatientNotification(ctx context.Context, req *mra.AcknowledgeInpatientNotificationReq) (*mra.AcknowledgeInpatientNotificationResp, error) {
	return dispatchActor(ctx, h.service, req, (*biz.Service).AcknowledgeInpatientNotification)
}
func (h *Handler) CreateInpatientConsultation(ctx context.Context, req *mra.CreateInpatientConsultationReq) (*mra.CreateInpatientConsultationResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CreateInpatientConsultation)
}
func (h *Handler) TransitionInpatientConsultation(ctx context.Context, req *mra.TransitionInpatientConsultationReq) (*mra.TransitionInpatientConsultationResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).TransitionInpatientConsultation)
}
func (h *Handler) CreateInpatientMDT(ctx context.Context, req *mra.CreateInpatientMDTReq) (*mra.CreateInpatientMDTResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CreateInpatientMDT)
}
func (h *Handler) AppendInpatientMDTOpinion(ctx context.Context, req *mra.AppendInpatientMDTOpinionReq) (*mra.AppendInpatientMDTOpinionResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).AppendInpatientMDTOpinion)
}
func (h *Handler) CloseInpatientMDT(ctx context.Context, req *mra.CloseInpatientMDTReq) (*mra.CloseInpatientMDTResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CloseInpatientMDT)
}
func (h *Handler) CreateInpatientSurgery(ctx context.Context, req *mra.CreateInpatientSurgeryReq) (*mra.CreateInpatientSurgeryResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CreateInpatientSurgery)
}
func (h *Handler) TransitionInpatientSurgery(ctx context.Context, req *mra.TransitionInpatientSurgeryReq) (*mra.TransitionInpatientSurgeryResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).TransitionInpatientSurgery)
}
func (h *Handler) CreateInpatientTransfusion(ctx context.Context, req *mra.CreateInpatientTransfusionReq) (*mra.CreateInpatientTransfusionResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CreateInpatientTransfusion)
}
func (h *Handler) TransitionInpatientTransfusion(ctx context.Context, req *mra.TransitionInpatientTransfusionReq) (*mra.TransitionInpatientTransfusionResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).TransitionInpatientTransfusion)
}
func (h *Handler) AppendInpatientTransfusionProcess(ctx context.Context, req *mra.AppendInpatientTransfusionProcessReq) (*mra.AppendInpatientTransfusionProcessResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).AppendInpatientTransfusionProcess)
}
func (h *Handler) EmitInpatientDemoAdapterEvent(ctx context.Context, req *mra.EmitInpatientDemoAdapterEventReq) (*mra.EmitInpatientDemoAdapterEventResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).EmitInpatientDemoAdapterEvent)
}
func (h *Handler) CreateInpatientScaleRule(ctx context.Context, req *mra.CreateInpatientScaleRuleReq) (*mra.CreateInpatientScaleRuleResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).CreateInpatientScaleRule)
}
func (h *Handler) RetireInpatientScaleRule(ctx context.Context, req *mra.RetireInpatientScaleRuleReq) (*mra.RetireInpatientScaleRuleResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).RetireInpatientScaleRule)
}
func (h *Handler) ListInpatientScaleRules(ctx context.Context, req *mra.ListInpatientScaleRulesReq) (*mra.ListInpatientScaleRulesResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).ListInpatientScaleRules)
}
func (h *Handler) ListInpatientAudit(ctx context.Context, req *mra.ListInpatientAuditReq) (*mra.ListInpatientAuditResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).ListInpatientAudit)
}
func (h *Handler) ListCaseRevisions(ctx context.Context, req *mra.ListCaseRevisionsReq) (*mra.ListCaseRevisionsResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).ListCaseRevisions)
}
func (h *Handler) CalculateInpatientRiskScale(ctx context.Context, req *mra.CalculateInpatientRiskScaleReq) (*mra.CalculateInpatientRiskScaleResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CalculateInpatientRiskScale)
}
func (h *Handler) PlaceInpatientCareDevice(ctx context.Context, req *mra.PlaceInpatientCareDeviceReq) (*mra.PlaceInpatientCareDeviceResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).PlaceInpatientCareDevice)
}
func (h *Handler) ReviewInpatientCareDevice(ctx context.Context, req *mra.ReviewInpatientCareDeviceReq) (*mra.ReviewInpatientCareDeviceResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ReviewInpatientCareDevice)
}
func (h *Handler) RemoveInpatientCareDevice(ctx context.Context, req *mra.RemoveInpatientCareDeviceReq) (*mra.RemoveInpatientCareDeviceResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).RemoveInpatientCareDevice)
}
func (h *Handler) ListInpatientCareDevices(ctx context.Context, req *mra.ListInpatientCareDevicesReq) (*mra.ListInpatientCareDevicesResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ListInpatientCareDevices)
}
func (h *Handler) TerminateInpatientStay(ctx context.Context, req *mra.TerminateInpatientStayReq) (*mra.TerminateInpatientStayResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).TerminateInpatientStay)
}
func (h *Handler) CreateInpatientCorrection(ctx context.Context, req *mra.CreateInpatientCorrectionReq) (*mra.CreateInpatientCorrectionResp, error) {
	return dispatchOperator(ctx, h.service, req, (*biz.Service).CreateInpatientCorrection)
}
func (h *Handler) CreateInpatientRescue(ctx context.Context, req *mra.CreateInpatientRescueReq) (*mra.CreateInpatientRescueResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CreateInpatientRescue)
}
func (h *Handler) AppendInpatientRescue(ctx context.Context, req *mra.AppendInpatientRescueReq) (*mra.AppendInpatientRescueResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).AppendInpatientRescue)
}
func (h *Handler) CompleteInpatientRescue(ctx context.Context, req *mra.CompleteInpatientRescueReq) (*mra.CompleteInpatientRescueResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CompleteInpatientRescue)
}
func (h *Handler) CreateInpatientCarePlan(ctx context.Context, req *mra.CreateInpatientCarePlanReq) (*mra.CreateInpatientCarePlanResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CreateInpatientCarePlan)
}
func (h *Handler) CompleteInpatientCarePlan(ctx context.Context, req *mra.CompleteInpatientCarePlanReq) (*mra.CompleteInpatientCarePlanResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CompleteInpatientCarePlan)
}
func (h *Handler) ListInpatientCarePlans(ctx context.Context, req *mra.ListInpatientCarePlansReq) (*mra.ListInpatientCarePlansResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ListInpatientCarePlans)
}
func (h *Handler) RecordInpatientEducation(ctx context.Context, req *mra.RecordInpatientEducationReq) (*mra.RecordInpatientEducationResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).RecordInpatientEducation)
}
func (h *Handler) ListInpatientEducation(ctx context.Context, req *mra.ListInpatientEducationReq) (*mra.ListInpatientEducationResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ListInpatientEducation)
}
func (h *Handler) CreateCareSource(ctx context.Context, req *mra.CreateCareSourceReq) (*mra.CreateCareSourceResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CreateCareSource)
}
func (h *Handler) UpdateCareSource(ctx context.Context, req *mra.UpdateCareSourceReq) (*mra.UpdateCareSourceResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).UpdateCareSource)
}
func (h *Handler) ListCareSources(ctx context.Context, req *mra.ListCareSourcesReq) (*mra.ListCareSourcesResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ListCareSources)
}
func (h *Handler) CreateCareTask(ctx context.Context, req *mra.CreateCareTaskReq) (*mra.CreateCareTaskResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CreateCareTask)
}
func (h *Handler) ConfirmCareTask(ctx context.Context, req *mra.ConfirmCareTaskReq) (*mra.ConfirmCareTaskResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ConfirmCareTask)
}
func (h *Handler) ListCareTasks(ctx context.Context, req *mra.ListCareTasksReq) (*mra.ListCareTasksResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ListCareTasks)
}
func (h *Handler) CreateDocumentTemplate(ctx context.Context, req *mra.CreateDocumentTemplateReq) (*mra.CreateDocumentTemplateResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CreateDocumentTemplate)
}
func (h *Handler) ListDocumentTemplates(ctx context.Context, req *mra.ListDocumentTemplatesReq) (*mra.ListDocumentTemplatesResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ListDocumentTemplates)
}
func (h *Handler) SetDocumentTemplatePublished(ctx context.Context, req *mra.SetDocumentTemplatePublishedReq) (*mra.SetDocumentTemplatePublishedResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).SetDocumentTemplatePublished)
}
func (h *Handler) RollbackDocumentTemplate(ctx context.Context, req *mra.RollbackDocumentTemplateReq) (*mra.RollbackDocumentTemplateResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).RollbackDocumentTemplate)
}
func (h *Handler) CreateDocumentDraft(ctx context.Context, req *mra.CreateDocumentDraftReq) (*mra.CreateDocumentDraftResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CreateDocumentDraft)
}
func (h *Handler) GetDocument(ctx context.Context, req *mra.GetDocumentReq) (*mra.GetDocumentResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).GetDocument)
}
func (h *Handler) ListDocuments(ctx context.Context, req *mra.ListDocumentsReq) (*mra.ListDocumentsResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ListDocuments)
}
func (h *Handler) UpdateDocumentVersion(ctx context.Context, req *mra.UpdateDocumentVersionReq) (*mra.UpdateDocumentVersionResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).UpdateDocumentVersion)
}
func (h *Handler) SubmitDocument(ctx context.Context, req *mra.SubmitDocumentReq) (*mra.SubmitDocumentResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).SubmitDocument)
}
func (h *Handler) SignDocument(ctx context.Context, req *mra.SignDocumentReq) (*mra.SignDocumentResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).SignDocument)
}
func (h *Handler) ReviseDocument(ctx context.Context, req *mra.ReviseDocumentReq) (*mra.ReviseDocumentResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ReviseDocument)
}
func (h *Handler) ListDocumentVersions(ctx context.Context, req *mra.ListDocumentVersionsReq) (*mra.ListDocumentVersionsResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ListDocumentVersions)
}
func (h *Handler) ListDocumentDeadlines(ctx context.Context, req *mra.ListDocumentDeadlinesReq) (*mra.ListDocumentDeadlinesResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ListDocumentDeadlines)
}
func (h *Handler) CreateDocumentGenerationTask(ctx context.Context, req *mra.CreateDocumentGenerationTaskReq) (*mra.CreateDocumentGenerationTaskResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CreateDocumentGenerationTask)
}
func (h *Handler) GetDocumentGenerationTask(ctx context.Context, req *mra.GetDocumentGenerationTaskReq) (*mra.GetDocumentGenerationTaskResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).GetDocumentGenerationTask)
}
func (h *Handler) CreateQualityRun(ctx context.Context, req *mra.CreateQualityRunReq) (*mra.CreateQualityRunResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CreateQualityRun)
}
func (h *Handler) GetQualityRun(ctx context.Context, req *mra.GetQualityRunReq) (*mra.GetQualityRunResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).GetQualityRun)
}
func (h *Handler) ListQualityDefects(ctx context.Context, req *mra.ListQualityDefectsReq) (*mra.ListQualityDefectsResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ListQualityDefects)
}
func (h *Handler) SubmitDefectRemediation(ctx context.Context, req *mra.SubmitDefectRemediationReq) (*mra.SubmitDefectRemediationResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).SubmitDefectRemediation)
}
func (h *Handler) AdjudicateQualityDefect(ctx context.Context, req *mra.AdjudicateQualityDefectReq) (*mra.AdjudicateQualityDefectResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).AdjudicateQualityDefect)
}
func (h *Handler) GetHomepage(ctx context.Context, req *mra.GetHomepageReq) (*mra.GetHomepageResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).GetHomepage)
}
func (h *Handler) RefreshHomepage(ctx context.Context, req *mra.RefreshHomepageReq) (*mra.RefreshHomepageResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).RefreshHomepage)
}
func (h *Handler) UpdateHomepage(ctx context.Context, req *mra.UpdateHomepageReq) (*mra.UpdateHomepageResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).UpdateHomepage)
}
func (h *Handler) ConfirmHomepage(ctx context.Context, req *mra.ConfirmHomepageReq) (*mra.ConfirmHomepageResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ConfirmHomepage)
}
func (h *Handler) ImportStandardPackage(ctx context.Context, req *mra.ImportStandardPackageReq) (*mra.ImportStandardPackageResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ImportStandardPackage)
}
func (h *Handler) ListStandardPackages(ctx context.Context, req *mra.ListStandardPackagesReq) (*mra.ListStandardPackagesResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ListStandardPackages)
}
func (h *Handler) SuggestIcdMappings(ctx context.Context, req *mra.SuggestIcdMappingsReq) (*mra.SuggestIcdMappingsResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).SuggestIcdMappings)
}
func (h *Handler) ConfirmIcdMapping(ctx context.Context, req *mra.ConfirmIcdMappingReq) (*mra.ConfirmIcdMappingResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ConfirmIcdMapping)
}
func (h *Handler) CreateArchive(ctx context.Context, req *mra.CreateArchiveReq) (*mra.CreateArchiveResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CreateArchive)
}
func (h *Handler) GetArchive(ctx context.Context, req *mra.GetArchiveReq) (*mra.GetArchiveResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).GetArchive)
}
func (h *Handler) SearchArchives(ctx context.Context, req *mra.SearchArchivesReq) (*mra.SearchArchivesResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).SearchArchives)
}
func (h *Handler) CreateExportTask(ctx context.Context, req *mra.CreateExportTaskReq) (*mra.CreateExportTaskResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CreateExportTask)
}
func (h *Handler) GetExportTask(ctx context.Context, req *mra.GetExportTaskReq) (*mra.GetExportTaskResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).GetExportTask)
}
func (h *Handler) GetExportContent(ctx context.Context, req *mra.GetExportContentReq) (*mra.GetExportContentResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).GetExportContent)
}
func (h *Handler) GetStatistics(ctx context.Context, req *mra.GetStatisticsReq) (*mra.GetStatisticsResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).GetStatistics)
}
func (h *Handler) GetStatisticsCsv(ctx context.Context, req *mra.GetStatisticsReq) (*mra.GetStatisticsCsvResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).GetStatisticsCsv)
}
func (h *Handler) UpsertDoctorWardAssignment(ctx context.Context, req *mra.UpsertDoctorWardAssignmentReq) (*mra.UpsertDoctorWardAssignmentResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).UpsertDoctorWardAssignment)
}
func (h *Handler) UpsertDoctorPatientGrant(ctx context.Context, req *mra.UpsertDoctorPatientGrantReq) (*mra.UpsertDoctorPatientGrantResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).UpsertDoctorPatientGrant)
}
func (h *Handler) RebuildArchiveSearchIndex(ctx context.Context, req *mra.RebuildArchiveSearchIndexReq) (*mra.RebuildArchiveSearchIndexResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).RebuildArchiveSearchIndex)
}
func (h *Handler) SuggestTerminology(ctx context.Context, req *mra.SuggestTerminologyReq) (*mra.SuggestTerminologyResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).SuggestTerminology)
}

func (h *Handler) ListPatientArchives(
	ctx context.Context, req *mra.ListPatientArchivesReq,
) (*mra.ListPatientArchivesResp, error) {
	patientID := metaValue(ctx, "x-patient-id")
	if patientID == "" || isNil(req) {
		return &mra.ListPatientArchivesResp{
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
		resp = &mra.ListPatientArchivesResp{}
	}
	resp.Base = errno.ToBaseResp(err)
	return resp, nil
}

func (h *Handler) CreateDualControlApproval(
	ctx context.Context, req *mra.CreateDualControlApprovalReq,
) (*mra.CreateDualControlApprovalResp, error) {
	return dispatchOperator(ctx, h.service, req,
		(*biz.Service).CreateDualControlApproval)
}

func (h *Handler) DecideDualControlApproval(
	ctx context.Context, req *mra.DecideDualControlApprovalReq,
) (*mra.DecideDualControlApprovalResp, error) {
	return dispatchOperator(ctx, h.service, req,
		(*biz.Service).DecideDualControlApproval)
}

func (h *Handler) VerifyDualControlApproval(
	ctx context.Context, req *mra.VerifyDualControlApprovalReq,
) (*mra.VerifyDualControlApprovalResp, error) {
	return dispatchOperator(ctx, h.service, req,
		(*biz.Service).VerifyDualControlApproval)
}

func (h *Handler) MarkDualControlApprovalApplied(
	ctx context.Context, req *mra.MarkDualControlApprovalAppliedReq,
) (*mra.MarkDualControlApprovalAppliedResp, error) {
	return dispatchOperator(ctx, h.service, req,
		(*biz.Service).MarkDualControlApprovalApplied)
}

func (h *Handler) CreateInpatientChargeAdjustment(
	ctx context.Context, req *mra.CreateInpatientChargeAdjustmentReq,
) (*mra.CreateInpatientChargeAdjustmentResp, error) {
	return dispatchOperator(ctx, h.service, req,
		(*biz.Service).CreateInpatientChargeAdjustment)
}
