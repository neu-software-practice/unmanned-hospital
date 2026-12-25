package biz

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	ca "github.com/neu-software-practice/unmanned-hospital/kitex_gen/caseassistant"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/record"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/pkg/idgen"
	"github.com/neu-software-practice/unmanned-hospital/service/caseassistant/engine"
)

const stateImportFailed = "IMPORT_FAILED"

type ImportSource interface {
	GetInpatientCaseImportSource(
		context.Context, *record.GetInpatientCaseImportSourceReq,
	) (*record.GetInpatientCaseImportSourceResp, error)
}

type DrugCatalog interface {
	QueryDrugSpecs(
		context.Context, *pharmacy.QueryDrugSpecsReq,
	) (*pharmacy.QueryDrugSpecsResp, error)
	DispenseDrugs(
		context.Context, *pharmacy.DispenseDrugsReq,
	) (*pharmacy.DispenseDrugsResp, error)
}

type CaseStore interface {
	CreateCase(
		context.Context, *ca.InpatientCaseDTO, string, string, string,
	) (*ca.InpatientCaseDTO, error)
	GetCase(context.Context, string) (*ca.InpatientCaseDTO, error)
	GetCaseByPatient(context.Context, string) (*ca.InpatientCaseDTO, error)
	ListCases(context.Context, string, int32, int32) ([]*ca.InpatientCaseDTO, error)
	UpdateCase(
		context.Context,
		string,
		int64,
		*ca.CaseProfile,
		map[string]string,
		[]string,
		string,
		string,
		string,
	) (*ca.InpatientCaseDTO, error)
	SaveImportCandidate(
		context.Context, *ca.ImportCandidateDTO, string, string,
	) (*ca.ImportCandidateDTO, error)
	GetImportCandidate(context.Context, string) (*ca.ImportCandidateDTO, error)
	DiscardImportCandidate(context.Context, string, string, string, string) error
	AcceptImportCandidate(
		context.Context,
		string,
		string,
		int64,
		*ca.CaseProfile,
		map[string]string,
		[]string,
		string,
		string,
		string,
	) (*ca.InpatientCaseDTO, error)
}

type FacilityStore interface {
	CreateWard(context.Context, *ca.WardDTO, string, string) (*ca.WardDTO, error)
	ListWards(context.Context, bool, int32, int32) ([]*ca.WardDTO, error)
	CreateBed(context.Context, *ca.BedDTO, string, string) (*ca.BedDTO, error)
	GetBed(context.Context, string) (*ca.BedDTO, error)
	ListBeds(context.Context, string, string, int32, int32) ([]*ca.BedDTO, error)
	UpdateBedStatus(
		context.Context, string, string, int64, string, string, string,
	) (*ca.BedDTO, error)
}

type EncounterStore interface {
	AdmitPatient(
		context.Context, *ca.EncounterDTO, string, string, string,
	) (*ca.EncounterDTO, error)
	GetEncounter(context.Context, string) (*ca.EncounterDTO, error)
	ListEncounters(
		context.Context, string, string, string, int32, int32,
	) ([]*ca.EncounterDTO, error)
	UpdateEncounter(
		context.Context,
		string,
		int64,
		string,
		string,
		string,
		string,
		string,
		string,
		string,
		string,
	) (*ca.EncounterDTO, error)
	TransferBed(
		context.Context, string, string, string, int64, string, string,
	) (*ca.EncounterDTO, error)
	DischargeEncounter(
		context.Context, string, string, int64, int64, string, string,
	) (*ca.EncounterDTO, error)
	ListEncounterEvents(
		context.Context, string, string, int32, int32,
	) ([]*ca.EncounterEventDTO, error)
}

type InpatientStore interface {
	CreatePreAdmission(
		context.Context,
		*ca.PreAdmissionDTO,
		string,
		int64,
		string,
		string,
		string,
	) (*ca.PreAdmissionDTO, error)
	GetPreAdmission(context.Context, string) (*ca.PreAdmissionDTO, error)
	ListPreAdmissions(
		context.Context, string, string, string, int32, int32,
	) ([]*ca.PreAdmissionDTO, error)
	ReservePreAdmissionBed(
		context.Context, string, string, int64, int64, string, string, string,
	) (*ca.PreAdmissionDTO, error)
	CancelPreAdmission(
		context.Context, string, int64, string, string, string,
	) (*ca.PreAdmissionDTO, error)
	AdmitPreAdmission(
		context.Context, *ca.EncounterDTO, string, int64, string, string, string,
	) (*ca.EncounterDTO, *ca.PreAdmissionDTO, error)
	ListBedWaitlist(
		context.Context, string, string, int32, int32,
	) ([]*ca.BedWaitlistDTO, error)
	ListBedCleaningTasks(
		context.Context, string, string, int32, int32,
	) ([]*ca.BedCleaningTaskDTO, error)
	GetBedCleaningTask(context.Context, string) (*ca.BedCleaningTaskDTO, error)
	CompleteBedCleaning(
		context.Context, string, int64, string, string, string,
	) (*ca.BedCleaningTaskDTO, *ca.BedDTO, error)
	ListBedOccupancyHistory(
		context.Context, string, string, int32, int32,
	) ([]*ca.BedOccupancyDTO, error)
	ExpireBedReservationsOnce(context.Context) (bool, error)
}

type CareStore interface {
	CreateCareSource(
		context.Context, *ca.CareSourceDTO, string, string,
	) (*ca.CareSourceDTO, error)
	UpdateCareSource(
		context.Context, string, string, []string, bool, string, string, string,
	) (*ca.CareSourceDTO, error)
	ListCareSources(
		context.Context, string, bool, int32, int32,
	) ([]*ca.CareSourceDTO, error)
	CreateCareTask(
		context.Context, *ca.CareTaskDTO, string, string,
	) (*ca.CareTaskDTO, error)
	ConfirmCareTask(context.Context, string, string, string) (*ca.CareTaskDTO, error)
	ListCareTasks(
		context.Context, string, string, string, int32, int32,
	) ([]*ca.CareTaskDTO, error)
}

type DocumentStore interface {
	CreateDocumentTemplate(
		context.Context, *ca.DocumentTemplateDTO, string, string,
	) (*ca.DocumentTemplateDTO, error)
	ListDocumentTemplates(
		context.Context, string, int32, int32,
	) ([]*ca.DocumentTemplateDTO, error)
	SetDocumentTemplatePublished(
		context.Context, string, bool, string, string, string,
	) (*ca.DocumentTemplateDTO, error)
	RollbackDocumentTemplate(
		context.Context, string, int32, string, string, string,
	) (*ca.DocumentTemplateDTO, error)
	CreateDocument(
		context.Context, string, string, string, string, string, string, int64,
	) (*ca.DocumentDTO, error)
	GetDocument(context.Context, string) (*ca.DocumentDTO, error)
	ListDocuments(
		context.Context, string, string, string, int32, int32,
	) ([]*ca.DocumentDTO, error)
	TemplateForDocument(context.Context, string) (*ca.DocumentTemplateDTO, error)
	UpdateDocumentVersion(
		context.Context,
		string,
		int64,
		map[string]string,
		string,
		string,
		string,
		string,
	) (*ca.DocumentDTO, error)
	SubmitDocument(
		context.Context, string, int64, string, string, string,
	) (*ca.DocumentDTO, error)
	SignDocument(
		context.Context, string, int64, string, string, string, string, int64,
	) (*ca.DocumentDTO, error)
	ReviseDocument(
		context.Context, string, int64, string, string, string,
	) (*ca.DocumentDTO, error)
	ListDocumentVersions(
		context.Context, string, int32, int32,
	) ([]*ca.DocumentVersionDTO, error)
	ListDocumentDeadlines(
		context.Context, string, string, int32, int32,
	) ([]*ca.DocumentDeadlineDTO, error)
	CreateGenerationTask(
		context.Context, *ca.DocumentGenerationTaskDTO, string, string,
	) (*ca.DocumentGenerationTaskDTO, error)
	GetGenerationTask(context.Context, string) (*ca.DocumentGenerationTaskDTO, error)
	ClaimGenerationTask(context.Context) (
		*ca.DocumentGenerationTaskDTO, *engine.GenerationInput, error,
	)
	CompleteGenerationTask(
		context.Context, string, int32, engine.DraftResult,
	) (*ca.DocumentGenerationTaskDTO, error)
	FailGenerationTask(
		context.Context, string, int32, string, string,
	) (*ca.DocumentGenerationTaskDTO, error)
}

type DocumentGenerator interface {
	GenerateDraft(context.Context, engine.GenerationInput) (engine.DraftResult, error)
}

type QualityAnalyzer interface {
	AnalyzeQuality(context.Context, engine.QualityInput) (engine.QualityAIResult, error)
}

type QualityStore interface {
	CreateQualityRun(
		context.Context, string, string, string, string, string,
	) (*ca.QualityRunDTO, error)
	GetQualityRun(context.Context, string, string) (*ca.QualityRunDTO, error)
	ListQualityDefects(
		context.Context, string, string, string, string, int32, int32,
	) ([]*ca.QualityDefectDTO, error)
	SubmitDefectRemediation(
		context.Context, string, string, string, string, string,
	) (*ca.QualityDefectDTO, error)
	AdjudicateQualityDefect(
		context.Context, string, string, string, int64, string, string,
	) (*ca.QualityDefectDTO, error)
	ClaimQualityAITask(context.Context) (string, *engine.QualityInput, error)
	CompleteQualityAITask(
		context.Context, string, int32, engine.QualityAIResult,
	) (*ca.QualityRunDTO, error)
	FailQualityAITask(context.Context, string, int32, string, string) (*ca.QualityRunDTO, error)
}

type StandardsStore interface {
	GetHomepage(context.Context, string, string) (*ca.HomepageDTO, error)
	RefreshHomepage(
		context.Context, string, string, string, string, string,
	) (*ca.HomepageDTO, error)
	UpdateHomepage(
		context.Context, *ca.HomepageDTO, int32, []string, string, string, string,
	) (*ca.HomepageDTO, error)
	ConfirmHomepage(
		context.Context, string, int32, string, []string, string, string, string,
	) (*ca.HomepageDTO, error)
	ImportStandardPackage(
		context.Context, *ca.StandardPackageDTO, string, string, string,
	) (*ca.StandardPackageDTO, error)
	ListStandardPackages(
		context.Context, string, bool, int32, int32,
	) ([]*ca.StandardPackageDTO, error)
	SuggestTerminology(context.Context, string, string, int32) ([]*ca.CatalogTermDTO, error)
	SuggestIcdMappings(
		context.Context, string, string, string, string, string, string,
	) ([]*ca.IcdSuggestionDTO, error)
	ConfirmIcdMapping(
		context.Context, string, string, string, string, string, string,
	) (*ca.IcdSuggestionDTO, error)
}

type ArchiveStore interface {
	CreateArchive(
		context.Context, string, string, string, string, string,
	) (*ca.ArchiveDTO, error)
	GetArchive(context.Context, string, string) (*ca.ArchiveDTO, error)
	SearchArchives(
		context.Context, string, string, string, string, int64, int64, int32, int32,
	) ([]*ca.ArchiveSearchResultDTO, error)
	CreateExportTask(
		context.Context, string, string, string, string, string,
	) (*ca.ExportTaskDTO, error)
	GetExportTask(context.Context, string, string) (*ca.ExportTaskDTO, error)
	GetExportContent(context.Context, string, string) (string, string, string, []byte, error)
	ProcessOneExport(context.Context) (bool, error)
	GetStatistics(context.Context, int64, int64, string) ([]*ca.StatisticRowDTO, error)
	ListPatientArchives(context.Context, string, int32, int32) ([]*ca.ArchiveDTO, error)
	RebuildArchiveSearchIndex(context.Context, string, string) (int32, error)
}

type AccessStore interface {
	RequireWardAccess(context.Context, string, string) error
	RequirePatientAccess(context.Context, string, string) error
	RequireCaseAccess(context.Context, string, string) error
	RequireEncounterAccess(context.Context, string, string) error
	RequireDocumentAccess(context.Context, string, string) error
	RequireCareTaskAccess(context.Context, string, string) error
	UpsertDoctorWardAssignment(
		context.Context, string, string, string, bool, int64, int64, string, string, string,
	) (*ca.DoctorWardAssignmentDTO, error)
	UpsertDoctorPatientGrant(
		context.Context, string, string, bool, int64, string, string, string,
	) error
	AuditAccess(context.Context, string, string, string, string, string) error
}

type Dependencies struct {
	Cases              CaseStore
	Facilities         FacilityStore
	Encounters         EncounterStore
	Inpatient          InpatientStore
	Organization       OrganizationStore
	Clinical           ClinicalWorkflowStore
	ObservationBatches ObservationBatchStore
	ScaleRules         ScaleRuleStore
	MDTs               MDTStore
	TransfusionProcess TransfusionProcessStore
	DemoAdapter        DemoAdapterStore
	Results            ClinicalResultStore
	InpatientBilling   InpatientBilling
	PatientMerges      PatientMergeStore
	ComplianceQueries  ComplianceQueryStore
	RecordBatches      InpatientRecordBatchStore
	OrderTaskPlanner   OrderTaskPlannerStore
	Consumables        ConsumableStore
	Outbox             OutboxStore
	Publisher          OutboxPublisher
	Workload           WorkloadStore
	Safety             SafetyIncidentStore
	Notifications      NotificationStore
	Consultations      ConsultationStore
	CareDevices        CareDeviceStore
	TerminalStays      TerminalStayStore
	Corrections        CorrectionStore
	Rescues            RescueStore
	CarePlans          CarePlanStore
	Care               CareStore
	Documents          DocumentStore
	Generator          DocumentGenerator
	Quality            QualityStore
	QualityAI          QualityAnalyzer
	Standards          StandardsStore
	Archives           ArchiveStore
	Access             AccessStore
	ImportSource       ImportSource
	DrugCatalog        DrugCatalog
	DualControl        DualControlStore
	AutomaticBilling   AutomaticBillingStore
}

type Service struct {
	cases              CaseStore
	facilities         FacilityStore
	encounters         EncounterStore
	inpatient          InpatientStore
	organization       OrganizationStore
	clinical           ClinicalWorkflowStore
	observationBatches ObservationBatchStore
	scaleRules         ScaleRuleStore
	mdts               MDTStore
	transfusionProcess TransfusionProcessStore
	demoAdapter        DemoAdapterStore
	results            ClinicalResultStore
	inpatientBilling   InpatientBilling
	patientMerges      PatientMergeStore
	complianceQueries  ComplianceQueryStore
	recordBatches      InpatientRecordBatchStore
	orderTaskPlanner   OrderTaskPlannerStore
	consumables        ConsumableStore
	outbox             OutboxStore
	publisher          OutboxPublisher
	workload           WorkloadStore
	safety             SafetyIncidentStore
	notifications      NotificationStore
	consultations      ConsultationStore
	careDevices        CareDeviceStore
	terminalStays      TerminalStayStore
	corrections        CorrectionStore
	rescues            RescueStore
	carePlans          CarePlanStore
	care               CareStore
	documents          DocumentStore
	generator          DocumentGenerator
	quality            QualityStore
	qualityAI          QualityAnalyzer
	standards          StandardsStore
	archives           ArchiveStore
	access             AccessStore
	importSource       ImportSource
	drugCatalog        DrugCatalog
	dualControl        DualControlStore
	automaticBilling   AutomaticBillingStore
	now                func() time.Time
	id                 func(string) string
}

func NewService(deps Dependencies) *Service {
	return &Service{
		cases:              deps.Cases,
		facilities:         deps.Facilities,
		encounters:         deps.Encounters,
		inpatient:          deps.Inpatient,
		organization:       deps.Organization,
		clinical:           deps.Clinical,
		observationBatches: deps.ObservationBatches,
		scaleRules:         deps.ScaleRules,
		mdts:               deps.MDTs,
		transfusionProcess: deps.TransfusionProcess,
		demoAdapter:        deps.DemoAdapter,
		results:            deps.Results,
		inpatientBilling:   deps.InpatientBilling,
		patientMerges:      deps.PatientMerges,
		complianceQueries:  deps.ComplianceQueries,
		recordBatches:      deps.RecordBatches,
		orderTaskPlanner:   deps.OrderTaskPlanner,
		consumables:        deps.Consumables,
		outbox:             deps.Outbox,
		publisher:          deps.Publisher,
		workload:           deps.Workload,
		safety:             deps.Safety,
		notifications:      deps.Notifications,
		consultations:      deps.Consultations,
		careDevices:        deps.CareDevices,
		terminalStays:      deps.TerminalStays,
		corrections:        deps.Corrections,
		rescues:            deps.Rescues,
		carePlans:          deps.CarePlans,
		care:               deps.Care,
		documents:          deps.Documents,
		generator:          deps.Generator,
		quality:            deps.Quality,
		qualityAI:          deps.QualityAI,
		standards:          deps.Standards,
		archives:           deps.Archives,
		access:             deps.Access,
		importSource:       deps.ImportSource,
		drugCatalog:        deps.DrugCatalog,
		dualControl:        deps.DualControl,
		automaticBilling:   deps.AutomaticBilling,
		now:                time.Now,
		id:                 func(prefix string) string { return prefix + idgenNewText() },
	}
}

func idgenNewText() string {
	return strings.TrimPrefix(idgen.NewImportCandidateID(), "IMP_")
}

func (s *Service) CreateCase(
	ctx context.Context, req *ca.CreateCaseReq,
) (*ca.CreateCaseResp, error) {
	if req == nil ||
		!validText(req.PatientId, 64) ||
		!validText(req.DoctorId, 64) ||
		!validText(req.RequestId, 128) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid create case request")
	}
	if err := s.requirePatientAccess(ctx, req.DoctorId, req.PatientId); err != nil {
		return nil, err
	}
	profile := normalizeProfile(req.Profile, req.PatientId)
	if err := validateCaseProfile(profile); err != nil {
		return nil, err
	}
	states, err := normalizeManualStates(profile, req.FieldStates)
	if err != nil {
		return nil, err
	}
	now := s.now().UnixMilli()
	item := &ca.InpatientCaseDTO{
		CaseNo:      s.id("CASE_"),
		PatientId:   profile.PatientId,
		Profile:     profile,
		FieldStates: states,
		Version:     1,
		CreatedAtMs: now,
		UpdatedAtMs: now,
	}
	created, err := s.cases.CreateCase(
		ctx, item, req.DoctorId, strings.TrimSpace(req.Reason), req.RequestId,
	)
	if err != nil {
		return nil, err
	}
	return &ca.CreateCaseResp{Base: errno.OkBaseResp(), InpatientCase: created}, nil
}

func (s *Service) GetCase(
	ctx context.Context, req *ca.GetCaseReq,
) (*ca.GetCaseResp, error) {
	if req == nil || !validText(req.CaseNo, 64) || !validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam
	}
	if err := s.requireCaseAccess(ctx, req.DoctorId, req.CaseNo); err != nil {
		return nil, err
	}
	item, err := s.cases.GetCase(ctx, req.CaseNo)
	if err != nil {
		return nil, err
	}
	if err := s.auditRead(ctx, req.DoctorId, "CASE_READ", "inpatient_case", req.CaseNo); err != nil {
		return nil, err
	}
	return &ca.GetCaseResp{Base: errno.OkBaseResp(), InpatientCase: item}, nil
}

func (s *Service) ListCases(
	ctx context.Context, req *ca.ListCasesReq,
) (*ca.ListCasesResp, error) {
	if req == nil || !validText(req.DoctorId, 64) || req.Offset < 0 {
		return nil, errno.ErrInvalidParam
	}
	if req.PatientId != "" && !validText(req.PatientId, 64) {
		return nil, errno.ErrInvalidParam
	}
	limit := normalizedLimit(req.Limit)
	items, err := s.cases.ListCases(ctx, req.PatientId, limit, req.Offset)
	if err != nil {
		return nil, err
	}
	visible := make([]*ca.InpatientCaseDTO, 0, len(items))
	for _, item := range items {
		if err := s.requireCaseAccess(ctx, req.DoctorId, item.CaseNo); err == nil {
			visible = append(visible, item)
		}
	}
	items = visible
	if err := s.auditRead(ctx, req.DoctorId, "CASE_LIST", "inpatient_case", "list"); err != nil {
		return nil, err
	}
	return &ca.ListCasesResp{Base: errno.OkBaseResp(), Cases: items}, nil
}

func (s *Service) UpdateCase(
	ctx context.Context, req *ca.UpdateCaseReq,
) (*ca.UpdateCaseResp, error) {
	if req == nil ||
		!validText(req.CaseNo, 64) ||
		req.ExpectedVersion <= 0 ||
		!validText(req.Reason, 500) ||
		!validText(req.RequestId, 128) ||
		!validText(req.DoctorId, 64) ||
		len(req.ChangedFields) == 0 {
		return nil, errno.ErrInvalidParam.WithMsg("invalid update case request")
	}
	if err := s.requireCaseAccess(ctx, req.DoctorId, req.CaseNo); err != nil {
		return nil, err
	}
	current, err := s.cases.GetCase(ctx, req.CaseNo)
	if err != nil {
		return nil, err
	}
	requestedProfile := req.Profile
	if requestedProfile == nil {
		requestedProfile = &ca.CaseProfile{}
	}
	requestedProfile = normalizeProfile(requestedProfile, current.PatientId)
	states, changed, err := selectManualFields(
		current.FieldStates, requestedProfile, req.FieldStates, req.ChangedFields,
	)
	if err != nil {
		return nil, err
	}
	next := cloneProfile(current.Profile)
	next.PatientId = current.PatientId
	for _, field := range changed {
		state := states[field]
		if state == stateNotProvided {
			clearProfileField(next, field)
			continue
		}
		if !setProfileField(next, field, requestedProfile, state) {
			return nil, errno.ErrInvalidParam.WithMsg("unsupported case field")
		}
	}
	if err := validateCaseProfile(next); err != nil {
		return nil, err
	}
	updated, err := s.cases.UpdateCase(
		ctx,
		current.CaseNo,
		req.ExpectedVersion,
		next,
		states,
		changed,
		req.DoctorId,
		strings.TrimSpace(req.Reason),
		req.RequestId,
	)
	if err != nil {
		return nil, err
	}
	return &ca.UpdateCaseResp{Base: errno.OkBaseResp(), InpatientCase: updated}, nil
}

func (s *Service) CreateImportCandidate(
	ctx context.Context, req *ca.CreateImportCandidateReq,
) (*ca.CreateImportCandidateResp, error) {
	if req == nil ||
		!validText(req.PatientId, 64) ||
		!validText(req.RequestId, 128) ||
		!validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid import request")
	}
	current, currentErr := s.cases.GetCaseByPatient(ctx, req.PatientId)
	if currentErr != nil && !errors.Is(currentErr, errno.ErrNotFound) {
		return nil, currentErr
	}
	if errors.Is(currentErr, errno.ErrNotFound) {
		current = nil
	}
	if current == nil {
		if err := s.requirePatientAccess(ctx, req.DoctorId, req.PatientId); err != nil {
			return nil, err
		}
	} else if err := s.requireCaseAccess(ctx, req.DoctorId, current.CaseNo); err != nil {
		return nil, err
	}

	now := s.now().UnixMilli()
	candidate := &ca.ImportCandidateDTO{
		CandidateId:   s.id("IMP_"),
		PatientId:     req.PatientId,
		Status:        "IMPORT_FAILED",
		FetchedAtMs:   now,
		Profile:       &ca.CaseProfile{PatientId: req.PatientId},
		FieldStates:   failedImportStates(),
		CurrentValues: map[string]string{},
		DiffFields:    map[string]string{},
		CreatedAtMs:   now,
	}
	if current != nil {
		candidate.CaseNo = current.CaseNo
		candidate.Profile = cloneProfile(current.Profile)
		candidate.FieldStates = cloneStates(current.FieldStates)
	}

	resp, importErr := s.fetchImportSource(ctx, req.PatientId)
	if importErr == nil && resp != nil &&
		resp.Base != nil && resp.Base.Code == 0 &&
		validText(resp.SourceSnapshotId, 128) {
		profile, states := profileFromImportSource(resp, req.PatientId)
		candidate.SourceSnapshotId = resp.SourceSnapshotId
		candidate.SourceVersion = resp.SourceVersion
		candidate.FetchedAtMs = resp.FetchedAtMs
		if candidate.FetchedAtMs <= 0 {
			candidate.FetchedAtMs = now
		}
		candidate.Profile = profile
		candidate.FieldStates = states
		candidate.PastVisits = pastVisitsFromImportSource(
			resp, resp.SourceSnapshotId, resp.SourceVersion,
		)
		var currentProfile *ca.CaseProfile
		if current != nil {
			currentProfile = current.Profile
		}
		diff, values := diffProfileFields(currentProfile, profile, states)
		candidate.DiffFields = make(map[string]string, len(diff))
		for _, field := range diff {
			candidate.DiffFields[field] = values[field]
			candidate.CurrentValues[field] = encodeProfileField(currentProfile, field)
		}
		candidate.Status = "PENDING"
		if len(diff) == 0 {
			candidate.Status = "NO_CHANGES"
		}
	}
	saved, err := s.cases.SaveImportCandidate(ctx, candidate, req.DoctorId, req.RequestId)
	if err != nil {
		return nil, err
	}
	return &ca.CreateImportCandidateResp{
		Base:      errno.OkBaseResp(),
		Candidate: saved,
	}, nil
}

func pastVisitsFromImportSource(
	resp *record.GetInpatientCaseImportSourceResp,
	sourceSnapshotID, sourceVersion string,
) []*ca.CasePastVisitDTO {
	if resp == nil || len(resp.PastVisits) == 0 {
		return []*ca.CasePastVisitDTO{}
	}
	result := make([]*ca.CasePastVisitDTO, 0, len(resp.PastVisits))
	for _, visit := range resp.PastVisits {
		if visit == nil || strings.TrimSpace(visit.SessionId) == "" {
			continue
		}
		result = append(result, &ca.CasePastVisitDTO{
			PastVisitId:      "PV_" + idgenNewText(),
			SessionId:        strings.TrimSpace(visit.SessionId),
			ConsultMode:      strings.TrimSpace(visit.ConsultMode),
			DoctorName:       strings.TrimSpace(visit.DoctorName),
			ChiefComplaint:   strings.TrimSpace(visit.ChiefComplaint),
			Diagnosis:        strings.TrimSpace(visit.Diagnosis),
			Advice:           strings.TrimSpace(visit.Advice),
			CreatedAtMs:      visit.CreatedAtMs,
			SourceSnapshotId: sourceSnapshotID,
			SourceVersion:    sourceVersion,
		})
	}
	return result
}

func (s *Service) GetImportCandidate(
	ctx context.Context, req *ca.GetImportCandidateReq,
) (*ca.GetImportCandidateResp, error) {
	if req == nil || !validText(req.CandidateId, 64) || !validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam
	}
	item, err := s.cases.GetImportCandidate(ctx, req.CandidateId)
	if err != nil {
		return nil, err
	}
	if item.CaseNo != "" {
		if err := s.requireCaseAccess(ctx, req.DoctorId, item.CaseNo); err != nil {
			return nil, err
		}
	} else if err := s.requirePatientAccess(ctx, req.DoctorId, item.PatientId); err != nil {
		return nil, err
	}
	if err := s.auditRead(ctx, req.DoctorId, "CASE_IMPORT_READ", "import_candidate", req.CandidateId); err != nil {
		return nil, err
	}
	return &ca.GetImportCandidateResp{
		Base:      errno.OkBaseResp(),
		Candidate: item,
	}, nil
}

func (s *Service) AcceptImportCandidate(
	ctx context.Context, req *ca.AcceptImportCandidateReq,
) (*ca.AcceptImportCandidateResp, error) {
	if req == nil ||
		!validText(req.CandidateId, 64) ||
		len(req.SelectedFields) == 0 ||
		!validText(req.Reason, 500) ||
		!validText(req.RequestId, 128) ||
		!validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid import acceptance")
	}
	candidate, err := s.cases.GetImportCandidate(ctx, req.CandidateId)
	if err != nil {
		return nil, err
	}
	if candidate.CaseNo != "" {
		if err := s.requireCaseAccess(ctx, req.DoctorId, candidate.CaseNo); err != nil {
			return nil, err
		}
	} else if err := s.requirePatientAccess(ctx, req.DoctorId, candidate.PatientId); err != nil {
		return nil, err
	}
	caseNo := strings.TrimSpace(req.CaseNo)
	if caseNo != "" && candidate.CaseNo != "" && caseNo != candidate.CaseNo {
		return nil, errno.ErrInvalidParam.WithMsg("candidate belongs to another case")
	}
	if candidate.Status == "ACCEPTED" && candidate.CaseNo != "" {
		accepted, getErr := s.cases.GetCase(ctx, candidate.CaseNo)
		if getErr != nil {
			return nil, getErr
		}
		return &ca.AcceptImportCandidateResp{
			Base:          errno.OkBaseResp(),
			InpatientCase: accepted,
		}, nil
	}
	if candidate.Status != "PENDING" {
		return nil, errno.ErrInvalidParam.WithMsg("candidate has no pending changes")
	}
	if caseNo == "" {
		caseNo = candidate.CaseNo
	}
	var current *ca.CaseProfile
	var currentStates map[string]string
	var expectedVersion int64
	if caseNo != "" {
		currentCase, getErr := s.cases.GetCase(ctx, caseNo)
		if getErr != nil {
			return nil, getErr
		}
		current = currentCase.Profile
		currentStates = currentCase.FieldStates
		expectedVersion = currentCase.Version
	} else {
		caseNo = s.id("CASE_")
		current = &ca.CaseProfile{PatientId: candidate.PatientId}
		currentStates = map[string]string{}
	}
	next, states, changed, err := applySelectedImportFields(
		current, candidate.Profile, candidate.FieldStates, req.SelectedFields,
	)
	if err != nil {
		return nil, err
	}
	for k, v := range currentStates {
		if _, ok := states[k]; !ok {
			states[k] = v
		}
	}
	if len(changed) == 0 {
		return nil, errno.ErrInvalidParam.WithMsg("selection does not change the case")
	}
	accepted, err := s.cases.AcceptImportCandidate(
		ctx,
		candidate.CandidateId,
		caseNo,
		expectedVersion,
		next,
		states,
		changed,
		req.DoctorId,
		strings.TrimSpace(req.Reason),
		req.RequestId,
	)
	if err != nil {
		return nil, err
	}
	return &ca.AcceptImportCandidateResp{
		Base:          errno.OkBaseResp(),
		InpatientCase: accepted,
	}, nil
}

func (s *Service) DiscardImportCandidate(
	ctx context.Context, req *ca.DiscardImportCandidateReq,
) (*ca.DiscardImportCandidateResp, error) {
	if req == nil ||
		!validText(req.CandidateId, 64) ||
		!validText(req.Reason, 500) ||
		!validText(req.RequestId, 128) ||
		!validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam
	}
	item, err := s.cases.GetImportCandidate(ctx, req.CandidateId)
	if err != nil {
		return nil, err
	}
	if item.CaseNo != "" {
		if err := s.requireCaseAccess(ctx, req.DoctorId, item.CaseNo); err != nil {
			return nil, err
		}
	} else if err := s.requirePatientAccess(ctx, req.DoctorId, item.PatientId); err != nil {
		return nil, err
	}
	if err := s.cases.DiscardImportCandidate(
		ctx,
		req.CandidateId,
		req.DoctorId,
		strings.TrimSpace(req.Reason),
		req.RequestId,
	); err != nil {
		return nil, err
	}
	return &ca.DiscardImportCandidateResp{
		Base:        errno.OkBaseResp(),
		CandidateId: req.CandidateId,
		Status:      "DISCARDED",
	}, nil
}

func (s *Service) fetchImportSource(
	ctx context.Context, patientID string,
) (*record.GetInpatientCaseImportSourceResp, error) {
	if s.importSource == nil {
		return nil, errors.New("record import source is not configured")
	}
	return s.importSource.GetInpatientCaseImportSource(
		ctx, &record.GetInpatientCaseImportSourceReq{PatientId: patientID},
	)
}

func profileFromImportSource(
	resp *record.GetInpatientCaseImportSourceResp, patientID string,
) (*ca.CaseProfile, map[string]string) {
	profile := &ca.CaseProfile{
		PatientId:       patientID,
		DisplayName:     fieldText(resp.DisplayName),
		Gender:          fieldText(resp.Gender),
		Age:             fieldNumber(resp.Age),
		IdentityNo:      fieldText(resp.IdentityNo),
		Contact:         fieldText(resp.Contact),
		Allergies:       fieldList(resp.Allergies),
		ChronicDiseases: fieldList(resp.ChronicDiseases),
		PastHistory:     fieldText(resp.PastHistory),
		PersonalHistory: fieldText(resp.PersonalHistory),
		FamilyHistory:   fieldText(resp.FamilyHistory),
		Immunizations:   fieldList(resp.Immunizations),
		HistorySummary:  fieldText(resp.HistorySummary),
	}
	states := map[string]string{
		fieldDisplayName:     fieldTextState(resp.DisplayName),
		fieldGender:          fieldTextState(resp.Gender),
		fieldAge:             fieldNumberState(resp.Age),
		fieldIdentityNo:      fieldTextState(resp.IdentityNo),
		fieldContact:         fieldTextState(resp.Contact),
		fieldAllergies:       fieldListState(resp.Allergies),
		fieldChronicDiseases: fieldListState(resp.ChronicDiseases),
		fieldPastHistory:     fieldTextState(resp.PastHistory),
		fieldPersonalHistory: fieldTextState(resp.PersonalHistory),
		fieldFamilyHistory:   fieldTextState(resp.FamilyHistory),
		fieldImmunizations:   fieldListState(resp.Immunizations),
		fieldHistorySummary:  fieldTextState(resp.HistorySummary),
	}
	for field, state := range states {
		if state == "" {
			states[field] = stateNotProvided
		}
	}
	return profile, states
}

func normalizeManualStates(profile *ca.CaseProfile, given map[string]string) (map[string]string, error) {
	states := make(map[string]string, len(importableFields))
	for _, field := range importableFields {
		state := strings.ToUpper(strings.TrimSpace(given[field]))
		if state == "" {
			state = inferredManualState(profile, field)
		}
		if state != stateAvailable && state != stateKnownNone && state != stateNotProvided {
			return nil, errno.ErrInvalidParam.WithMsg("invalid field state")
		}
		if state == stateAvailable && !fieldHasValue(profile, field) {
			return nil, errno.ErrInvalidParam.WithMsg("available field is empty")
		}
		if state == stateKnownNone && fieldIsTextOrNumber(field) {
			return nil, errno.ErrInvalidParam.WithMsg("only list fields support KNOWN_NONE")
		}
		states[field] = state
	}
	return states, nil
}

func inferredManualState(profile *ca.CaseProfile, field string) string {
	if fieldHasValue(profile, field) {
		return stateAvailable
	}
	return stateNotProvided
}

func fieldHasValue(profile *ca.CaseProfile, field string) bool {
	if profile == nil {
		return false
	}
	switch field {
	case fieldDisplayName:
		return strings.TrimSpace(profile.DisplayName) != ""
	case fieldGender:
		return profile.Gender != "" && profile.Gender != "UNKNOWN"
	case fieldAge:
		return profile.Age > 0
	case fieldIdentityNo:
		return strings.TrimSpace(profile.IdentityNo) != ""
	case fieldContact:
		return strings.TrimSpace(profile.Contact) != ""
	case fieldAllergies:
		return len(profile.Allergies) > 0
	case fieldChronicDiseases:
		return len(profile.ChronicDiseases) > 0
	case fieldPastHistory:
		return strings.TrimSpace(profile.PastHistory) != ""
	case fieldPersonalHistory:
		return strings.TrimSpace(profile.PersonalHistory) != ""
	case fieldFamilyHistory:
		return strings.TrimSpace(profile.FamilyHistory) != ""
	case fieldImmunizations:
		return len(profile.Immunizations) > 0
	case fieldHistorySummary:
		return strings.TrimSpace(profile.HistorySummary) != ""
	default:
		return false
	}
}

func fieldIsTextOrNumber(field string) bool {
	return field == fieldDisplayName || field == fieldGender || field == fieldAge ||
		field == fieldIdentityNo || field == fieldContact || field == fieldPastHistory ||
		field == fieldPersonalHistory || field == fieldFamilyHistory || field == fieldHistorySummary
}

func selectManualFields(
	currentStates map[string]string,
	next *ca.CaseProfile,
	givenStates map[string]string,
	changed []string,
) (map[string]string, []string, error) {
	if len(changed) == 0 {
		return nil, nil, errno.ErrInvalidParam.WithMsg("changed_fields is required")
	}
	changed = slices.Clone(changed)
	slices.Sort(changed)
	for i, field := range changed {
		if !slices.Contains(importableFields, field) {
			return nil, nil, errno.ErrInvalidParam.WithMsg("unsupported case field")
		}
		if i > 0 && changed[i-1] == field {
			return nil, nil, errno.ErrInvalidParam.WithMsg("duplicate changed field")
		}
		state := strings.ToUpper(strings.TrimSpace(givenStates[field]))
		if state == "" {
			state = currentStates[field]
		}
		if state == "" {
			state = inferredManualState(next, field)
		}
		if state != stateAvailable && state != stateKnownNone && state != stateNotProvided {
			return nil, nil, errno.ErrInvalidParam.WithMsg("invalid field state")
		}
		if state == stateAvailable && !fieldHasValue(next, field) {
			return nil, nil, errno.ErrInvalidParam.WithMsg("available field is empty")
		}
		if state == stateKnownNone && fieldIsTextOrNumber(field) {
			return nil, nil, errno.ErrInvalidParam.WithMsg("only list fields support KNOWN_NONE")
		}
	}
	states := cloneStates(currentStates)
	for _, field := range changed {
		state := strings.ToUpper(strings.TrimSpace(givenStates[field]))
		if state == "" {
			state = states[field]
		}
		if state == "" {
			state = inferredManualState(next, field)
		}
		states[field] = state
	}
	return states, changed, nil
}

func normalizedLimit(limit int32) int32 {
	if limit <= 0 {
		return 20
	}
	if limit > 100 {
		return 100
	}
	return limit
}

func failedImportStates() map[string]string {
	out := make(map[string]string, len(importableFields))
	for _, field := range importableFields {
		out[field] = stateImportFailed
	}
	return out
}

func fieldText(field *record.ImportTextField) string {
	if field == nil {
		return ""
	}
	return strings.TrimSpace(field.Value)
}

func fieldNumber(field *record.ImportNumberField) int32 {
	if field == nil {
		return 0
	}
	return field.Value
}

func fieldList(field *record.ImportStringListField) []string {
	if field == nil {
		return []string{}
	}
	return cleanList(field.Values)
}

func fieldTextState(field *record.ImportTextField) string {
	if field == nil {
		return stateNotProvided
	}
	return field.State
}

func fieldNumberState(field *record.ImportNumberField) string {
	if field == nil {
		return stateNotProvided
	}
	return field.State
}

func fieldListState(field *record.ImportStringListField) string {
	if field == nil {
		return stateNotProvided
	}
	return field.State
}
