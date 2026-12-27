package biz

import (
	"context"
	"encoding/json"
	"math"
	"slices"
	"strings"

	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/base"
	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/contract"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordassistant/inpatientbilling"
)

func billingResponseError(resp *base.BaseResp) error {
	if resp == nil {
		return errno.ErrInternal
	}
	if resp.Code == 0 {
		return nil
	}
	return errno.Errno{Code: resp.Code, Msg: resp.Msg}
}

type inpatientBillingContext struct {
	PatientID   string
	EncounterNo string
	Department  string
	WardID      string
	BedClass    string
	Nursing     string
	DoctorTitle string
}

func (s *Service) inpatientBillingContext(
	ctx context.Context, encounter *mra.EncounterDTO, atMS int64,
) (inpatientBillingContext, error) {
	if resolver, ok := s.inpatient.(interface {
		ResolveInpatientBillingDimensions(
			context.Context, string, int64,
		) (*contract.InpatientBillingDimensions, error)
	}); ok {
		dimensions, err := resolver.ResolveInpatientBillingDimensions(
			ctx, encounter.EncounterNo, atMS,
		)
		if err != nil {
			return inpatientBillingContext{}, err
		}
		if dimensions == nil {
			return inpatientBillingContext{}, errno.ErrInternal.WithMsg(
				"inpatient billing dimensions are unavailable",
			)
		}
		return inpatientBillingContext{
			PatientID: encounter.PatientId, EncounterNo: encounter.EncounterNo,
			Department: dimensions.Department, WardID: dimensions.WardID,
			BedClass: bedClassFromValue(dimensions.BedClass),
			Nursing:  dimensions.NursingLevel, DoctorTitle: dimensions.DoctorTitle,
		}, nil
	}
	out := inpatientBillingContext{
		PatientID: encounter.PatientId, EncounterNo: encounter.EncounterNo,
		Department: encounter.Department, WardID: encounter.WardId,
		Nursing: encounter.NursingLevel,
	}
	if s.facilities != nil && encounter.BedId != "" {
		if bed, err := s.facilities.GetBed(ctx, encounter.BedId); err == nil {
			out.BedClass = bedClass(bed)
		}
	}
	if s.organization != nil && encounter.AttendingDoctorId != "" {
		_, _, credential, err := s.organization.GetStaffAuthorization(
			ctx, encounter.AttendingDoctorId, "DOCTOR", encounter.WardId, "", atMS)
		if err == nil && credential != nil {
			out.DoctorTitle = credential.ProfessionalTitle
		}
	}
	return out, nil
}

func bedClass(bed *mra.BedDTO) string {
	if bed == nil {
		return "STANDARD"
	}
	value := strings.ToUpper(strings.TrimSpace(bed.BedClass))
	if value == "" {
		return "STANDARD"
	}
	return value
}

func bedClassFromValue(value string) string {
	value = strings.ToUpper(strings.TrimSpace(value))
	if value == "" {
		return "STANDARD"
	}
	return value
}

func (s *Service) requireInpatientBilling() error {
	if s.inpatientBilling == nil {
		return errno.ErrNotFound.WithMsg("inpatient billing service is not configured")
	}
	return nil
}

func (s *Service) ensureBillingSettledForDischarge(
	ctx context.Context, encounter *mra.EncounterDTO,
) error {
	if err := s.requireInpatientBilling(); err != nil {
		return err
	}
	result, err := s.inpatientBilling.List(
		ctx, encounter.PatientId, encounter.EncounterNo, 100, 0,
	)
	if err != nil {
		return err
	}
	if err = billingResponseError(result.Base); err != nil {
		return err
	}
	var chargeTotal, paidTotal int64
	for _, charge := range result.Charges {
		if charge == nil || charge.Status != "ACTIVE" {
			continue
		}
		if charge.AmountCents < 0 ||
			charge.AmountCents > math.MaxInt64-chargeTotal {
			return errno.ErrInternal.WithMsg("inpatient charge total overflow")
		}
		chargeTotal += charge.AmountCents
	}
	for _, adjustment := range result.Adjustments {
		if adjustment == nil || adjustment.Status != "APPLIED" {
			continue
		}
		delta := adjustment.AdjustmentCents
		if delta > 0 && chargeTotal > math.MaxInt64-delta ||
			delta < 0 && chargeTotal < math.MinInt64-delta {
			return errno.ErrInternal.WithMsg("inpatient adjusted charge total overflow")
		}
		chargeTotal += delta
		if chargeTotal < 0 {
			return errno.ErrInternal.WithMsg("inpatient adjusted charge total is negative")
		}
	}
	for _, settlement := range result.Settlements {
		if settlement == nil || settlement.Status != "SETTLED" {
			continue
		}
		paid := settlement.PaidCents - settlement.RefundedCents
		if paid < 0 {
			continue
		}
		if paid > math.MaxInt64-paidTotal {
			return errno.ErrInternal.WithMsg("inpatient paid total overflow")
		}
		paidTotal += paid
	}
	if paidTotal < chargeTotal {
		return errno.ErrInvalidParam.WithMsg(
			"active inpatient charges are not fully settled",
		)
	}
	return nil
}

func (s *Service) ResolveInpatientPrice(
	ctx context.Context, req *mra.ResolveInpatientPriceReq,
) (*mra.ResolveInpatientPriceResp, error) {
	if req == nil || !validText(req.EncounterNo, 64) ||
		!validText(req.ItemCode, 64) || !validText(req.ChargeTrigger, 64) ||
		req.Quantity < 1 || req.Quantity > 1_000_000 || req.AtMs < 0 ||
		!validText(req.OperatorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid price resolution request")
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
	context, err := s.inpatientBillingContext(ctx, encounter, req.AtMs)
	if err != nil {
		return nil, err
	}
	return s.inpatientBilling.ResolvePrice(ctx, inpatientbilling.ChargeInput{
		PatientID: context.PatientID, EncounterNo: context.EncounterNo,
		Department: context.Department, WardID: context.WardID,
		BedClass: context.BedClass, NursingLevel: context.Nursing,
		DoctorTitle: context.DoctorTitle, ItemCode: req.ItemCode,
		ChargeTrigger: req.ChargeTrigger, Quantity: req.Quantity,
		EffectiveAtMs: req.AtMs,
	})
}

func (s *Service) CreateAutomaticInpatientCharge(
	ctx context.Context, req *mra.CreateAutomaticInpatientChargeReq,
) (*mra.CreateAutomaticInpatientChargeResp, error) {
	if req == nil || !validText(req.EncounterNo, 64) ||
		!validText(req.SourceType, 40) || !validText(req.SourceId, 64) ||
		!validText(req.ItemCode, 64) || !validText(req.ChargeTrigger, 64) ||
		req.Quantity < 1 || req.Quantity > 1_000_000 || req.EffectiveAtMs < 0 ||
		!validText(req.RequestId, 128) || !validText(req.OperatorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid automatic charge request")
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
	if !slices.Contains([]string{
		"ADMISSION", "TRANSFER", "CARE_LEVEL", "BED_OCCUPANCY", "ORDER",
		"NURSING_TASK", "CLINICAL_REQUEST", "SURGERY", "TRANSFUSION", "MANUAL",
	}, req.SourceType) {
		return nil, errno.ErrInvalidParam.WithMsg("unsupported charge source type")
	}
	if req.SourceType != "ADMISSION" && req.SourceType != "TRANSFER" &&
		req.SourceType != "BED_OCCUPANCY" && req.SourceType != "CARE_LEVEL" {
		source, sourceErr := s.clinical.GetInpatientRecord(ctx, req.SourceId)
		if sourceErr != nil || source.EncounterNo != req.EncounterNo {
			return nil, errno.ErrInvalidParam.WithMsg("charge source does not belong to encounter")
		}
	}
	context, err := s.inpatientBillingContext(ctx, encounter, req.EffectiveAtMs)
	if err != nil {
		return nil, err
	}
	charge, err := s.inpatientBilling.CreateCharge(ctx, inpatientbilling.ChargeInput{
		PatientID: context.PatientID, EncounterNo: context.EncounterNo,
		SourceType: req.SourceType, SourceID: req.SourceId,
		Department: context.Department, WardID: context.WardID,
		BedClass: context.BedClass, NursingLevel: context.Nursing,
		DoctorTitle: context.DoctorTitle, ItemCode: req.ItemCode,
		ChargeTrigger: req.ChargeTrigger, Quantity: req.Quantity,
		EffectiveAtMs: req.EffectiveAtMs, RequestID: req.RequestId,
		OperatorID: req.OperatorId,
	})
	if err != nil {
		return nil, err
	}
	data, _ := json.Marshal(map[string]any{
		"source_type": charge.SourceType, "source_id": charge.SourceId,
		"item_code": charge.ItemCode, "quantity": charge.Quantity,
		"unit_price_cents": charge.UnitPriceCents, "amount_cents": charge.AmountCents,
		"price_record_id": charge.PriceRecordId, "price_version": charge.PriceVersion,
		"charge_trigger": charge.ChargeTrigger, "billing_authority": "medicalrecordassistant",
	})
	return &mra.CreateAutomaticInpatientChargeResp{
		Base: errno.OkBaseResp(),
		Charge: &mra.InpatientRecordDTO{
			RecordId: charge.ChargeId, ResourceType: "CHARGE",
			BusinessNo: charge.ChargeId, EncounterNo: charge.EncounterNo,
			PatientId: charge.PatientId, WardId: encounter.WardId,
			Status: charge.Status, Version: 1, Priority: "NORMAL",
			SourceType: charge.SourceType, SourceId: charge.SourceId,
			EffectiveAtMs: charge.EffectiveAtMs, AmountCents: charge.AmountCents,
			DataJson: string(data), CreatedAtMs: charge.CreatedAtMs,
			UpdatedAtMs: charge.CreatedAtMs,
		},
	}, nil
}

func (s *Service) CreateInpatientSettlement(
	ctx context.Context, req *mra.CreateInpatientSettlementReq,
) (*mra.CreateInpatientSettlementResp, error) {
	if req == nil || !validText(req.EncounterNo, 64) ||
		!validText(req.RequestId, 128) || !validText(req.OperatorId, 64) {
		return nil, errno.ErrInvalidParam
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
	settlement, err := s.inpatientBilling.CreateSettlement(
		ctx, inpatientbilling.SettlementInput{
			PatientID: encounter.PatientId, EncounterNo: req.EncounterNo,
			RequestID: req.RequestId, OperatorID: req.OperatorId,
			DisableAutoDeduct: req.DisableAutoDeduct,
		})
	if err != nil {
		return nil, err
	}
	status := settlement.Status
	data, _ := json.Marshal(map[string]any{
		"settlement_id":     settlement.SettlementId,
		"billing_order_no":  settlement.BillingOrderNo,
		"billing_authority": "medicalrecordassistant", "paid_cents": settlement.PaidCents,
		"refunded_cents": settlement.RefundedCents, "net_due_cents": settlement.NetDueCents,
	})
	return &mra.CreateInpatientSettlementResp{
		Base: errno.OkBaseResp(),
		Settlement: &mra.InpatientRecordDTO{
			RecordId: settlement.SettlementId, ResourceType: "SETTLEMENT",
			BusinessNo: settlement.SettlementId, EncounterNo: settlement.EncounterNo,
			PatientId: settlement.PatientId, WardId: encounter.WardId,
			Status: status, Version: settlement.Version, Priority: "NORMAL",
			EffectiveAtMs: settlement.CreatedAtMs,
			AmountCents:   settlement.TotalChargeCents, DataJson: string(data),
			CreatedAtMs: settlement.CreatedAtMs, UpdatedAtMs: settlement.UpdatedAtMs,
		},
		Detail: settlement,
	}, nil
}

func (s *Service) CreateInpatientFinancialTransaction(
	context.Context, *mra.CreateInpatientFinancialTransactionReq,
) (*mra.CreateInpatientFinancialTransactionResp, error) {
	return nil, errno.ErrInvalidParam.WithMsg(
		"住院支付通过 billing 通用订单完成，请使用结算返回的 billing_order_no 调用统一支付接口",
	)
}

func (s *Service) CompleteInpatientFinancialTransaction(
	context.Context, *mra.CompleteInpatientFinancialTransactionReq,
) (*mra.CompleteInpatientFinancialTransactionResp, error) {
	return nil, errno.ErrInvalidParam.WithMsg(
		"住院支付结果由 billing 总账状态机维护，不再接受本地手工完成",
	)
}

func (s *Service) inpatientBillingOrderBelongsToEncounter(
	ctx context.Context, encounter *mra.EncounterDTO, orderNo string,
) (bool, error) {
	const pageSize int32 = 100
	for offset := int32(0); ; offset += pageSize {
		result, err := s.inpatientBilling.List(
			ctx, encounter.PatientId, encounter.EncounterNo, pageSize, offset,
		)
		if err != nil {
			return false, err
		}
		if err = billingResponseError(result.Base); err != nil {
			return false, err
		}
		for _, order := range result.Orders {
			if order != nil && order.OrderNo == orderNo &&
				order.SessionId == encounter.EncounterNo &&
				order.OrderType == "INPATIENT" {
				return true, nil
			}
		}
		if len(result.Orders) < int(pageSize) {
			return false, nil
		}
	}
}

func (s *Service) RefundInpatientBillingOrder(
	ctx context.Context, req *mra.RefundInpatientBillingOrderReq,
) (*mra.RefundInpatientBillingOrderResp, error) {
	if req == nil || !validText(req.BillingOrderNo, 64) ||
		!validText(req.PatientId, 64) || !validText(req.EncounterNo, 64) ||
		!validText(req.Reason, 500) || !validText(req.ApprovalId, 64) ||
		!validText(req.RequestId, 128) || !validText(req.OperatorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid inpatient refund request")
	}
	if err := s.requireInpatientBilling(); err != nil {
		return nil, err
	}
	encounter, err := s.encounters.GetEncounter(ctx, req.EncounterNo)
	if err != nil {
		return nil, err
	}
	if encounter.PatientId != req.PatientId {
		return nil, errno.ErrNotFound
	}
	if err := s.authorizeClinicalStaff(ctx, req.OperatorId, "", encounter.WardId,
		"BILLING_MANAGE"); err != nil {
		return nil, err
	}
	belongsToEncounter, err := s.inpatientBillingOrderBelongsToEncounter(
		ctx, encounter, req.BillingOrderNo,
	)
	if err != nil {
		return nil, err
	}
	if !belongsToEncounter {
		return nil, errno.ErrNotFound.WithMsg(
			"inpatient billing order does not belong to encounter",
		)
	}
	reason := strings.TrimSpace(req.Reason)
	payloadJSON, err := json.Marshal(map[string]any{
		"billing_order_no": req.BillingOrderNo, "patient_id": req.PatientId,
		"encounter_no": req.EncounterNo, "reason": reason,
	})
	if err != nil {
		return nil, errno.ErrInternal
	}
	approval, err := s.verifyDualControlApproval(
		ctx, req.ApprovalId, approvalInpatientRefund, "billing_order",
		req.BillingOrderNo, string(payloadJSON), req.OperatorId, req.RequestId,
	)
	if err != nil {
		return nil, err
	}
	auditor, ok := s.organization.(interface {
		RecordInpatientRefundAudit(
			context.Context,
			string, string, string, string, string, string, string,
		) error
	})
	if !ok {
		return nil, errno.ErrInternal.WithMsg(
			"inpatient refund audit storage is unavailable",
		)
	}
	if err := auditor.RecordInpatientRefundAudit(
		ctx, req.OperatorId, approval.DecidedBy, req.BillingOrderNo,
		req.PatientId, req.EncounterNo, reason, req.RequestId,
	); err != nil {
		return nil, err
	}
	result, err := s.inpatientBilling.RefundBillingOrder(
		ctx, req.BillingOrderNo, req.PatientId, req.EncounterNo, reason,
	)
	if err != nil {
		return nil, err
	}
	if err = billingResponseError(result.Base); err != nil {
		return nil, err
	}
	if _, err = s.dualControl.MarkDualControlApprovalApplied(
		ctx, req.ApprovalId, req.OperatorId, req.RequestId,
	); err != nil {
		return nil, err
	}
	return &mra.RefundInpatientBillingOrderResp{
		Base: errno.OkBaseResp(), BillingOrderNo: result.OrderNo,
		Status:              result.Status,
		RefundedCents:       result.BalancePaidCents + result.ChannelPaidCents,
		CurrentBalanceCents: result.CurrentBalanceCents,
	}, nil
}
