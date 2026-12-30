package biz

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/pkg/obs"
	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordassistant/engine"
)

func automaticRequestID(prefix, value string) string {
	sum := sha256.Sum256([]byte(prefix + ":" + value))
	return prefix + "_" + hex.EncodeToString(sum[:16])
}

func (s *Service) startAutomaticQualityRun(
	ctx context.Context, encounterNo, documentID, doctorID, requestID string,
) error {
	if s.quality == nil {
		return nil
	}
	_, err := s.CreateQualityRun(ctx, &mra.CreateQualityRunReq{
		EncounterNo: encounterNo,
		DocumentId:  documentID,
		RequestId:   automaticRequestID("AUTOQC", requestID),
		DoctorId:    doctorID,
	})
	return err
}

func (s *Service) CreateQualityRun(
	ctx context.Context, req *mra.CreateQualityRunReq,
) (*mra.CreateQualityRunResp, error) {
	if req == nil ||
		!validText(req.EncounterNo, 64) ||
		(req.DocumentId != "" && !validText(req.DocumentId, 64)) ||
		!validText(req.RequestId, 128) ||
		!validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid quality check request")
	}
	if err := s.requireEncounterAccess(ctx, req.DoctorId, req.EncounterNo); err != nil {
		return nil, err
	}
	run, err := s.quality.CreateQualityRun(
		ctx, s.id("QRUN_"), req.EncounterNo, strings.TrimSpace(req.DocumentId),
		req.DoctorId, req.RequestId,
	)
	if err != nil {
		return nil, err
	}
	return &mra.CreateQualityRunResp{Base: errno.OkBaseResp(), Run: run}, nil
}

func (s *Service) GetQualityRun(
	ctx context.Context, req *mra.GetQualityRunReq,
) (*mra.GetQualityRunResp, error) {
	if req == nil || !validText(req.RunId, 64) || !validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam
	}
	run, err := s.quality.GetQualityRun(ctx, req.RunId, req.DoctorId)
	if err != nil {
		return nil, err
	}
	if err := s.auditRead(ctx, req.DoctorId, "QUALITY_RUN_READ", "quality_run", req.RunId); err != nil {
		return nil, err
	}
	return &mra.GetQualityRunResp{Base: errno.OkBaseResp(), Run: run}, nil
}

func (s *Service) ListDocumentQualityRuns(
	ctx context.Context, req *mra.ListDocumentQualityRunsReq,
) (*mra.ListDocumentQualityRunsResp, error) {
	if req == nil ||
		!validText(req.DocumentId, 64) ||
		!validText(req.GetDoctorId(), 64) ||
		req.GetOffset() < 0 {
		return nil, errno.ErrInvalidParam
	}
	documentID := strings.TrimSpace(req.DocumentId)
	doctorID := strings.TrimSpace(req.GetDoctorId())
	if err := s.requireDocumentAccess(ctx, doctorID, documentID); err != nil {
		return nil, err
	}
	runs, err := s.quality.ListQualityRunsByDocument(
		ctx, documentID, normalizedLimit(req.GetLimit()), req.GetOffset(),
	)
	if err != nil {
		return nil, err
	}
	if err := s.auditRead(
		ctx, doctorID, "QUALITY_RUN_LIST", "document", documentID,
	); err != nil {
		return nil, err
	}
	return &mra.ListDocumentQualityRunsResp{
		Base: errno.OkBaseResp(),
		Runs: runs,
	}, nil
}

func (s *Service) ListQualityDefects(
	ctx context.Context, req *mra.ListQualityDefectsReq,
) (*mra.ListQualityDefectsResp, error) {
	if req == nil ||
		!validText(req.DoctorId, 64) ||
		req.Offset < 0 ||
		(req.EncounterNo == "" && req.DocumentId == "") ||
		(req.EncounterNo != "" && !validText(req.EncounterNo, 64)) ||
		(req.DocumentId != "" && !validText(req.DocumentId, 64)) ||
		(req.Status != "" && !slices.Contains(
			[]string{"OPEN", "NEEDS_DOCTOR_DECISION", "REMEDIATION_SUBMITTED", "RESOLVED", "DISMISSED", "WAIVED"},
			req.Status,
		)) {
		return nil, errno.ErrInvalidParam
	}
	items, err := s.quality.ListQualityDefects(
		ctx, strings.TrimSpace(req.EncounterNo), strings.TrimSpace(req.DocumentId),
		req.Status, req.DoctorId, normalizedLimit(req.Limit), req.Offset,
	)
	if err != nil {
		return nil, err
	}
	if err := s.auditRead(ctx, req.DoctorId, "QUALITY_DEFECT_LIST", "quality_defect", "list"); err != nil {
		return nil, err
	}
	return &mra.ListQualityDefectsResp{Base: errno.OkBaseResp(), Defects: items}, nil
}

func (s *Service) SubmitDefectRemediation(
	ctx context.Context, req *mra.SubmitDefectRemediationReq,
) (*mra.SubmitDefectRemediationResp, error) {
	if req == nil ||
		!validText(req.DefectId, 64) ||
		!validText(req.Evidence, 2000) ||
		!validText(req.Reason, 500) ||
		!validText(req.RequestId, 128) ||
		!validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid remediation")
	}
	defect, err := s.quality.SubmitDefectRemediation(
		ctx, req.DefectId, strings.TrimSpace(req.Evidence), strings.TrimSpace(req.Reason),
		req.DoctorId, req.RequestId,
	)
	if err != nil {
		return nil, err
	}
	return &mra.SubmitDefectRemediationResp{
		Base: errno.OkBaseResp(), Defect: defect,
	}, nil
}

func (s *Service) AdjudicateQualityDefect(
	ctx context.Context, req *mra.AdjudicateQualityDefectReq,
) (*mra.AdjudicateQualityDefectResp, error) {
	if req == nil ||
		!validText(req.DefectId, 64) ||
		!slices.Contains([]string{"CONFIRM", "DISMISS", "WAIVE", "RESOLVE"}, req.Decision) ||
		!validText(req.Reason, 1000) ||
		utf8.RuneCountInString(req.Reason) > 1000 ||
		!validText(req.RequestId, 128) ||
		!validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid doctor adjudication")
	}
	if req.Decision == "WAIVE" && req.WaiverExpiresAtMs <= s.now().UnixMilli() {
		return nil, errno.ErrInvalidParam.WithMsg("waiver requires a future expiry")
	}
	defect, err := s.quality.AdjudicateQualityDefect(
		ctx, req.DefectId, req.Decision, strings.TrimSpace(req.Reason), req.WaiverExpiresAtMs,
		req.DoctorId, req.RequestId,
	)
	if err != nil {
		return nil, err
	}
	return &mra.AdjudicateQualityDefectResp{
		Base: errno.OkBaseResp(), Defect: defect,
	}, nil
}

func (s *Service) RunQualityAIOnce(ctx context.Context) (bool, error) {
	if s.quality == nil {
		return false, nil
	}
	taskID, input, err := s.quality.ClaimQualityAITask(ctx)
	if err != nil || taskID == "" {
		return taskID != "", err
	}
	if input.SourceTaskID != "" && input.SourceTaskID == input.SourceGeneration {
		_, failErr := s.quality.FailQualityAITask(
			ctx, taskID, input.Attempt, "SELF_QC_FORBIDDEN",
			"AI QC must use a task independent from document generation",
		)
		if failErr != nil {
			obs.AddMedicalRecordAssistantJob("quality_ai", "error")
		} else {
			obs.AddMedicalRecordAssistantJob("quality_ai", "self_qc_forbidden")
		}
		return true, failErr
	}
	if s.qualityAI == nil {
		_, failErr := s.quality.FailQualityAITask(
			ctx, taskID, input.Attempt, "MODEL_DISABLED",
			"quality model is disabled or not configured",
		)
		if failErr != nil {
			obs.AddMedicalRecordAssistantJob("quality_ai", "error")
		} else {
			obs.AddMedicalRecordAssistantJob("quality_ai", "model_disabled")
		}
		return true, failErr
	}
	result, err := s.qualityAI.AnalyzeQuality(ctx, *input)
	if err != nil {
		code, message := qualityGenerationFailure(err)
		_, failErr := s.quality.FailQualityAITask(
			ctx, taskID, input.Attempt, code, message,
		)
		if failErr != nil {
			obs.AddMedicalRecordAssistantJob("quality_ai", "error")
			return true, failErr
		}
		obs.AddMedicalRecordAssistantJob("quality_ai", "model_failed")
		return true, nil
	}
	if _, err := s.quality.CompleteQualityAITask(ctx, taskID, input.Attempt, result); err != nil {
		obs.AddMedicalRecordAssistantJob("quality_ai", "error")
		return true, err
	}
	obs.AddMedicalRecordAssistantJob("quality_ai", "ready")
	return true, nil
}

func qualityGenerationFailure(err error) (string, string) {
	code := "QC_MODEL_FAILED"
	message := "quality model failed"
	switch {
	case errors.Is(err, engine.ErrModelDisabled):
		code, message = "MODEL_DISABLED", "quality model is disabled or not configured"
	case errors.Is(err, engine.ErrModelRateLimited):
		code, message = "MODEL_RATE_LIMITED", "quality model rate limited the request"
	case errors.Is(err, engine.ErrInvalidModelOutput):
		code, message = "INVALID_MODEL_OUTPUT", "quality model output failed schema validation"
	case errors.Is(err, context.DeadlineExceeded):
		code, message = "MODEL_TIMEOUT", "quality model timed out"
	}
	return code, message
}
