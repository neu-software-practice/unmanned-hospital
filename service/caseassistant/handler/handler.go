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

func isNil(value any) bool {
	if value == nil {
		return true
	}
	v := reflect.ValueOf(value)
	return v.Kind() == reflect.Pointer && v.IsNil()
}

func newResponse[P baseResponse]() P {
	var zero P
	switch any(zero).(type) {
	case *ca.CreateCaseResp:
		return any(&ca.CreateCaseResp{}).(P)
	case *ca.GetCaseResp:
		return any(&ca.GetCaseResp{}).(P)
	case *ca.ListCasesResp:
		return any(&ca.ListCasesResp{}).(P)
	case *ca.UpdateCaseResp:
		return any(&ca.UpdateCaseResp{}).(P)
	case *ca.CreateImportCandidateResp:
		return any(&ca.CreateImportCandidateResp{}).(P)
	case *ca.GetImportCandidateResp:
		return any(&ca.GetImportCandidateResp{}).(P)
	case *ca.AcceptImportCandidateResp:
		return any(&ca.AcceptImportCandidateResp{}).(P)
	case *ca.DiscardImportCandidateResp:
		return any(&ca.DiscardImportCandidateResp{}).(P)
	case *ca.CreateWardResp:
		return any(&ca.CreateWardResp{}).(P)
	case *ca.ListWardsResp:
		return any(&ca.ListWardsResp{}).(P)
	case *ca.CreateBedResp:
		return any(&ca.CreateBedResp{}).(P)
	case *ca.ListBedsResp:
		return any(&ca.ListBedsResp{}).(P)
	case *ca.UpdateBedStatusResp:
		return any(&ca.UpdateBedStatusResp{}).(P)
	case *ca.AdmitPatientResp:
		return any(&ca.AdmitPatientResp{}).(P)
	case *ca.GetEncounterResp:
		return any(&ca.GetEncounterResp{}).(P)
	case *ca.ListEncountersResp:
		return any(&ca.ListEncountersResp{}).(P)
	case *ca.UpdateEncounterResp:
		return any(&ca.UpdateEncounterResp{}).(P)
	case *ca.TransferBedResp:
		return any(&ca.TransferBedResp{}).(P)
	case *ca.DischargeEncounterResp:
		return any(&ca.DischargeEncounterResp{}).(P)
	case *ca.ListEncounterEventsResp:
		return any(&ca.ListEncounterEventsResp{}).(P)
	case *ca.CreateCareSourceResp:
		return any(&ca.CreateCareSourceResp{}).(P)
	case *ca.UpdateCareSourceResp:
		return any(&ca.UpdateCareSourceResp{}).(P)
	case *ca.ListCareSourcesResp:
		return any(&ca.ListCareSourcesResp{}).(P)
	case *ca.CreateCareTaskResp:
		return any(&ca.CreateCareTaskResp{}).(P)
	case *ca.ConfirmCareTaskResp:
		return any(&ca.ConfirmCareTaskResp{}).(P)
	case *ca.ListCareTasksResp:
		return any(&ca.ListCareTasksResp{}).(P)
	default:
		panic("unsupported caseassistant response type")
	}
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
func (h *Handler) CreateWard(ctx context.Context, req *ca.CreateWardReq) (*ca.CreateWardResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).CreateWard)
}
func (h *Handler) ListWards(ctx context.Context, req *ca.ListWardsReq) (*ca.ListWardsResp, error) {
	return dispatch(ctx, h.service, req, (*biz.Service).ListWards)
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
