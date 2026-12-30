package biz

import (
	"context"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/pkg/obs"
	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordassistant/engine"
)

var supportedDocumentTypes = []string{
	"ADMISSION_RECORD", "FIRST_PROGRESS_NOTE", "DAILY_PROGRESS_NOTE",
	"DISCHARGE_SUMMARY", "NURSING_RECORD", "HANDOVER_RECORD", "RESCUE_RECORD",
	"HOMEPAGE",
}

func (s *Service) CreateDocumentTemplate(
	ctx context.Context, req *mra.CreateDocumentTemplateReq,
) (*mra.CreateDocumentTemplateResp, error) {
	if req == nil ||
		!isAdminActor(req.DoctorId) ||
		!slices.Contains(supportedDocumentTypes, req.DocType) ||
		!validText(req.Name, 128) ||
		req.DueMinutes <= 0 ||
		req.DueMinutes > 60*24*366 ||
		!validText(req.RequestId, 128) ||
		!validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid document template")
	}
	sections := cleanList(req.Sections)
	if len(sections) == 0 || len(sections) != len(req.Sections) {
		return nil, errno.ErrInvalidParam.WithMsg("document sections must be unique and non-empty")
	}
	item, err := s.documents.CreateDocumentTemplate(ctx, &mra.DocumentTemplateDTO{
		TemplateId:      s.id("TPL_"),
		DocType:         req.DocType,
		Name:            strings.TrimSpace(req.Name),
		StandardProfile: "DEMO_CASE_V1",
		Sections:        sections,
		DueMinutes:      req.DueMinutes,
		Published:       true,
		CreatedAtMs:     s.now().UnixMilli(),
	}, req.DoctorId, req.RequestId)
	if err != nil {
		return nil, err
	}
	return &mra.CreateDocumentTemplateResp{
		Base:     errno.OkBaseResp(),
		Template: item,
	}, nil
}

func (s *Service) ListDocumentTemplates(
	ctx context.Context, req *mra.ListDocumentTemplatesReq,
) (*mra.ListDocumentTemplatesResp, error) {
	if req == nil ||
		!validText(req.DoctorId, 64) ||
		req.Offset < 0 ||
		(req.DocType != "" && !slices.Contains(supportedDocumentTypes, req.DocType)) {
		return nil, errno.ErrInvalidParam
	}
	items, err := s.documents.ListDocumentTemplates(
		ctx, req.DocType, normalizedLimit(req.Limit), req.Offset,
	)
	if err != nil {
		return nil, err
	}
	if err := s.auditRead(ctx, req.DoctorId, "DOCUMENT_TEMPLATE_LIST", "document_template", "list"); err != nil {
		return nil, err
	}
	return &mra.ListDocumentTemplatesResp{
		Base:      errno.OkBaseResp(),
		Templates: items,
	}, nil
}

func (s *Service) SetDocumentTemplatePublished(
	ctx context.Context, req *mra.SetDocumentTemplatePublishedReq,
) (*mra.SetDocumentTemplatePublishedResp, error) {
	if req == nil ||
		!isAdminActor(req.DoctorId) ||
		!validText(req.TemplateId, 64) ||
		!validText(req.Reason, 500) ||
		!validText(req.RequestId, 128) {
		return nil, errno.ErrInvalidParam
	}
	item, err := s.documents.SetDocumentTemplatePublished(
		ctx, req.TemplateId, req.Published, req.Reason, req.DoctorId, req.RequestId,
	)
	if err != nil {
		return nil, err
	}
	return &mra.SetDocumentTemplatePublishedResp{Base: errno.OkBaseResp(), Template: item}, nil
}

func (s *Service) RollbackDocumentTemplate(
	ctx context.Context, req *mra.RollbackDocumentTemplateReq,
) (*mra.RollbackDocumentTemplateResp, error) {
	if req == nil ||
		!isAdminActor(req.DoctorId) ||
		!slices.Contains(supportedDocumentTypes, req.DocType) ||
		req.TargetVersion <= 0 ||
		!validText(req.Reason, 500) ||
		!validText(req.RequestId, 128) {
		return nil, errno.ErrInvalidParam
	}
	item, err := s.documents.RollbackDocumentTemplate(
		ctx, req.DocType, req.TargetVersion, req.Reason, req.DoctorId, req.RequestId,
	)
	if err != nil {
		return nil, err
	}
	return &mra.RollbackDocumentTemplateResp{Base: errno.OkBaseResp(), Template: item}, nil
}

func (s *Service) CreateDocumentDraft(
	ctx context.Context, req *mra.CreateDocumentDraftReq,
) (*mra.CreateDocumentDraftResp, error) {
	if req == nil ||
		!validText(req.EncounterNo, 64) ||
		!slices.Contains(supportedDocumentTypes, req.DocType) ||
		!validText(req.Reason, 500) ||
		!validText(req.RequestId, 128) ||
		!validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid document draft request")
	}
	if req.DocType == "HOMEPAGE" {
		return nil, errno.ErrInvalidParam.WithMsg(
			"homepage is read through the document adapter and written through homepage commands",
		)
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = defaultDocumentTitle(req.DocType)
	}
	if !validText(title, 128) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid document title")
	}
	if err := s.requireEncounterAccess(ctx, req.DoctorId, req.EncounterNo); err != nil {
		return nil, err
	}
	item, err := s.documents.CreateDocument(
		ctx, req.EncounterNo, req.DocType, title, req.DoctorId,
		strings.TrimSpace(req.Reason), req.RequestId, req.OccurredAtMs,
	)
	if err != nil {
		return nil, err
	}
	return &mra.CreateDocumentDraftResp{
		Base:     errno.OkBaseResp(),
		Document: item,
	}, nil
}

func defaultDocumentTitle(docType string) string {
	switch docType {
	case "FIRST_PROGRESS_NOTE":
		return "首次病程记录"
	case "DISCHARGE_SUMMARY":
		return "出院小结"
	case "NURSING_RECORD":
		return "护理记录"
	case "DAILY_PROGRESS_NOTE":
		return "日常病程记录"
	case "HANDOVER_RECORD":
		return "交接班记录"
	case "RESCUE_RECORD":
		return "抢救记录"
	case "HOMEPAGE":
		return "病案首页"
	default:
		return "入院记录"
	}
}

func (s *Service) GetDocument(
	ctx context.Context, req *mra.GetDocumentReq,
) (*mra.GetDocumentResp, error) {
	if req == nil || !validText(req.DocumentId, 64) || !validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam
	}
	if err := s.requireDocumentAccess(ctx, req.DoctorId, req.DocumentId); err != nil {
		return nil, err
	}
	item, err := s.documents.GetDocument(ctx, req.DocumentId)
	if err != nil {
		return nil, err
	}
	if err := s.auditRead(ctx, req.DoctorId, "DOCUMENT_READ", "document", req.DocumentId); err != nil {
		return nil, err
	}
	return &mra.GetDocumentResp{Base: errno.OkBaseResp(), Document: item}, nil
}

func (s *Service) ListDocuments(
	ctx context.Context, req *mra.ListDocumentsReq,
) (*mra.ListDocumentsResp, error) {
	if req == nil ||
		!validText(req.DoctorId, 64) ||
		req.Offset < 0 ||
		(req.EncounterNo != "" && !validText(req.EncounterNo, 64)) ||
		(req.DocType != "" && !slices.Contains(supportedDocumentTypes, req.DocType)) ||
		(req.Status != "" && !validText(req.Status, 32)) {
		return nil, errno.ErrInvalidParam
	}
	items, err := s.documents.ListDocuments(
		ctx, req.EncounterNo, req.DocType, req.Status,
		normalizedLimit(req.Limit), req.Offset,
	)
	if err != nil {
		return nil, err
	}
	visible := make([]*mra.DocumentDTO, 0, len(items))
	for _, item := range items {
		if err := s.requireDocumentAccess(ctx, req.DoctorId, item.DocumentId); err == nil {
			visible = append(visible, item)
		}
	}
	items = visible
	if err := s.auditRead(ctx, req.DoctorId, "DOCUMENT_LIST", "document", "list"); err != nil {
		return nil, err
	}
	return &mra.ListDocumentsResp{
		Base:      errno.OkBaseResp(),
		Documents: items,
	}, nil
}

func (s *Service) UpdateDocumentVersion(
	ctx context.Context, req *mra.UpdateDocumentVersionReq,
) (*mra.UpdateDocumentVersionResp, error) {
	if req == nil ||
		!validText(req.DocumentId, 64) ||
		req.ExpectedVersion <= 0 ||
		!validText(req.Reason, 500) ||
		!validText(req.RequestId, 128) ||
		!validText(req.DoctorId, 64) ||
		utf8.RuneCountInString(req.Narrative) > 50000 {
		return nil, errno.ErrInvalidParam.WithMsg("invalid document update")
	}
	if strings.HasPrefix(req.DocumentId, "HOME_") {
		return nil, errno.ErrInvalidParam.WithMsg(
			"homepage is read through the document adapter and written through homepage commands",
		)
	}
	if err := s.requireDocumentAccess(ctx, req.DoctorId, req.DocumentId); err != nil {
		return nil, err
	}
	template, err := s.documents.TemplateForDocument(ctx, req.DocumentId)
	if err != nil {
		return nil, err
	}
	sections, err := normalizeDocumentSections(template.Sections, req.Sections)
	if err != nil {
		return nil, err
	}
	item, err := s.documents.UpdateDocumentVersion(
		ctx,
		req.DocumentId,
		req.ExpectedVersion,
		sections,
		strings.TrimSpace(req.Narrative),
		strings.TrimSpace(req.Reason),
		req.DoctorId,
		req.RequestId,
	)
	if err != nil {
		return nil, err
	}
	if err := s.startAutomaticQualityRun(
		ctx, item.EncounterNo, item.DocumentId, req.DoctorId,
		"document-update:"+item.DocumentId+":"+req.RequestId,
	); err != nil {
		return nil, err
	}
	if refreshed, getErr := s.documents.GetDocument(ctx, item.DocumentId); getErr == nil {
		item = refreshed
	}
	return &mra.UpdateDocumentVersionResp{
		Base:     errno.OkBaseResp(),
		Document: item,
	}, nil
}

func (s *Service) SubmitDocument(
	ctx context.Context, req *mra.SubmitDocumentReq,
) (*mra.SubmitDocumentResp, error) {
	if req == nil ||
		!validText(req.DocumentId, 64) ||
		req.ExpectedVersion <= 0 ||
		!validText(req.Reason, 500) ||
		!validText(req.RequestId, 128) ||
		!validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid document submission")
	}
	if strings.HasPrefix(req.DocumentId, "HOME_") {
		return nil, errno.ErrInvalidParam.WithMsg(
			"homepage is read through the document adapter and written through homepage commands",
		)
	}
	if err := s.requireDocumentAccess(ctx, req.DoctorId, req.DocumentId); err != nil {
		return nil, err
	}
	current, err := s.documents.GetDocument(ctx, req.DocumentId)
	if err != nil {
		return nil, err
	}
	if current.CurrentVersion != int32(req.ExpectedVersion) {
		return nil, errno.ErrSessionBusy.WithMsg("document version conflict")
	}
	if current.Status != documentDraft && current.Status != documentGenerated &&
		current.Status != documentReady {
		return nil, errno.ErrInvalidParam.WithMsg("document cannot be submitted")
	}
	if current.Current == nil || !documentHasContent(current.Current.Sections) {
		return nil, errno.ErrInvalidParam.WithMsg("document is empty")
	}
	item, err := s.documents.SubmitDocument(
		ctx,
		req.DocumentId,
		req.ExpectedVersion,
		strings.TrimSpace(req.Reason),
		req.DoctorId,
		req.RequestId,
	)
	if err != nil {
		return nil, err
	}
	return &mra.SubmitDocumentResp{Base: errno.OkBaseResp(), Document: item}, nil
}

func (s *Service) SignDocument(
	ctx context.Context, req *mra.SignDocumentReq,
) (*mra.SignDocumentResp, error) {
	if req == nil ||
		!validText(req.DocumentId, 64) ||
		req.ExpectedVersion <= 0 ||
		!validText(req.Statement, 500) ||
		!validText(req.RequestId, 128) ||
		!validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid document signature")
	}
	if strings.HasPrefix(req.DocumentId, "HOME_") {
		return nil, errno.ErrInvalidParam.WithMsg(
			"homepage is read through the document adapter and written through homepage commands",
		)
	}
	if err := s.requireDocumentAccess(ctx, req.DoctorId, req.DocumentId); err != nil {
		return nil, err
	}
	current, err := s.documents.GetDocument(ctx, req.DocumentId)
	if err != nil {
		return nil, err
	}
	if err := validateDocumentSignature(
		current.Status, int64(current.CurrentVersion), req.ExpectedVersion,
	); err != nil {
		return nil, err
	}
	if current.Status == documentSigned || current.Current.Signature != nil {
		return &mra.SignDocumentResp{Base: errno.OkBaseResp(), Document: current}, nil
	}
	if current.Current == nil {
		return nil, errno.ErrInvalidParam.WithMsg("document version is missing")
	}
	item, err := s.documents.SignDocument(
		ctx,
		req.DocumentId,
		req.ExpectedVersion,
		strings.TrimSpace(req.Statement),
		documentContentHash(current.Current.Sections, current.Current.Narrative),
		req.DoctorId,
		strings.TrimSpace(req.RequestId),
		s.now().UnixMilli(),
	)
	if err != nil {
		return nil, err
	}
	return &mra.SignDocumentResp{Base: errno.OkBaseResp(), Document: item}, nil
}

func documentHasContent(sections map[string]string) bool {
	for _, value := range sections {
		if strings.TrimSpace(value) != "" {
			return true
		}
	}
	return false
}

func (s *Service) ReviseDocument(
	ctx context.Context, req *mra.ReviseDocumentReq,
) (*mra.ReviseDocumentResp, error) {
	if req == nil ||
		!validText(req.DocumentId, 64) ||
		req.ExpectedVersion <= 0 ||
		!validText(req.Reason, 500) ||
		!validText(req.RequestId, 128) ||
		!validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam
	}
	if strings.HasPrefix(req.DocumentId, "HOME_") {
		return nil, errno.ErrInvalidParam.WithMsg(
			"homepage is read through the document adapter and written through homepage commands",
		)
	}
	if err := s.requireDocumentAccess(ctx, req.DoctorId, req.DocumentId); err != nil {
		return nil, err
	}
	current, err := s.documents.GetDocument(ctx, req.DocumentId)
	if err != nil {
		return nil, err
	}
	if (current.Status != documentSigned && current.Status != documentArchived) ||
		current.CurrentVersion != int32(req.ExpectedVersion) {
		return nil, errno.ErrInvalidParam.WithMsg("only the signed current version can be revised")
	}
	item, err := s.documents.ReviseDocument(
		ctx,
		req.DocumentId,
		req.ExpectedVersion,
		strings.TrimSpace(req.Reason),
		req.DoctorId,
		req.RequestId,
	)
	if err != nil {
		return nil, err
	}
	return &mra.ReviseDocumentResp{Base: errno.OkBaseResp(), Document: item}, nil
}

func (s *Service) DeleteDocumentDraft(
	ctx context.Context, req *mra.DeleteDocumentDraftReq,
) (*mra.DeleteDocumentDraftResp, error) {
	if req == nil ||
		!validText(req.DocumentId, 64) ||
		req.ExpectedVersion <= 0 ||
		!validText(req.Reason, 500) ||
		!validText(req.RequestId, 128) ||
		!validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid document draft deletion request")
	}
	if strings.HasPrefix(req.DocumentId, "HOME_") {
		return nil, errno.ErrInvalidParam.WithMsg(
			"homepage is read through the document adapter and written through homepage commands",
		)
	}
	if err := s.requireDocumentAccess(ctx, req.DoctorId, req.DocumentId); err != nil &&
		!errors.Is(err, errno.ErrNotFound) {
		return nil, err
	}
	deletedVersion, _, err := s.documents.DeleteDocumentDraft(
		ctx, req.DocumentId, req.ExpectedVersion, strings.TrimSpace(req.Reason),
		req.DoctorId, strings.TrimSpace(req.RequestId),
	)
	if err != nil {
		return nil, err
	}
	return &mra.DeleteDocumentDraftResp{
		Base:           errno.OkBaseResp(),
		DocumentId:     req.DocumentId,
		DeletedVersion: deletedVersion,
	}, nil
}

func (s *Service) ListDocumentVersions(
	ctx context.Context, req *mra.ListDocumentVersionsReq,
) (*mra.ListDocumentVersionsResp, error) {
	if req == nil ||
		!validText(req.DocumentId, 64) ||
		!validText(req.DoctorId, 64) ||
		req.Offset < 0 {
		return nil, errno.ErrInvalidParam
	}
	if err := s.requireDocumentAccess(ctx, req.DoctorId, req.DocumentId); err != nil {
		return nil, err
	}
	items, err := s.documents.ListDocumentVersions(
		ctx, req.DocumentId, normalizedLimit(req.Limit), req.Offset,
	)
	if err != nil {
		return nil, err
	}
	if err := s.auditRead(ctx, req.DoctorId, "DOCUMENT_VERSIONS_READ", "document", req.DocumentId); err != nil {
		return nil, err
	}
	return &mra.ListDocumentVersionsResp{
		Base:     errno.OkBaseResp(),
		Versions: items,
	}, nil
}

func (s *Service) ListDocumentDeadlines(
	ctx context.Context, req *mra.ListDocumentDeadlinesReq,
) (*mra.ListDocumentDeadlinesResp, error) {
	if req == nil ||
		!validText(req.EncounterNo, 64) ||
		!validText(req.DoctorId, 64) ||
		req.Offset < 0 ||
		(req.Status != "" && !slices.Contains([]string{"PENDING", "OVERDUE", "COMPLETED"}, req.Status)) {
		return nil, errno.ErrInvalidParam
	}
	if err := s.requireEncounterAccess(ctx, req.DoctorId, req.EncounterNo); err != nil {
		return nil, err
	}
	items, err := s.documents.ListDocumentDeadlines(
		ctx, req.EncounterNo, req.Status, normalizedLimit(req.Limit), req.Offset,
	)
	if err != nil {
		return nil, err
	}
	now := s.now().UnixMilli()
	for _, item := range items {
		item.Status = documentDeadlineStatus(item.DueAtMs, item.CompletedAtMs, now)
		if item.Status == "COMPLETED" {
			item.RemainingSeconds = 0
		} else {
			item.RemainingSeconds = (item.DueAtMs - now) / 1000
		}
	}
	if err := s.auditRead(ctx, req.DoctorId, "DOCUMENT_DEADLINES_READ", "encounter", req.EncounterNo); err != nil {
		return nil, err
	}
	return &mra.ListDocumentDeadlinesResp{
		Base:      errno.OkBaseResp(),
		Deadlines: items,
	}, nil
}

func (s *Service) CreateDocumentGenerationTask(
	ctx context.Context, req *mra.CreateDocumentGenerationTaskReq,
) (*mra.CreateDocumentGenerationTaskResp, error) {
	if req == nil ||
		!validText(req.EncounterNo, 64) ||
		!slices.Contains(supportedDocumentTypes, req.DocType) ||
		utf8.RuneCountInString(req.ClinicianNotes) > 8000 ||
		!validText(req.RequestId, 128) ||
		!validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid document generation request")
	}
	createNewDocument := req.GetCreateNewDocument()
	if createNewDocument && strings.TrimSpace(req.DocumentId) != "" {
		return nil, errno.ErrInvalidParam.WithMsg(
			"create_new_document cannot be combined with document_id",
		)
	}
	if err := s.requireEncounterAccess(ctx, req.DoctorId, req.EncounterNo); err != nil {
		return nil, err
	}
	if req.DocType == "HOMEPAGE" {
		return nil, errno.ErrInvalidParam.WithMsg(
			"homepage is read through the document adapter and written through homepage commands",
		)
	}
	promptVersion, err := engine.PromptVersionFor(req.DocType)
	if err != nil {
		return nil, errno.ErrInvalidParam.WithMsg(err.Error())
	}
	documentID := strings.TrimSpace(req.DocumentId)
	explicitDocument := documentID != ""
	var baseVersion int32
	var document *mra.DocumentDTO
	if createNewDocument {
		documentID = ""
	} else if explicitDocument {
		document, err = s.documents.GetDocument(ctx, documentID)
		if err != nil {
			return nil, err
		}
	} else {
		documents, listErr := s.documents.ListDocuments(
			ctx, req.EncounterNo, req.DocType, "", 1, 0,
		)
		if listErr != nil {
			return nil, listErr
		}
		if len(documents) > 0 {
			document = documents[0]
			documentID = document.DocumentId
		}
	}
	if document != nil {
		if document.EncounterNo != req.EncounterNo || document.DocType != req.DocType {
			return nil, errno.ErrInvalidParam.WithMsg("document does not match encounter or type")
		}
		if !explicitDocument && document.Status == documentSigned {
			return nil, errno.ErrInvalidParam.WithMsg(
				"signed documents require explicit document_id to revise with AI",
			)
		}
		switch document.Status {
		case documentDraft, documentGenerated, documentQcBlocked, documentReady:
		case documentSigned:
			if !explicitDocument {
				return nil, errno.ErrInvalidParam.WithMsg(
					"signed documents require explicit document_id to revise with AI",
				)
			}
		default:
			return nil, errno.ErrInvalidParam.WithMsg(
				"only draft, generated or signed documents can be edited by AI",
			)
		}
		baseVersion = document.CurrentVersion
	}
	now := s.now().UnixMilli()
	task, err := s.documents.CreateGenerationTask(ctx, &mra.DocumentGenerationTaskDTO{
		TaskId:              s.id("GEN_"),
		EncounterNo:         req.EncounterNo,
		DocumentId:          documentID,
		BaseDocumentVersion: baseVersion,
		DocType:             req.DocType,
		Status:              "PENDING",
		PromptVersion:       promptVersion,
		RequestedBy:         req.DoctorId,
		CreatedAtMs:         now,
	}, strings.TrimSpace(req.ClinicianNotes), req.RequestId, createNewDocument)
	if err != nil {
		return nil, err
	}
	return &mra.CreateDocumentGenerationTaskResp{
		Base: errno.OkBaseResp(),
		Task: task,
	}, nil
}

func (s *Service) GetDocumentGenerationTask(
	ctx context.Context, req *mra.GetDocumentGenerationTaskReq,
) (*mra.GetDocumentGenerationTaskResp, error) {
	if req == nil || !validText(req.TaskId, 64) || !validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam
	}
	task, err := s.documents.GetGenerationTask(ctx, req.TaskId)
	if err != nil {
		return nil, err
	}
	if err := s.requireEncounterAccess(ctx, req.DoctorId, task.EncounterNo); err != nil {
		return nil, err
	}
	if err := s.auditRead(
		ctx, req.DoctorId, "GENERATION_TASK_READ", "document_generation_task", req.TaskId,
	); err != nil {
		return nil, err
	}
	return &mra.GetDocumentGenerationTaskResp{
		Base: errno.OkBaseResp(),
		Task: task,
	}, nil
}

func (s *Service) RunGenerationOnce(ctx context.Context) (bool, error) {
	task, input, err := s.documents.ClaimGenerationTask(ctx)
	if err != nil || task == nil {
		return false, err
	}
	if s.generator == nil {
		_, failErr := s.documents.FailGenerationTask(
			ctx, task.TaskId, input.Attempt, "MODEL_DISABLED", "document model is disabled",
		)
		if failErr != nil {
			obs.AddMedicalRecordAssistantJob("document_generation", "error")
		} else {
			obs.AddMedicalRecordAssistantJob("document_generation", "model_disabled")
		}
		return true, failErr
	}
	result, err := s.generator.GenerateDraft(ctx, *input)
	if err != nil {
		code, message := generationFailure(err)
		if _, failErr := s.documents.FailGenerationTask(
			ctx, task.TaskId, input.Attempt, code, message,
		); failErr != nil {
			obs.AddMedicalRecordAssistantJob("document_generation", "error")
			return true, failErr
		}
		obs.AddMedicalRecordAssistantJob("document_generation", "model_failed")
		return true, nil
	}
	completed, err := s.documents.CompleteGenerationTask(ctx, task.TaskId, input.Attempt, result)
	if err != nil {
		obs.AddMedicalRecordAssistantJob("document_generation", "error")
		return true, err
	}
	if err := s.startAutomaticQualityRun(
		ctx, completed.EncounterNo, completed.ResultDocumentId,
		completed.RequestedBy, "generation:"+completed.TaskId,
	); err != nil {
		obs.AddMedicalRecordAssistantJob("document_generation", "error")
		return true, err
	}
	obs.AddMedicalRecordAssistantJob("document_generation", "ready")
	return true, nil
}

func generationFailure(err error) (string, string) {
	code := "MODEL_FAILED"
	message := "document model failed"
	switch {
	case errors.Is(err, engine.ErrModelDisabled):
		code, message = "MODEL_DISABLED", "document model is disabled or not configured"
	case errors.Is(err, engine.ErrModelRateLimited):
		code, message = "MODEL_RATE_LIMITED", "document model rate limited the request"
	case errors.Is(err, engine.ErrInvalidModelOutput):
		code, message = "INVALID_MODEL_OUTPUT", "model output failed schema or citation validation"
	case errors.Is(err, context.DeadlineExceeded):
		code, message = "MODEL_TIMEOUT", "document model timed out"
	}
	return code, message
}
