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
