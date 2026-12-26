package inpatientbilling

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"strings"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type AdjustmentInput struct {
	PatientID, EncounterNo, ChargeID            string
	AdjustmentType                              string
	AdjustmentValue                             int64
	Reason, EvidenceJSON, ApprovalID, RequestID string
	RequestedBy, ApprovedBy                     string
}

const adjustmentSelect = `SELECT adjustment_id,encounter_no,patient_id,
 charge_id,adjustment_type,adjustment_value,original_amount_cents,
 adjustment_cents,final_amount_cents,status,reason,evidence_json,approval_id,
 requested_by,approved_by,created_at_ms FROM inpatient_charge_adjustments`

func scanAdjustment(
	scanner interface{ Scan(...any) error },
) (*mra.InpatientChargeAdjustmentDTO, error) {
	item := &mra.InpatientChargeAdjustmentDTO{}
	var evidence []byte
	err := scanner.Scan(&item.AdjustmentId, &item.EncounterNo, &item.PatientId,
		&item.ChargeId, &item.AdjustmentType, &item.AdjustmentValue,
		&item.OriginalAmountCents, &item.AdjustmentCents, &item.FinalAmountCents,
		&item.Status, &item.Reason, &evidence, &item.ApprovalId,
		&item.RequestedBy, &item.ApprovedBy, &item.CreatedAtMs)
	item.EvidenceJson = string(evidence)
	return item, err
}

func validAdjustment(input AdjustmentInput) bool {
	if !validID(input.PatientID) || !validID(input.EncounterNo) ||
		!validID(input.ChargeID) || !validID(input.ApprovalID) ||
		!validID(input.RequestID) || !validID(input.RequestedBy) ||
		!validID(input.ApprovedBy) || input.RequestedBy == input.ApprovedBy ||
		strings.TrimSpace(input.Reason) == "" ||
		len([]rune(input.Reason)) > 500 || !json.Valid([]byte(input.EvidenceJSON)) {
		return false
	}
	switch input.AdjustmentType {
	case "FIXED_DELTA":
		return input.AdjustmentValue != 0
	case "PERCENT_BASIS_POINTS":
		return input.AdjustmentValue >= -10_000 &&
			input.AdjustmentValue <= 10_000 && input.AdjustmentValue != 0
	case "FINAL_AMOUNT":
		return input.AdjustmentValue >= 0
	default:
		return false
	}
}

func sameAdjustment(
	existing *mra.InpatientChargeAdjustmentDTO, input AdjustmentInput,
) bool {
	return existing.EncounterNo == input.EncounterNo &&
		existing.PatientId == input.PatientID &&
		existing.ChargeId == input.ChargeID &&
		existing.AdjustmentType == input.AdjustmentType &&
		existing.AdjustmentValue == input.AdjustmentValue &&
		existing.Reason == strings.TrimSpace(input.Reason) &&
		existing.EvidenceJson == input.EvidenceJSON &&
		existing.ApprovalId == input.ApprovalID &&
		existing.RequestedBy == input.RequestedBy &&
		existing.ApprovedBy == input.ApprovedBy
}

func calculateAdjustment(
	original, prior int64, adjustmentType string, value int64,
) (delta, final int64, err error) {
	current := original + prior
	if current < 0 {
		return 0, 0, errno.ErrInternal.WithMsg("stored charge adjustment total is negative")
	}
	switch adjustmentType {
	case "FIXED_DELTA":
		delta = value
	case "PERCENT_BASIS_POINTS":
		if original > 0 && value > 0 && original > math.MaxInt64/value ||
			original > 0 && value < 0 && original > math.MaxInt64/(-value) {
			return 0, 0, errno.ErrInvalidParam.WithMsg("adjustment amount overflow")
		}
		delta = original * value / 10_000
	case "FINAL_AMOUNT":
		delta = value - current
	default:
		return 0, 0, errno.ErrInvalidParam
	}
	if delta == 0 {
		return 0, 0, errno.ErrInvalidParam.WithMsg("adjustment does not change the charge")
	}
	if delta > 0 && current > math.MaxInt64-delta ||
		delta < 0 && current < math.MinInt64-delta {
		return 0, 0, errno.ErrInvalidParam.WithMsg("adjustment amount overflow")
	}
	final = current + delta
	if final < 0 {
		return 0, 0, errno.ErrInvalidParam.WithMsg("adjustment would make charge negative")
	}
	return delta, final, nil
}

func (s *Service) CreateAdjustment(
	ctx context.Context, input AdjustmentInput,
) (*mra.InpatientChargeAdjustmentDTO, error) {
	if !validAdjustment(input) {
		return nil, errno.ErrInvalidParam
	}
	var result *mra.InpatientChargeAdjustmentDTO
	err := withTx(ctx, s.db, func(tx *sql.Tx) error {
		existing, err := scanAdjustment(tx.QueryRowContext(ctx,
			adjustmentSelect+" WHERE request_id=?", input.RequestID))
		if err == nil {
			if !sameAdjustment(existing, input) {
				return errno.ErrSessionBusy.WithMsg(
					"inpatient adjustment request payload mismatch",
				)
			}
			result = existing
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		charge, err := scanCharge(tx.QueryRowContext(ctx,
			chargeSelect+" WHERE charge_id=? AND encounter_no=? AND patient_id=?",
			input.ChargeID, input.EncounterNo, input.PatientID))
		if errors.Is(err, sql.ErrNoRows) {
			return errno.ErrNotFound
		}
		if err != nil {
			return err
		}
		if charge.DTO.Status != "ACTIVE" {
			return errno.ErrInvalidParam.WithMsg("only active charges can be adjusted")
		}
		var prior int64
		if err = tx.QueryRowContext(ctx, `SELECT COALESCE(SUM(adjustment_cents),0)
 FROM inpatient_charge_adjustments WHERE charge_id=? AND status='APPLIED'`,
			input.ChargeID).Scan(&prior); err != nil {
			return err
		}
		delta, final, err := calculateAdjustment(
			charge.DTO.AmountCents, prior, input.AdjustmentType,
			input.AdjustmentValue,
		)
		if err != nil {
			return err
		}
		stamp := s.nowMS()
		result = &mra.InpatientChargeAdjustmentDTO{
			AdjustmentId: s.id("ADJ_"), EncounterNo: input.EncounterNo,
			PatientId: input.PatientID, ChargeId: input.ChargeID,
			AdjustmentType:      input.AdjustmentType,
			AdjustmentValue:     input.AdjustmentValue,
			OriginalAmountCents: charge.DTO.AmountCents,
			AdjustmentCents:     delta, FinalAmountCents: final,
			Status: "APPLIED", Reason: strings.TrimSpace(input.Reason),
			EvidenceJson: input.EvidenceJSON, ApprovalId: input.ApprovalID,
			RequestedBy: input.RequestedBy, ApprovedBy: input.ApprovedBy,
			CreatedAtMs: stamp,
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO inpatient_charge_adjustments
 (adjustment_id,encounter_no,patient_id,charge_id,adjustment_type,adjustment_value,
 original_amount_cents,adjustment_cents,final_amount_cents,status,reason,evidence_json,
 approval_id,request_id,requested_by,approved_by,created_at_ms)
 VALUES(?,?,?,?,?,?,?,?,?,'APPLIED',?,?,?,?,?,?,?)`,
			result.AdjustmentId, result.EncounterNo, result.PatientId,
			result.ChargeId, result.AdjustmentType, result.AdjustmentValue,
			result.OriginalAmountCents, result.AdjustmentCents,
			result.FinalAmountCents, result.Reason, []byte(result.EvidenceJson),
			result.ApprovalId, input.RequestID, result.RequestedBy,
			result.ApprovedBy, result.CreatedAtMs); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE inpatient_settlements
 SET status='INVALIDATED',updated_at_ms=?
 WHERE encounter_no=? AND patient_id=? AND status='PRE_SETTLED'`,
			stamp, input.EncounterNo, input.PatientID)
		return err
	})
	if err != nil {
		return nil, report(err)
	}
	if err = s.cancelInvalidatedOrders(ctx, input.PatientID, input.EncounterNo); err != nil {
		return nil, err
	}
	return result, nil
}

func (s *Service) listAdjustments(
	ctx context.Context, patientID, encounterNo string, limit, offset int32,
) ([]*mra.InpatientChargeAdjustmentDTO, error) {
	rows, err := s.db.QueryContext(ctx, adjustmentSelect+`
 WHERE patient_id=? AND (?='' OR encounter_no=?)
 ORDER BY created_at_ms DESC,adjustment_id DESC LIMIT ? OFFSET ?`,
		patientID, encounterNo, encounterNo, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*mra.InpatientChargeAdjustmentDTO{}
	for rows.Next() {
		item, err := scanAdjustment(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}
