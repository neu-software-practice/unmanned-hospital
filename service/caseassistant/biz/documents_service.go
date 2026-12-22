package biz

import (
	"context"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	ca "github.com/neu-software-practice/unmanned-hospital/kitex_gen/caseassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/service/caseassistant/engine"
)

var supportedDocumentTypes = []string{"ADMISSION_RECORD", "FIRST_PROGRESS_NOTE"}

func (s *Service) CreateDocumentTemplate(
	ctx context.Context, req *ca.CreateDocumentTemplateReq,
) (*ca.CreateDocumentTemplateResp, error) {
	if req == nil ||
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
	item, err := s.documents.CreateDocumentTemplate(ctx, &ca.DocumentTemplateDTO{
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
	return &ca.CreateDocumentTemplateResp{
		Base:     errno.OkBaseResp(),
		Template: item,
	}, nil
}

func (s *Service) ListDocumentTemplates(
	ctx context.Context, req *ca.ListDocumentTemplatesReq,
) (*ca.ListDocumentTemplatesResp, error) {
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
	return &ca.ListDocumentTemplatesResp{
		Base:      errno.OkBaseResp(),
		Templates: items,
	}, nil
}

func (s *Service) CreateDocumentDraft(
	ctx context.Context, req *ca.CreateDocumentDraftReq,
) (*ca.CreateDocumentDraftResp, error) {
	if req == nil ||
		!validText(req.EncounterNo, 64) ||
		!slices.Contains(supportedDocumentTypes, req.DocType) ||
		!validText(req.Reason, 500) ||
		!validText(req.RequestId, 128) ||
		!validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid document draft request")
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = defaultDocumentTitle(req.DocType)
	}
	if !validText(title, 128) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid document title")
	}
	item, err := s.documents.CreateDocument(
		ctx, req.EncounterNo, req.DocType, title, req.DoctorId,
		strings.TrimSpace(req.Reason), req.RequestId,
	)
	if err != nil {
		return nil, err
	}
	return &ca.CreateDocumentDraftResp{
		Base:     errno.OkBaseResp(),
		Document: item,
	}, nil
}

func defaultDocumentTitle(docType string) string {
	if docType == "FIRST_PROGRESS_NOTE" {
		return "首次病程记录"
	}
	return "入院记录"
}

func (s *Service) GetDocument(
	ctx context.Context, req *ca.GetDocumentReq,
) (*ca.GetDocumentResp, error) {
	if req == nil || !validText(req.DocumentId, 64) || !validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam
	}
	item, err := s.documents.GetDocument(ctx, req.DocumentId)
	if err != nil {
		return nil, err
	}
	return &ca.GetDocumentResp{Base: errno.OkBaseResp(), Document: item}, nil
}

func (s *Service) ListDocuments(
	ctx context.Context, req *ca.ListDocumentsReq,
) (*ca.ListDocumentsResp, error) {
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
	return &ca.ListDocumentsResp{
		Base:      errno.OkBaseResp(),
		Documents: items,
	}, nil
}

func (s *Service) UpdateDocumentVersion(
	ctx context.Context, req *ca.UpdateDocumentVersionReq,
) (*ca.UpdateDocumentVersionResp, error) {
	if req == nil ||
		!validText(req.DocumentId, 64) ||
		req.ExpectedVersion <= 0 ||
		!validText(req.Reason, 500) ||
		!validText(req.RequestId, 128) ||
		!validText(req.DoctorId, 64) ||
		utf8.RuneCountInString(req.Narrative) > 50000 {
		return nil, errno.ErrInvalidParam.WithMsg("invalid document update")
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
	return &ca.UpdateDocumentVersionResp{
		Base:     errno.OkBaseResp(),
		Document: item,
	}, nil
}

func (s *Service) SubmitDocument(
	ctx context.Context, req *ca.SubmitDocumentReq,
) (*ca.SubmitDocumentResp, error) {
	if req == nil ||
		!validText(req.DocumentId, 64) ||
		req.ExpectedVersion <= 0 ||
		!validText(req.Reason, 500) ||
		!validText(req.RequestId, 128) ||
		!validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid document submission")
	}
	current, err := s.documents.GetDocument(ctx, req.DocumentId)
	if err != nil {
		return nil, err
	}
	if current.CurrentVersion != int32(req.ExpectedVersion) {
		return nil, errno.ErrSessionBusy.WithMsg("document version conflict")
	}
	if current.Status != documentDraft && current.Status != documentGenerated {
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
	return &ca.SubmitDocumentResp{Base: errno.OkBaseResp(), Document: item}, nil
}

func (s *Service) SignDocument(
	ctx context.Context, req *ca.SignDocumentReq,
) (*ca.SignDocumentResp, error) {
	if req == nil ||
		!validText(req.DocumentId, 64) ||
		req.ExpectedVersion <= 0 ||
		!validText(req.Statement, 500) ||
		!validText(req.RequestId, 128) ||
		!validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid document signature")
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
		return &ca.SignDocumentResp{Base: errno.OkBaseResp(), Document: current}, nil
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
	return &ca.SignDocumentResp{Base: errno.OkBaseResp(), Document: item}, nil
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
	ctx context.Context, req *ca.ReviseDocumentReq,
) (*ca.ReviseDocumentResp, error) {
	if req == nil ||
		!validText(req.DocumentId, 64) ||
		req.ExpectedVersion <= 0 ||
		!validText(req.Reason, 500) ||
		!validText(req.RequestId, 128) ||
		!validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam
	}
	current, err := s.documents.GetDocument(ctx, req.DocumentId)
	if err != nil {
		return nil, err
	}
	if current.Status != documentSigned || current.CurrentVersion != int32(req.ExpectedVersion) {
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
	return &ca.ReviseDocumentResp{Base: errno.OkBaseResp(), Document: item}, nil
}

func (s *Service) ListDocumentVersions(
	ctx context.Context, req *ca.ListDocumentVersionsReq,
) (*ca.ListDocumentVersionsResp, error) {
	if req == nil ||
		!validText(req.DocumentId, 64) ||
		!validText(req.DoctorId, 64) ||
		req.Offset < 0 {
		return nil, errno.ErrInvalidParam
	}
	items, err := s.documents.ListDocumentVersions(
		ctx, req.DocumentId, normalizedLimit(req.Limit), req.Offset,
	)
	if err != nil {
		return nil, err
	}
	return &ca.ListDocumentVersionsResp{
		Base:     errno.OkBaseResp(),
		Versions: items,
	}, nil
}

func (s *Service) ListDocumentDeadlines(
	ctx context.Context, req *ca.ListDocumentDeadlinesReq,
) (*ca.ListDocumentDeadlinesResp, error) {
	if req == nil ||
		!validText(req.EncounterNo, 64) ||
		!validText(req.DoctorId, 64) ||
		req.Offset < 0 ||
		(req.Status != "" && !slices.Contains([]string{"PENDING", "OVERDUE", "COMPLETED"}, req.Status)) {
		return nil, errno.ErrInvalidParam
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
	return &ca.ListDocumentDeadlinesResp{
		Base:      errno.OkBaseResp(),
		Deadlines: items,
	}, nil
}

func (s *Service) CreateDocumentGenerationTask(
	ctx context.Context, req *ca.CreateDocumentGenerationTaskReq,
) (*ca.CreateDocumentGenerationTaskResp, error) {
	if req == nil ||
		!validText(req.EncounterNo, 64) ||
		!slices.Contains(supportedDocumentTypes, req.DocType) ||
		utf8.RuneCountInString(req.ClinicianNotes) > 8000 ||
		!validText(req.RequestId, 128) ||
		!validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid document generation request")
	}
	promptVersion, err := engine.PromptVersionFor(req.DocType)
	if err != nil {
		return nil, errno.ErrInvalidParam.WithMsg(err.Error())
	}
	documentID := strings.TrimSpace(req.DocumentId)
	var baseVersion int32
	var document *ca.DocumentDTO
	if documentID != "" {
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
		if document.Status != documentDraft && document.Status != documentGenerated {
			return nil, errno.ErrInvalidParam.WithMsg("only a draft or generated document can be edited by AI")
		}
		baseVersion = document.CurrentVersion
	}
	now := s.now().UnixMilli()
	task, err := s.documents.CreateGenerationTask(ctx, &ca.DocumentGenerationTaskDTO{
		TaskId:              s.id("GEN_"),
		EncounterNo:         req.EncounterNo,
		DocumentId:          documentID,
		BaseDocumentVersion: baseVersion,
		DocType:             req.DocType,
		Status:              "PENDING",
		PromptVersion:       promptVersion,
		RequestedBy:         req.DoctorId,
		CreatedAtMs:         now,
	}, strings.TrimSpace(req.ClinicianNotes), req.RequestId)
	if err != nil {
		return nil, err
	}
	return &ca.CreateDocumentGenerationTaskResp{
		Base: errno.OkBaseResp(),
		Task: task,
	}, nil
}

func (s *Service) GetDocumentGenerationTask(
	ctx context.Context, req *ca.GetDocumentGenerationTaskReq,
) (*ca.GetDocumentGenerationTaskResp, error) {
	if req == nil || !validText(req.TaskId, 64) || !validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam
	}
	task, err := s.documents.GetGenerationTask(ctx, req.TaskId)
	if err != nil {
		return nil, err
	}
	return &ca.GetDocumentGenerationTaskResp{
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
			ctx, task.TaskId, "MODEL_DISABLED", "document model is disabled",
		)
		return true, failErr
	}
	result, err := s.generator.GenerateDraft(ctx, *input)
	if err != nil {
		code, message := generationFailure(err)
		if _, failErr := s.documents.FailGenerationTask(ctx, task.TaskId, code, message); failErr != nil {
			return true, failErr
		}
		return true, nil
	}
	if _, err := s.documents.CompleteGenerationTask(ctx, task.TaskId, result); err != nil {
		return true, err
	}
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
