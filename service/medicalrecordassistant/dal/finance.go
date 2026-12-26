package dal

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jmoiron/sqlx"
	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/dbx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

func (s *Store) CreateInpatientSettlement(
	ctx context.Context, item *mra.InpatientRecordDTO, actorID, requestID string,
) (*mra.InpatientRecordDTO, error) {
	if existing, err := s.inpatientRecordByRequest(ctx, requestID); err == nil {
		return existing, nil
	} else if !errors.Is(err, errno.ErrNotFound) {
		return nil, err
	}
	now := s.now().UnixMilli()
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		encounter, err := getEncounterBy(ctx, tx, "encounter_no=?", item.EncounterNo, true)
		if err != nil {
			return notFound(err)
		}
		var charges []inpatientRecordRow
		if err := sqlx.SelectContext(ctx, tx, &charges, inpatientRecordSelect+` WHERE
 encounter_no=? AND resource_type='CHARGE' AND status='ACTIVE'
 ORDER BY created_at_ms,record_id FOR UPDATE`, item.EncounterNo); err != nil {
			return err
		}
		var total int64
		snapshots := make([]map[string]any, 0, len(charges))
		for _, charge := range charges {
			total += charge.AmountCents
			snapshots = append(snapshots, map[string]any{
				"record_id": charge.RecordId, "business_no": charge.BusinessNo,
				"amount_cents": charge.AmountCents, "source_type": charge.SourceType,
				"source_id": charge.SourceId, "version": charge.RowVersion,
			})
		}
		if total <= 0 {
			return errno.ErrInvalidParam.WithMsg("encounter has no active charges")
		}
		raw, err := jsonValue(map[string]any{
			"charge_total_cents": total, "charges": snapshots,
			"captured_at_ms": now,
		})
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO inpatient_records
 (record_id,resource_type,business_no,encounter_no,patient_id,ward_id,status,row_version,
 priority,source_type,source_id,effective_at_ms,amount_cents,data_json,request_id,
 dedupe_key,created_by,created_at_ms,updated_at_ms)
 VALUES(?,?,?,?,?,?, 'OPEN',1,'NORMAL','ENCOUNTER',?,?,?,?,?,?,?,?,?)`,
			item.RecordId, "SETTLEMENT", item.BusinessNo, encounter.EncounterNo,
			encounter.PatientId, encounter.WardId, encounter.EncounterNo, now, total,
			raw, requestID, "SETTLEMENT:"+encounter.EncounterNo+":"+item.RecordId,
			actorID, now, now); err != nil {
			return duplicateConflict(err, "settlement request already applied")
		}
		return s.audit(ctx, tx, actorID, "INPATIENT_SETTLEMENT_CREATE", "settlement",
			item.RecordId, requestID, map[string]any{
				"encounter_no": encounter.EncounterNo, "charge_total_cents": total,
				"charge_count": len(charges),
			}, now)
	})
	if err != nil {
		if existing, getErr := s.inpatientRecordByRequest(ctx, requestID); getErr == nil {
			return existing, nil
		}
		return nil, err
	}
	return s.GetInpatientRecord(ctx, item.RecordId)
}

func (s *Store) CreateInpatientFinancialTransaction(
	ctx context.Context, item *mra.InpatientRecordDTO, actorID, secondaryActorID, requestID string,
) (*mra.InpatientRecordDTO, error) {
	if existing, err := s.inpatientRecordByRequest(ctx, requestID); err == nil {
		return existing, nil
	} else if !errors.Is(err, errno.ErrNotFound) {
		return nil, err
	}
	now := s.now().UnixMilli()
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		var source inpatientRecordRow
		if err := sqlx.GetContext(ctx, tx, &source, inpatientRecordSelect+
			" WHERE record_id=? FOR UPDATE", item.SourceId); err != nil {
			return notFound(err)
		}
		switch item.ResourceType {
		case "PAYMENT":
			if source.ResourceType != "SETTLEMENT" ||
				(source.Status != "PRE_SETTLED" && source.Status != "SETTLED") {
				return errno.ErrInvalidParam.WithMsg("payment requires an effective settlement")
			}
			succeeded, pending, err := settlementPaymentTotalsTx(ctx, tx, source.RecordId)
			if err != nil {
				return err
			}
			refunded, pendingRefunds, err := settlementRefundTotalsTx(ctx, tx, source.RecordId)
			if err != nil {
				return err
			}
			netPaid := succeeded - refunded
			available := source.AmountCents - netPaid - pending
			if pendingRefunds > 0 {
				available += pendingRefunds
			}
			if item.AmountCents <= 0 || item.AmountCents > available {
				return errno.ErrInvalidParam.WithMsg("payment exceeds outstanding inpatient balance")
			}
		case "REFUND":
			if source.ResourceType != "PAYMENT" || source.Status != "SUCCEEDED" {
				return errno.ErrInvalidParam.WithMsg("refund requires a succeeded payment")
			}
			var settlementID string
			if err := tx.GetContext(ctx, &settlementID, `SELECT source_id FROM inpatient_records
 WHERE record_id=? AND source_type='SETTLEMENT'`, source.RecordId); err != nil {
				return errno.ErrInvalidParam.WithMsg("payment is not linked to a settlement")
			}
			var lockedSettlement string
			if err := tx.GetContext(ctx, &lockedSettlement, `SELECT record_id FROM inpatient_records
 WHERE record_id=? FOR UPDATE`, settlementID); err != nil {
				return notFound(err)
			}
			succeeded, pendingRefunds, err := settlementRefundTotalsTx(ctx, tx, settlementID)
			if err != nil {
				return err
			}
			totalPaid, _, err := settlementPaymentTotalsTx(ctx, tx, settlementID)
			if err != nil {
				return err
			}
			available := totalPaid - succeeded - pendingRefunds
			if item.AmountCents <= 0 || item.AmountCents > available {
				return errno.ErrInvalidParam.WithMsg("refund exceeds refundable inpatient amount")
			}
		default:
			return errno.ErrInvalidParam.WithMsg("unsupported financial transaction type")
		}
		data := map[string]any{}
		_ = json.Unmarshal([]byte(item.DataJson), &data)
		data["source_record_id"] = source.RecordId
		data["source_type"] = source.ResourceType
		data["secondary_actor_id"] = secondaryActorID
		raw, err := json.Marshal(data)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO inpatient_records
 (record_id,resource_type,business_no,encounter_no,patient_id,ward_id,status,row_version,
 priority,source_type,source_id,effective_at_ms,amount_cents,data_json,request_id,
 dedupe_key,created_by,created_at_ms,updated_at_ms)
 VALUES(?,?,?,?,?,?, 'PENDING',1,'NORMAL',?,?,?,?,?,?,?,?,?,?)`,
			item.RecordId, item.ResourceType, item.BusinessNo, source.EncounterNo,
			source.PatientId, source.WardId, source.ResourceType, source.RecordId,
			now, item.AmountCents, raw, requestID, "FINANCE:"+item.RecordId,
			actorID, now, now); err != nil {
			return duplicateConflict(err, "financial transaction request already applied")
		}
		return s.audit(ctx, tx, actorID, "INPATIENT_FINANCE_TRANSACTION_CREATE",
			item.ResourceType, item.RecordId, requestID, map[string]any{
				"source_record_id": source.RecordId, "amount_cents": item.AmountCents,
				"secondary_actor_id": secondaryActorID,
			}, now)
	})
	if err != nil {
		if existing, getErr := s.inpatientRecordByRequest(ctx, requestID); getErr == nil {
			return existing, nil
		}
		return nil, err
	}
	return s.GetInpatientRecord(ctx, item.RecordId)
}

func settlementPaymentTotalsTx(
	ctx context.Context, tx *sqlx.Tx, settlementID string,
) (succeeded, pending int64, err error) {
	err = tx.QueryRowContext(ctx, `SELECT
 COALESCE(SUM(CASE WHEN status='SUCCEEDED' THEN amount_cents ELSE 0 END),0),
 COALESCE(SUM(CASE WHEN status IN ('PENDING','UNKNOWN') THEN amount_cents ELSE 0 END),0)
 FROM inpatient_records WHERE resource_type='PAYMENT'
 AND source_type='SETTLEMENT' AND source_id=?`, settlementID).Scan(&succeeded, &pending)
	return succeeded, pending, err
}

func settlementRefundTotalsTx(
	ctx context.Context, tx *sqlx.Tx, settlementID string,
) (succeeded, pending int64, err error) {
	err = tx.QueryRowContext(ctx, `SELECT
 COALESCE(SUM(CASE WHEN r.status='SUCCEEDED' THEN r.amount_cents ELSE 0 END),0),
 COALESCE(SUM(CASE WHEN r.status IN ('PENDING','UNKNOWN') THEN r.amount_cents ELSE 0 END),0)
 FROM inpatient_records r JOIN inpatient_records p ON p.record_id=r.source_id
 WHERE r.resource_type='REFUND' AND r.source_type='PAYMENT'
 AND p.resource_type='PAYMENT' AND p.source_type='SETTLEMENT' AND p.source_id=?`,
		settlementID).Scan(&succeeded, &pending)
	return succeeded, pending, err
}

func (s *Store) CompleteInpatientFinancialTransaction(
	ctx context.Context, transactionID, nextStatus, reason, externalTransactionID,
	actorID, requestID string,
) (*mra.InpatientRecordDTO, error) {
	now := s.now().UnixMilli()
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		if applied, err := s.operationApplied(ctx, tx, requestID,
			"INPATIENT_FINANCE_TRANSACTION_COMPLETE", transactionID); err != nil {
			return err
		} else if applied {
			return nil
		}
		var row inpatientRecordRow
		if err := sqlx.GetContext(ctx, tx, &row, inpatientRecordSelect+
			" WHERE record_id=? FOR UPDATE", transactionID); err != nil {
			return notFound(err)
		}
		if row.ResourceType != "PAYMENT" && row.ResourceType != "REFUND" {
			return errno.ErrInvalidParam.WithMsg("record is not a financial transaction")
		}
		if row.Status != "PENDING" && row.Status != "UNKNOWN" {
			if row.Status == nextStatus {
				return nil
			}
			return errno.ErrInvalidParam.WithMsg("financial transaction is already terminal")
		}
		data := map[string]any{}
		_ = json.Unmarshal(row.DataJSON, &data)
		data["result"] = map[string]any{
			"status": nextStatus, "external_transaction_id": externalTransactionID,
			"reason": reason, "completed_at_ms": now,
		}
		raw, err := json.Marshal(data)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE inpatient_records SET status=?,data_json=?,
 row_version=row_version+1,updated_at_ms=? WHERE record_id=? AND row_version=?`,
			nextStatus, raw, now, transactionID, row.RowVersion); err != nil {
			return err
		}
		return s.audit(ctx, tx, actorID, "INPATIENT_FINANCE_TRANSACTION_COMPLETE",
			row.ResourceType, transactionID, requestID, map[string]any{
				"from": row.Status, "to": nextStatus,
				"external_transaction_id": externalTransactionID, "reason": reason,
			}, now)
	})
	if err != nil {
		return nil, err
	}
	return s.GetInpatientRecord(ctx, transactionID)
}
