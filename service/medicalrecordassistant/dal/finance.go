package dal

import (
	"context"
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
