package biz

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordassistant/inpatientbilling"
)

func (s *Service) CreateInpatientChargeAdjustment(
	ctx context.Context, req *mra.CreateInpatientChargeAdjustmentReq,
) (*mra.CreateInpatientChargeAdjustmentResp, error) {
	if req == nil || !validText(req.EncounterNo, 64) ||
		!validText(req.ChargeId, 64) ||
		!slices.Contains([]string{
			"FIXED_DELTA", "PERCENT_BASIS_POINTS", "FINAL_AMOUNT",
		}, req.AdjustmentType) ||
		!validText(req.Reason, 500) || !validText(req.ApprovalId, 64) ||
		!validText(req.RequestId, 128) || !validText(req.OperatorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid inpatient adjustment")
	}
	evidence := map[string]any{}
	if json.Unmarshal([]byte(req.EvidenceJson), &evidence) != nil || evidence == nil {
		return nil, errno.ErrInvalidParam.WithMsg("adjustment evidence must be a JSON object")
	}
	if err := s.requireInpatientBilling(); err != nil {
		return nil, err
	}
	encounter, err := s.encounters.GetEncounter(ctx, req.EncounterNo)
	if err != nil {
		return nil, err
	}
	if err := s.authorizeClinicalStaff(ctx, req.OperatorId, "", encounter.WardId,
		"BILLING_MANAGE"); err != nil {
		return nil, err
	}
	payload, err := json.Marshal(map[string]any{
		"patient_id": encounter.PatientId, "encounter_no": req.EncounterNo,
		"charge_id": req.ChargeId, "adjustment_type": req.AdjustmentType,
		"adjustment_value": req.AdjustmentValue,
		"reason":           strings.TrimSpace(req.Reason), "evidence_json": req.EvidenceJson,
	})
	if err != nil {
		return nil, errno.ErrInternal
	}
	approval, err := s.verifyDualControlApproval(
		ctx, req.ApprovalId, approvalPriceAdjust, "inpatient_charge",
		req.ChargeId, string(payload), req.OperatorId, req.RequestId,
	)
	if err != nil {
		return nil, err
	}
	item, err := s.inpatientBilling.CreateAdjustment(
		ctx, inpatientbilling.AdjustmentInput{
			PatientID: encounter.PatientId, EncounterNo: req.EncounterNo,
			ChargeID: req.ChargeId, AdjustmentType: req.AdjustmentType,
			AdjustmentValue: req.AdjustmentValue, Reason: strings.TrimSpace(req.Reason),
			EvidenceJSON: req.EvidenceJson, ApprovalID: req.ApprovalId,
			RequestID: req.RequestId, RequestedBy: approval.RequestedBy,
			ApprovedBy: approval.DecidedBy,
		},
	)
	if err != nil {
		return nil, err
	}
	if _, err = s.dualControl.MarkDualControlApprovalApplied(
		ctx, req.ApprovalId, req.OperatorId, req.RequestId,
	); err != nil {
		return nil, err
	}
	return &mra.CreateInpatientChargeAdjustmentResp{
		Base: errno.OkBaseResp(),
		Adjustment: &mra.InpatientChargeAdjustmentDTO{
			AdjustmentId: item.AdjustmentId, EncounterNo: item.EncounterNo,
			PatientId: item.PatientId, ChargeId: item.ChargeId,
			AdjustmentType: item.AdjustmentType, AdjustmentValue: item.AdjustmentValue,
			OriginalAmountCents: item.OriginalAmountCents,
			AdjustmentCents:     item.AdjustmentCents,
			FinalAmountCents:    item.FinalAmountCents, Status: item.Status,
			Reason: item.Reason, EvidenceJson: item.EvidenceJson,
			ApprovalId: item.ApprovalId, RequestedBy: item.RequestedBy,
			ApprovedBy: item.ApprovedBy, CreatedAtMs: item.CreatedAtMs,
		},
	}, nil
}
