package inpatientbilling

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type AutomaticInput struct {
	PatientID, EncounterNo, WardID, Department string
	BedClass, NursingLevel, DoctorTitle        string
	SourceType, SourceID, ChargeTrigger        string
	EffectiveAtMs                              int64
	AdmissionDay, DischargeDay, TransferDay    bool
	RequestID, OperatorID                      string
}

func automaticChargeRequestID(base, itemCode string) string {
	sum := sha256.Sum256([]byte(base + "\x00" + itemCode))
	return "AUTO_" + hex.EncodeToString(sum[:])[:58]
}

func automaticRuleApplies(
	rule *mra.InpatientPriceRuleDTO, input AutomaticInput,
) bool {
	if rule == nil || !rule.AutoBill ||
		!priceDimension(rule.Department, input.Department) ||
		!priceDimension(rule.WardId, input.WardID) ||
		!priceDimension(rule.BedClass, input.BedClass) ||
		!priceDimension(rule.NursingLevel, input.NursingLevel) ||
		!priceDimension(rule.DoctorTitle, input.DoctorTitle) {
		return false
	}
	if input.AdmissionDay && !rule.AdmissionDayCharge ||
		input.DischargeDay && !rule.DischargeDayCharge ||
		input.TransferDay && !rule.TransferDayCharge {
		return false
	}
	return !(input.AdmissionDay || input.DischargeDay || input.TransferDay) ||
		!strings.EqualFold(rule.PartialDayMode, "NO_CHARGE")
}

func (s *Service) matchingAutomaticRules(
	ctx context.Context, input AutomaticInput,
) ([]*mra.InpatientPriceRuleDTO, error) {
	rows, err := s.db.QueryContext(ctx, priceRuleSelect+`
 WHERE status='PUBLISHED' AND auto_bill=1 AND charge_trigger=?
   AND effective_from_ms<=? AND (effective_until_ms=0 OR effective_until_ms>?)
 ORDER BY item_code,version DESC,price_record_id`,
		input.ChargeTrigger, input.EffectiveAtMs, input.EffectiveAtMs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	best := map[string]*mra.InpatientPriceRuleDTO{}
	score := map[string]int{}
	for rows.Next() {
		entry, err := scanPriceRule(rows)
		if err != nil {
			return nil, err
		}
		rule := entry.Rule
		if !automaticRuleApplies(rule, input) {
			continue
		}
		current := priceSpecificity(rule)
		selected, exists := best[rule.ItemCode]
		if !exists || current > score[rule.ItemCode] ||
			(current == score[rule.ItemCode] && rule.Version > selected.Version) {
			best[rule.ItemCode] = rule
			score[rule.ItemCode] = current
		}
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	covered := map[string]bool{}
	for _, rule := range best {
		for _, itemCode := range rule.IncludedItemCodes {
			covered[itemCode] = true
		}
	}
	out := make([]*mra.InpatientPriceRuleDTO, 0, len(best))
	for itemCode, rule := range best {
		if !covered[itemCode] {
			out = append(out, rule)
		}
	}
	return out, nil
}

func (s *Service) CreateAutomaticCharges(
	ctx context.Context, input AutomaticInput,
) ([]*mra.InpatientChargeDTO, error) {
	if !validID(input.PatientID) || !validID(input.EncounterNo) ||
		!validID(input.SourceType) || !validID(input.SourceID) ||
		input.EffectiveAtMs <= 0 || !validID(input.RequestID) ||
		!validID(input.OperatorID) ||
		(input.ChargeTrigger != "BED_OCCUPANCY" &&
			input.ChargeTrigger != "CARE_LEVEL") {
		return nil, errno.ErrInvalidParam
	}
	rules, err := s.matchingAutomaticRules(ctx, input)
	if err != nil {
		return nil, err
	}
	charges := make([]*mra.InpatientChargeDTO, 0, len(rules))
	for _, rule := range rules {
		charge, err := s.CreateCharge(ctx, ChargeInput{
			PatientID: input.PatientID, EncounterNo: input.EncounterNo,
			SourceType: input.SourceType, SourceID: input.SourceID,
			Department: input.Department, WardID: input.WardID,
			BedClass: input.BedClass, NursingLevel: input.NursingLevel,
			DoctorTitle: input.DoctorTitle, ItemCode: rule.ItemCode,
			ChargeTrigger: input.ChargeTrigger, Quantity: 1,
			EffectiveAtMs: input.EffectiveAtMs,
			RequestID:     automaticChargeRequestID(input.RequestID, rule.ItemCode),
			OperatorID:    input.OperatorID,
		})
		if err != nil {
			return nil, err
		}
		charges = append(charges, charge)
	}
	return charges, nil
}
