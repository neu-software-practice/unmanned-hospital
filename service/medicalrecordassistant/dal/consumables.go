package dal

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"

	"github.com/jmoiron/sqlx"
	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/dbx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

func (s *Store) ListConsumableUsage(
	ctx context.Context, patientID, batchNo, serialNo string, limit, offset int32,
) ([]*mra.InpatientRecordDTO, error) {
	query := inpatientRecordSelect + ` WHERE resource_type IN ('CONSUMABLE_USAGE','IMPLANT_USAGE')`
	args := []any{}
	if patientID != "" {
		query += " AND patient_id=?"
		args = append(args, patientID)
	}
	if batchNo != "" {
		query += " AND JSON_UNQUOTE(JSON_EXTRACT(data_json,'$.batch_no'))=?"
		args = append(args, batchNo)
	}
	if serialNo != "" {
		query += " AND JSON_UNQUOTE(JSON_EXTRACT(data_json,'$.serial_no'))=?"
		args = append(args, serialNo)
	}
	query += " ORDER BY effective_at_ms DESC,record_id DESC LIMIT ? OFFSET ?"
	args = append(args, limit, offset)
	var rows []inpatientRecordRow
	if err := sqlx.SelectContext(ctx, s.db, &rows, query, args...); err != nil {
		return nil, err
	}
	out := make([]*mra.InpatientRecordDTO, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.dto())
	}
	return out, nil
}

func (s *Store) RecallConsumableBatch(
	ctx context.Context, batchNo, reason, actorID, requestID string,
) (int32, []string, error) {
	now := s.now().UnixMilli()
	affected := int32(0)
	followUpIDs := []string{}
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		if applied, err := s.operationApplied(ctx, tx, requestID,
			"CONSUMABLE_BATCH_RECALL", batchNo); err != nil {
			return err
		} else if applied {
			return nil
		}
		var usages []inpatientRecordRow
		if err := sqlx.SelectContext(ctx, tx, &usages, inpatientRecordSelect+` WHERE
 resource_type IN ('CONSUMABLE_USAGE','IMPLANT_USAGE') AND status='RECORDED'
 AND JSON_UNQUOTE(JSON_EXTRACT(data_json,'$.batch_no'))=?
 ORDER BY effective_at_ms,record_id FOR UPDATE`, batchNo); err != nil {
			return err
		}
		for _, usage := range usages {
			if _, err := tx.ExecContext(ctx, `UPDATE inpatient_records
 SET status='RECALLED',row_version=row_version+1,updated_at_ms=?
 WHERE record_id=? AND status='RECORDED'`, now, usage.RecordId); err != nil {
				return err
			}
			affected++
			if usage.EncounterNo == "" {
				continue
			}
			followUpID := "IREC_FUP_" + shortHash(batchNo+":"+usage.RecordId)
			followUpData, err := jsonValue(map[string]any{
				"kind": "CONSUMABLE_RECALL_FOLLOW_UP", "batch_no": batchNo,
				"usage_record_id": usage.RecordId, "patient_id": usage.PatientId,
				"encounter_no": usage.EncounterNo, "reason": reason,
				"status": "PLANNED",
			})
			if err != nil {
				return err
			}
			requestKey := "RECALL:" + shortHash(batchNo+":"+usage.RecordId)
			_, err = tx.ExecContext(ctx, `INSERT INTO inpatient_records
 (record_id,resource_type,business_no,encounter_no,patient_id,ward_id,status,row_version,
 priority,source_type,source_id,effective_at_ms,amount_cents,data_json,request_id,
 dedupe_key,created_by,created_at_ms,updated_at_ms)
 VALUES(?,?,?,?,?,?, 'PLANNED',1,'URGENT','CONSUMABLE_USAGE',?,?,0,?,?,?,?,?,?)`,
				followUpID, "FOLLOW_UP", "RECALL_"+shortHash(batchNo+":"+usage.RecordId),
				usage.EncounterNo, usage.PatientId, usage.WardId, usage.RecordId,
				now, followUpData, requestKey, "RECALL:"+shortHash(batchNo+":"+usage.RecordId),
				actorID, now, now)
			if err != nil && !dbx.IsDuplicate(err) {
				return err
			}
			followUpIDs = append(followUpIDs, followUpID)
			if err := s.lifecycleEvent(ctx, tx, "CONSUMABLE_USAGE", usage.RecordId,
				"RECALLED", map[string]any{"batch_no": batchNo, "reason": reason},
				now, now, actorID, requestID); err != nil {
				return err
			}
		}
		return s.audit(ctx, tx, actorID, "CONSUMABLE_BATCH_RECALL", "consumable_batch",
			batchNo, requestID, map[string]any{
				"reason": reason, "affected_count": affected,
				"follow_up_count": len(followUpIDs),
			}, now)
	})
	if dbx.IsDuplicate(err) {
		return 0, nil, errno.ErrSessionBusy.WithMsg("recall request already applied")
	}
	return affected, followUpIDs, err
}

func shortHash(value string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(value)))
	return strings.ToUpper(hex.EncodeToString(sum[:12]))
}
