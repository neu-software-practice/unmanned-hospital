package biz

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

const (
	demoAdapterID        = "DEMO_ADAPTER"
	demoEvidenceBoundary = "SIMULATION_ONLY"
)

func (s *Service) EmitInpatientDemoAdapterEvent(
	ctx context.Context, req *mra.EmitInpatientDemoAdapterEventReq,
) (*mra.EmitInpatientDemoAdapterEventResp, error) {
	if req == nil || !slices.Contains([]string{
		"RESULT", "SURGERY", "TRANSFUSION", "INFECTION_CONTROL", "NUTRITION", "SPD",
	}, req.EventKind) ||
		!validText(req.RecordId, 64) ||
		!validText(req.SourceDeliveryId, 128) ||
		req.OccurredAtMs <= 0 ||
		req.OccurredAtMs > s.now().UnixMilli()+300_000 ||
		req.ExpectedVersion <= 0 || !validText(req.RequestId, 128) ||
		!validText(req.OperatorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid demo adapter event")
	}
	payload := map[string]any{}
	if err := json.Unmarshal([]byte(req.PayloadJson), &payload); err != nil ||
		len(payload) == 0 {
		return nil, errno.ErrInvalidParam.WithMsg(
			"demo adapter payload must be a non-empty JSON object",
		)
	}
	target, err := s.clinical.GetInpatientRecord(ctx, req.RecordId)
	if err != nil {
		return nil, err
	}
	if req.EventKind == "RESULT" {
		return s.emitDemoClinicalResult(ctx, req, payload, target)
	}
	if err := s.authorizeClinicalActor(ctx, req.OperatorId, target.ResourceType,
		target.EncounterNo, target.WardId, "DEMO_ADAPTER_EMIT"); err != nil {
		return nil, err
	}
	if s.demoAdapter == nil {
		return nil, errno.ErrNotFound.WithMsg("demo adapter storage is not configured")
	}
	record, err := s.demoAdapter.EmitInpatientDemoAdapterEvent(ctx,
		req.EventKind, req.RecordId, strings.TrimSpace(req.SourceDeliveryId),
		req.OccurredAtMs, req.ExpectedVersion, req.PayloadJson,
		req.OperatorId, req.RequestId)
	if err != nil {
		return nil, err
	}
	return &mra.EmitInpatientDemoAdapterEventResp{
		Base: errno.OkBaseResp(), Record: record, Demo: true,
		EvidenceBoundary: demoEvidenceBoundary,
	}, nil
}

func (s *Service) emitDemoClinicalResult(
	ctx context.Context, req *mra.EmitInpatientDemoAdapterEventReq,
	payload map[string]any, target *mra.InpatientRecordDTO,
) (*mra.EmitInpatientDemoAdapterEventResp, error) {
	if target.ResourceType != "CLINICAL_REQUEST" {
		return nil, errno.ErrInvalidParam.WithMsg(
			"demo result events require a clinical request",
		)
	}
	summary := stringValue(payload["summary"])
	if !validText(summary, 2000) {
		summary = "DEMO simulated clinical result"
	}
	resultKind := strings.ToUpper(stringValue(payload["result_kind"]))
	if resultKind == "" {
		resultKind = "LAB"
	}
	if !slices.Contains([]string{"LAB", "IMAGING", "PATHOLOGY", "FUNCTION", "OTHER"}, resultKind) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid demo result_kind")
	}
	critical, _ := payload["critical"].(bool)
	sourceResultID := stringValue(payload["source_result_id"])
	if !validText(sourceResultID, 64) {
		sourceResultID = strings.TrimSpace(req.SourceDeliveryId)
	}
	sourceVersion := stringValue(payload["source_version"])
	if !validText(sourceVersion, 64) {
		sourceVersion = "DEMO-1"
	}
	content, err := json.Marshal(map[string]any{
		"demo": true, "adapter": demoAdapterID,
		"evidence_boundary":  demoEvidenceBoundary,
		"source_delivery_id": req.SourceDeliveryId, "payload": payload,
	})
	if err != nil {
		return nil, err
	}
	result, err := s.PublishClinicalResult(ctx, &mra.PublishClinicalResultReq{
		ResultNo:        stringValue(payload["result_no"]),
		RequestRecordId: req.RecordId, ResultKind: resultKind,
		SourceSystem: demoAdapterID, SourceResultId: sourceResultID,
		SourceVersion: sourceVersion, Summary: summary,
		ContentJson: string(content), Critical: critical,
		PublishedAtMs: req.OccurredAtMs, RequestId: req.RequestId,
		OperatorId: req.OperatorId,
	})
	if err != nil {
		return nil, err
	}
	return &mra.EmitInpatientDemoAdapterEventResp{
		Base: errno.OkBaseResp(), Record: target,
		ClinicalResult_: result.ClinicalResult_, Demo: true,
		EvidenceBoundary: demoEvidenceBoundary,
	}, nil
}
