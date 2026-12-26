package dal

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/jmoiron/sqlx"
	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/dbx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

func (s *Store) CreateInpatientCorrection(
	ctx context.Context, item *mra.InpatientRecordDTO, correctionType string,
	secondaryActorID, actorID, requestID string,
) (*mra.InpatientRecordDTO, *mra.EncounterDTO, error) {
	if existing, err := s.inpatientRecordByRequest(ctx, requestID); err == nil {
		encounter, getErr := s.GetEncounter(ctx, existing.EncounterNo)
		return existing, encounter, getErr
	} else if !errors.Is(err, errno.ErrNotFound) {
		return nil, nil, err
	}
	now := s.now().UnixMilli()
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		encounter, err := getEncounterBy(ctx, tx, "encounter_no=?", item.EncounterNo, true)
		if err != nil {
			return notFound(err)
		}
		data := map[string]any{}
		if err := json.Unmarshal([]byte(item.DataJson), &data); err != nil {
			return errno.ErrInvalidParam.WithMsg("correction data must be a JSON object")
		}
		data["correction_type"] = correctionType
		data["secondary_actor_id"] = secondaryActorID
		data["corrected_at_ms"] = now
		if correctionType == "WRONG_ADMISSION" {
			if encounter.Status != "ADMITTED" && encounter.Status != "IN_HOSPITAL" &&
				encounter.Status != "DISCHARGE_PENDING" {
				return errno.ErrInvalidParam.WithMsg("only active admission can be corrected")
			}
			var activeCharges int64
			if err := tx.GetContext(ctx, &activeCharges, `SELECT COALESCE(SUM(amount_cents),0)
 FROM inpatient_records WHERE encounter_no=? AND resource_type='CHARGE' AND status='ACTIVE'`,
				encounter.EncounterNo); err != nil {
				return err
			}
			financeHandled, _ := data["finance_handled"].(bool)
			if activeCharges > 0 && !financeHandled {
				return errno.ErrInvalidParam.WithMsg(
					"wrong admission correction with active charges requires finance_handled=true",
				)
			}
			if _, err := tx.ExecContext(ctx, `UPDATE inpatient_encounters SET
 status='CANCELLED_ADMISSION',version=version+1,active_bed_slot=NULL,active_case_slot=NULL,
 updated_at_ms=? WHERE encounter_no=? AND version=?`,
				now, encounter.EncounterNo, encounter.Version); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE beds SET status='CLEANING',
 version=version+1,updated_at_ms=? WHERE bed_id=?`, now, encounter.BedId); err != nil {
				return err
			}
			if err := createBedCleaningTaskTx(ctx, tx, encounter.BedId, encounter.WardId,
				encounter.EncounterNo, "错误入院更正后清洁", actorID, requestID, now, newID); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE bed_occupancy_history SET ended_at_ms=?
 WHERE encounter_no=? AND bed_id=? AND ended_at_ms=0`, now, encounter.EncounterNo, encounter.BedId); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE nursing_tasks SET status='CANCELLED',
 result_json=JSON_SET(result_json,'$.auto_cancel_reason','wrong admission corrected'),
 row_version=row_version+1,updated_at_ms=? WHERE encounter_no=?
 AND status IN ('PENDING','IN_PROGRESS')`, now, encounter.EncounterNo); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE inpatient_records SET status='STOPPED',
 row_version=row_version+1,updated_at_ms=? WHERE encounter_no=? AND resource_type IN
 ('ORDER','ORDER_GROUP','ORDER_SET','MEDICATION_ORDER','MEDICATION_ADMINISTRATION',
 'CLINICAL_REQUEST','SPECIMEN') AND status NOT IN
 ('COMPLETED','STOPPED','CANCELLED','CLOSED','REJECTED')`, now, encounter.EncounterNo); err != nil {
				return err
			}
			data["resulting_encounter_status"] = "CANCELLED_ADMISSION"
		}
		targetRecordID, _ := data["target_record_id"].(string)
		if targetRecordID != "" {
			var target inpatientRecordRow
			if err := sqlx.GetContext(ctx, tx, &target, inpatientRecordSelect+
				" WHERE record_id=? FOR UPDATE", targetRecordID); err != nil {
				return notFound(err)
			}
			if target.EncounterNo != "" && target.EncounterNo != encounter.EncounterNo {
				return errno.ErrInvalidParam.WithMsg("correction target belongs to another encounter")
			}
			data["target_snapshot_json"] = json.RawMessage(target.DataJSON)
			data["target_status"] = target.Status
			data["target_version"] = target.RowVersion
		}
		raw, err := json.Marshal(data)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO inpatient_records
 (record_id,resource_type,business_no,encounter_no,patient_id,ward_id,status,row_version,
 priority,source_type,source_id,effective_at_ms,amount_cents,data_json,request_id,
 dedupe_key,created_by,created_at_ms,updated_at_ms)
 VALUES(?,?,?,?,?,?, 'COMPLETED',1,'URGENT','ENCOUNTER',?,?,0,?,?,?,?,?,?)`,
			item.RecordId, "CORRECTION", strings.TrimSpace(item.BusinessNo),
			encounter.EncounterNo, encounter.PatientId, encounter.WardId,
			encounter.EncounterNo, now, raw, requestID, "CORRECTION:"+item.RecordId,
			actorID, now, now); err != nil {
			return duplicateConflict(err, "correction request already applied")
		}
		if err := s.lifecycleEvent(ctx, tx, "ENCOUNTER", encounter.EncounterNo,
			"CORRECTED", map[string]any{
				"correction_type": correctionType, "correction_record_id": item.RecordId,
				"secondary_actor_id": secondaryActorID,
			}, now, now, actorID, requestID); err != nil {
			return err
		}
		return s.audit(ctx, tx, actorID, "INPATIENT_CORRECTION", "encounter",
			encounter.EncounterNo, requestID, map[string]any{
				"correction_type": correctionType, "record_id": item.RecordId,
				"target_record_id": targetRecordID, "secondary_actor_id": secondaryActorID,
			}, now)
	})
	if err != nil {
		return nil, nil, err
	}
	record, err := s.GetInpatientRecord(ctx, item.RecordId)
	if err != nil {
		return nil, nil, err
	}
	encounter, err := s.GetEncounter(ctx, item.EncounterNo)
	if err != nil {
		return nil, nil, err
	}
	return record, encounter, nil
}
