package biz

import (
	"context"
	"encoding/json"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordassistant/inpatientbilling"
)

func (s *Service) CreateInpatientPriceRule(
	ctx context.Context, req *mra.CreateInpatientPriceRuleReq,
) (*mra.CreateInpatientPriceRuleResp, error) {
	if req == nil || !validText(req.ItemCode, 64) ||
		!validText(req.Category, 64) || !validText(req.BillingMode, 64) ||
		req.UnitPriceCents <= 0 || !validText(req.ChargeTrigger, 64) ||
		req.EffectiveFromMs < 0 || !validText(req.RequestId, 128) ||
		!validText(req.OperatorId, 64) || !validText(req.ApprovedBy, 64) ||
		!validText(req.ApprovalId, 64) || req.ApprovedBy == req.OperatorId {
		return nil, errno.ErrInvalidParam
	}
	if err := s.requireInpatientBilling(); err != nil {
		return nil, err
	}
	payload, err := json.Marshal(map[string]any{
		"item_code": req.ItemCode, "category": req.Category,
		"billing_mode": req.BillingMode, "unit_price_cents": req.UnitPriceCents,
		"charge_trigger": req.ChargeTrigger, "department": req.Department,
		"ward_id": req.WardId, "bed_class": req.BedClass,
		"nursing_level": req.NursingLevel, "doctor_title": req.DoctorTitle,
		"effective_from_ms":    req.EffectiveFromMs,
		"effective_until_ms":   req.EffectiveUntilMs,
		"included_item_codes":  req.IncludedItemCodes,
		"approved_by":          req.ApprovedBy,
		"admission_day_charge": req.AdmissionDayCharge,
		"discharge_day_charge": req.DischargeDayCharge,
		"transfer_day_charge":  req.TransferDayCharge,
		"partial_day_mode":     req.PartialDayMode,
		"auto_bill":            req.AutoBill,
	})
	if err != nil {
		return nil, errno.ErrInternal
	}
	approval, err := s.verifyDualControlApproval(
		ctx, req.ApprovalId, approvalPricePublish, "inpatient_price_rule",
		req.ItemCode, string(payload), req.OperatorId, req.RequestId,
	)
	if err != nil {
		return nil, err
	}
	if approval.DecidedBy != req.ApprovedBy {
		return nil, errno.ErrInvalidParam.WithMsg(
			"approved_by does not match authenticated approver",
		)
	}
	rule, err := s.inpatientBilling.CreatePriceRule(ctx, req)
	if err != nil {
		return nil, err
	}
	if _, err = s.dualControl.MarkDualControlApprovalApplied(
		ctx, req.ApprovalId, req.OperatorId, req.RequestId,
	); err != nil {
		return nil, err
	}
	return &mra.CreateInpatientPriceRuleResp{
		Base: errno.OkBaseResp(), Rule: rule,
	}, nil
}

func (s *Service) CreateInpatientCharge(
	ctx context.Context, req *mra.CreateInpatientChargeReq,
) (*mra.CreateInpatientChargeResp, error) {
	if req == nil || !validText(req.EncounterNo, 64) ||
		!validText(req.SourceType, 40) || !validText(req.SourceId, 64) ||
		!validText(req.ItemCode, 64) || !validText(req.ChargeTrigger, 64) ||
		req.Quantity < 1 || req.Quantity > 1_000_000 ||
		req.EffectiveAtMs < 0 || !validText(req.RequestId, 128) ||
		!validText(req.OperatorId, 64) {
		return nil, errno.ErrInvalidParam
	}
	if err := s.requireInpatientBilling(); err != nil {
		return nil, err
	}
	encounter, err := s.encounters.GetEncounter(ctx, req.EncounterNo)
	if err != nil {
		return nil, err
	}
	if err = s.authorizeClinicalStaff(
		ctx, req.OperatorId, "", encounter.WardId, "BILLING_MANAGE",
	); err != nil {
		return nil, err
	}
	billingContext, err := s.inpatientBillingContext(
		ctx, encounter, req.EffectiveAtMs,
	)
	if err != nil {
		return nil, err
	}
	charge, err := s.inpatientBilling.CreateCharge(
		ctx, inpatientbilling.ChargeInput{
			PatientID:   billingContext.PatientID,
			EncounterNo: billingContext.EncounterNo,
			SourceType:  req.SourceType, SourceID: req.SourceId,
			Department: billingContext.Department, WardID: billingContext.WardID,
			BedClass: billingContext.BedClass, NursingLevel: billingContext.Nursing,
			DoctorTitle: billingContext.DoctorTitle, ItemCode: req.ItemCode,
			ChargeTrigger: req.ChargeTrigger, Quantity: req.Quantity,
			EffectiveAtMs: req.EffectiveAtMs, RequestID: req.RequestId,
			OperatorID: req.OperatorId,
		},
	)
	if err != nil {
		return nil, err
	}
	return &mra.CreateInpatientChargeResp{
		Base: errno.OkBaseResp(), Charge: charge,
	}, nil
}

func (s *Service) ListInpatientBilling(
	ctx context.Context, req *mra.ListInpatientBillingReq,
) (*mra.ListInpatientBillingResp, error) {
	if req == nil || !validText(req.PatientId, 64) ||
		(req.EncounterNo != "" && !validText(req.EncounterNo, 64)) ||
		req.Limit < 0 || req.Offset < 0 {
		return nil, errno.ErrInvalidParam
	}
	if err := s.requireInpatientBilling(); err != nil {
		return nil, err
	}
	return s.inpatientBilling.List(
		ctx, req.PatientId, req.EncounterNo, req.Limit, req.Offset,
	)
}
