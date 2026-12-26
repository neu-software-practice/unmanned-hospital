package biz

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

func (s *Service) PublishClinicalResult(
	ctx context.Context, req *mra.PublishClinicalResultReq,
) (*mra.PublishClinicalResultResp, error) {
	if req == nil ||
		(req.ResultNo != "" && !validText(req.ResultNo, 64)) ||
		!validText(req.RequestRecordId, 64) ||
		!slices.Contains([]string{"LAB", "IMAGING", "PATHOLOGY", "FUNCTION", "OTHER"}, req.ResultKind) ||
		!validText(req.SourceSystem, 64) ||
		!validText(req.SourceResultId, 64) ||
		!validText(req.SourceVersion, 64) ||
		!validText(req.Summary, 2000) ||
		!json.Valid([]byte(req.ContentJson)) ||
		req.PublishedAtMs < 0 || req.PublishedAtMs > s.now().UnixMilli()+300_000 ||
		!validText(req.RequestId, 128) ||
		!validText(req.OperatorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid clinical result")
	}
	content := map[string]any{}
	if err := json.Unmarshal([]byte(req.ContentJson), &content); err != nil {
		return nil, errno.ErrInvalidParam.WithMsg(
			"clinical result content must be a JSON object",
		)
	}
	if req.ResultKind == "IMAGING" {
		refs, _ := content["image_ids"].([]any)
		validRef := false
		for _, raw := range refs {
			if validText(stringValue(raw), 64) {
				validRef = true
				break
			}
		}
		if !validRef {
			return nil, errno.ErrInvalidParam.WithMsg(
				"imaging result requires at least one image_ids reference",
			)
		}
	}
	demoSource := strings.HasPrefix(
		strings.ToUpper(strings.TrimSpace(req.SourceSystem)), "DEMO",
	)
	contentDemo, _ := content["demo"].(bool)
	if demoSource {
		if !contentDemo ||
			stringValue(content["adapter"]) != demoAdapterID ||
			stringValue(content["evidence_boundary"]) != demoEvidenceBoundary {
			return nil, errno.ErrInvalidParam.WithMsg(
				"demo result source requires explicit DEMO_ADAPTER and SIMULATION_ONLY markers",
			)
		}
	} else if contentDemo {
		return nil, errno.ErrInvalidParam.WithMsg(
			"demo-marked result content requires a DEMO source system",
		)
	}
	request, err := s.clinical.GetInpatientRecord(ctx, req.RequestRecordId)
	if err != nil {
		return nil, err
	}
	if request.ResourceType != "CLINICAL_REQUEST" && request.ResourceType != "SPECIMEN" {
		return nil, errno.ErrInvalidParam.WithMsg("result must bind to a clinical request or specimen")
	}
	if request.EncounterNo == "" {
		return nil, errno.ErrInvalidParam.WithMsg("clinical request has no encounter")
	}
	if err := s.authorizeClinicalStaff(ctx, req.OperatorId, "", request.WardId,
		"CLINICAL_RESULT_PUBLISH"); err != nil {
		return nil, err
	}
	resultNo := strings.TrimSpace(req.ResultNo)
	if resultNo == "" {
		resultNo = s.id("RES_")
	}
	publishedAt := req.PublishedAtMs
	if publishedAt <= 0 {
		publishedAt = s.now().UnixMilli()
	}
	result, err := s.results.PublishClinicalResult(ctx, &mra.ClinicalResultDTO{
		ResultId: s.id("RESULT_"), ResultNo: resultNo,
		RequestRecordId: req.RequestRecordId, ResultKind: req.ResultKind,
		SourceSystem:   strings.TrimSpace(req.SourceSystem),
		SourceResultId: strings.TrimSpace(req.SourceResultId),
		SourceVersion:  strings.TrimSpace(req.SourceVersion),
		Summary:        strings.TrimSpace(req.Summary), ContentJson: req.ContentJson,
		Critical: req.Critical, PublishedAtMs: publishedAt,
	}, req.OperatorId, req.RequestId)
	if err != nil {
		return nil, err
	}
	return &mra.PublishClinicalResultResp{Base: errno.OkBaseResp(), ClinicalResult_: result}, nil
}

func (s *Service) ListClinicalResults(
	ctx context.Context, req *mra.ListClinicalResultsReq,
) (*mra.ListClinicalResultsResp, error) {
	if req == nil || !validText(req.EncounterNo, 64) ||
		!validText(req.DoctorId, 64) || req.Offset < 0 ||
		(req.RequestRecordId != "" && !validText(req.RequestRecordId, 64)) {
		return nil, errno.ErrInvalidParam
	}
	if err := s.requireEncounterAccess(ctx, req.DoctorId, req.EncounterNo); err != nil {
		return nil, err
	}
	items, err := s.results.ListClinicalResults(ctx, req.EncounterNo,
		req.RequestRecordId, req.IncludeSuperseded, normalizedLimit(req.Limit), req.Offset)
	if err != nil {
		return nil, err
	}
	if err := s.auditRead(ctx, req.DoctorId, "CLINICAL_RESULT_LIST",
		"clinical_result", req.EncounterNo); err != nil {
		return nil, err
	}
	return &mra.ListClinicalResultsResp{Base: errno.OkBaseResp(), Results: items}, nil
}
