package biz

import (
	"context"
	"encoding/json"
	"math"
	"strings"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

func (s *Service) PreviewWardStandardImpact(
	ctx context.Context, req *mra.PreviewWardStandardImpactReq,
) (*mra.PreviewWardStandardImpactResp, error) {
	if req == nil || !validText(req.StandardId, 64) ||
		!validText(req.OperatorId, 64) {
		return nil, errno.ErrInvalidParam
	}
	if err := s.authorizeOrganizationMaster(
		ctx, req.OperatorId, "WARD_STANDARD_VIEW",
	); err != nil {
		return nil, err
	}
	impact, err := s.organization.PreviewWardStandardImpact(ctx, req.StandardId)
	if err != nil {
		return nil, err
	}
	if impact.ActiveEncounters > 0 {
		if err := s.requireInpatientBilling(); err != nil {
			return nil, err
		}
		var chargeCount int32
		var chargeAmount int64
		for _, status := range []string{"IN_HOSPITAL", "ADMITTED", "DISCHARGE_PENDING"} {
			const pageSize int32 = 100
			for offset := int32(0); ; offset += pageSize {
				encounters, listErr := s.encounters.ListEncounters(
					ctx, "", status, impact.WardId, pageSize, offset,
				)
				if listErr != nil {
					return nil, listErr
				}
				for _, encounter := range encounters {
					count, amount, summaryErr := s.activeInpatientChargeSummary(
						ctx, encounter,
					)
					if summaryErr != nil {
						return nil, summaryErr
					}
					if count > math.MaxInt32-chargeCount ||
						amount > math.MaxInt64-chargeAmount {
						return nil, errno.ErrInternal.WithMsg(
							"ward standard billing impact overflow",
						)
					}
					chargeCount += count
					chargeAmount += amount
				}
				if len(encounters) < int(pageSize) {
					break
				}
			}
		}
		impact.ActiveCharges = chargeCount
		impact.EstimatedImpactAmountCents = chargeAmount
		raw, marshalErr := json.Marshal(map[string]any{
			"standard_id": impact.StandardId, "ward_id": impact.WardId,
			"active_encounters":             impact.ActiveEncounters,
			"active_nursing_tasks":          impact.ActiveNursingTasks,
			"active_charges":                impact.ActiveCharges,
			"estimated_impact_amount_cents": impact.EstimatedImpactAmountCents,
		})
		if marshalErr != nil {
			return nil, errno.ErrInternal
		}
		impact.ImpactJson = string(raw)
	}
	return &mra.PreviewWardStandardImpactResp{
		Base: errno.OkBaseResp(), Impact: impact,
	}, nil
}

func (s *Service) activeInpatientChargeSummary(
	ctx context.Context, encounter *mra.EncounterDTO,
) (int32, int64, error) {
	const pageSize int32 = 100
	var count int32
	var amount int64
	for offset := int32(0); ; offset += pageSize {
		result, err := s.inpatientBilling.List(
			ctx, encounter.PatientId, encounter.EncounterNo, pageSize, offset,
		)
		if err != nil {
			return 0, 0, err
		}
		if err = billingResponseError(result.Base); err != nil {
			return 0, 0, err
		}
		for _, charge := range result.Charges {
			if charge == nil || charge.Status != "ACTIVE" {
				continue
			}
			if charge.AmountCents < 0 ||
				charge.AmountCents > math.MaxInt64-amount ||
				count == math.MaxInt32 {
				return 0, 0, errno.ErrInternal.WithMsg(
					"inpatient billing summary overflow",
				)
			}
			count++
			amount += charge.AmountCents
		}
		for _, adjustment := range result.Adjustments {
			if adjustment == nil {
				continue
			}
			delta := adjustment.AdjustmentCents
			if delta > 0 && amount > math.MaxInt64-delta ||
				delta < 0 && amount < math.MinInt64-delta {
				return 0, 0, errno.ErrInternal.WithMsg(
					"inpatient adjusted billing summary overflow",
				)
			}
			amount += delta
			if amount < 0 {
				return 0, 0, errno.ErrInternal.WithMsg(
					"inpatient adjusted billing summary is negative",
				)
			}
		}
		if len(result.Charges) < int(pageSize) &&
			len(result.Adjustments) < int(pageSize) {
			break
		}
	}
	return count, amount, nil
}

func (s *Service) MigrateInpatientWardStandard(
	ctx context.Context, req *mra.MigrateInpatientWardStandardReq,
) (*mra.MigrateInpatientWardStandardResp, error) {
	if req == nil || !validText(req.EncounterNo, 64) ||
		!validText(req.StandardId, 64) || req.ExpectedVersion <= 0 ||
		!validText(req.Reason, 500) || !validText(req.RequestId, 128) ||
		!validText(req.OperatorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid ward standard migration")
	}
	if err := s.authorizeOrganizationMaster(
		ctx, req.OperatorId, "WARD_STANDARD_MANAGE",
	); err != nil {
		return nil, err
	}
	updated, err := s.organization.MigrateInpatientWardStandard(
		ctx, req.EncounterNo, req.StandardId, req.ExpectedVersion,
		strings.TrimSpace(req.Reason), req.OperatorId, req.RequestId,
	)
	if err != nil {
		return nil, err
	}
	return &mra.MigrateInpatientWardStandardResp{
		Base: errno.OkBaseResp(), Encounter: updated,
	}, nil
}
