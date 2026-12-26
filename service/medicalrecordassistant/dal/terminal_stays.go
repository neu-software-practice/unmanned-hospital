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

func (s *Store) TerminateInpatientStay(
	ctx context.Context, item *mra.InpatientRecordDTO, terminalStatus string,
	occurredAtMS int64, actorID, secondaryActorID, requestID string,
) (*mra.EncounterDTO, *mra.InpatientRecordDTO, error) {
	if existing, err := s.inpatientRecordByRequest(ctx, requestID); err == nil {
		encounter, getErr := s.GetEncounter(ctx, existing.EncounterNo)
		return encounter, existing, getErr
	} else if !errors.Is(err, errno.ErrNotFound) {
		return nil, nil, err
	}
	now := s.now().UnixMilli()
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		encounter, err := getEncounterBy(ctx, tx, "encounter_no=?", item.EncounterNo, true)
		if err != nil {
			return notFound(err)
		}
		if encounter.Status != "ADMITTED" && encounter.Status != "IN_HOSPITAL" &&
			encounter.Status != "DISCHARGE_PENDING" {
			return errno.ErrInvalidParam.WithMsg("encounter is not active")
		}
		mergedData, _ := json.Marshal(withTerminalMetadata([]byte(item.DataJson), terminalStatus,
			occurredAtMS, secondaryActorID))
		if _, err := tx.ExecContext(ctx, `UPDATE inpatient_encounters SET status=?,
 discharged_at_ms=?,version=version+1,active_bed_slot=NULL,active_case_slot=NULL,
 updated_at_ms=? WHERE encounter_no=? AND version=?`,
			terminalStatus, occurredAtMS, now, item.EncounterNo, encounter.Version); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE beds SET status='CLEANING',
 version=version+1,updated_at_ms=? WHERE bed_id=?`, now, encounter.BedId); err != nil {
			return err
		}
		if err := createBedCleaningTaskTx(ctx, tx, encounter.BedId, encounter.WardId,
			encounter.EncounterNo, "终末离开住院后清洁", actorID,
			requestID, now, newID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE bed_occupancy_history SET ended_at_ms=?
 WHERE encounter_no=? AND bed_id=? AND ended_at_ms=0`,
			occurredAtMS, encounter.EncounterNo, encounter.BedId); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE nursing_tasks SET status='CANCELLED',
 result_json=JSON_SET(result_json,'$.auto_cancel_reason',?),row_version=row_version+1,
 updated_at_ms=? WHERE encounter_no=? AND status IN ('PENDING','IN_PROGRESS')`,
			"encounter terminated: "+terminalStatus, now, encounter.EncounterNo); err != nil {
			return err
		}
		var activeRows []inpatientRecordRow
		if err := sqlx.SelectContext(ctx, tx, &activeRows, inpatientRecordSelect+` WHERE
 encounter_no=? AND resource_type IN
 ('ORDER','ORDER_GROUP','ORDER_SET','MEDICATION_ORDER','MEDICATION_ADMINISTRATION',
  'CLINICAL_REQUEST','SPECIMEN')
 AND status NOT IN ('COMPLETED','STOPPED','CANCELLED','CLOSED','REJECTED')
 FOR UPDATE`, encounter.EncounterNo); err != nil {
			return err
		}
		for _, row := range activeRows {
			if _, err := tx.ExecContext(ctx, `UPDATE inpatient_records SET status='STOPPED',
 row_version=row_version+1,updated_at_ms=? WHERE record_id=?`, now, row.RecordId); err != nil {
				return err
			}
			if err := s.lifecycleEvent(ctx, tx, row.ResourceType, row.RecordId,
				"AUTO_STOPPED", map[string]any{
					"reason": "encounter terminated: " + terminalStatus,
				}, occurredAtMS, now, "SYSTEM_TERMINATION", requestID+":"+row.RecordId); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO inpatient_records
 (record_id,resource_type,business_no,encounter_no,patient_id,ward_id,status,row_version,
 priority,source_type,source_id,effective_at_ms,amount_cents,data_json,request_id,
 dedupe_key,created_by,created_at_ms,updated_at_ms)
 VALUES(?,?,?,?,?,?, 'COMPLETED',1,'URGENT','ENCOUNTER',?,?,0,?,?,?,?,?,?)`,
			item.RecordId, item.ResourceType, item.BusinessNo, encounter.EncounterNo,
			encounter.PatientId, encounter.WardId, encounter.EncounterNo, occurredAtMS,
			mergedData, requestID, "TERMINATION:"+item.RecordId, actorID,
			now, now); err != nil {
			return duplicateConflict(err, "terminal record request already applied")
		}
		if err := s.event(ctx, tx, encounter.EncounterNo, terminalStatus,
			map[string]any{
				"termination_type": terminalStatus, "reason": stringField(mergedData, "reason"),
				"secondary_actor_id": secondaryActorID, "record_id": item.RecordId,
			}, occurredAtMS, now, actorID, requestID); err != nil {
			return err
		}
		return s.audit(ctx, tx, actorID, "INPATIENT_TERMINATION",
			"encounter", encounter.EncounterNo, requestID, map[string]any{
				"termination_type": terminalStatus, "record_id": item.RecordId,
				"secondary_actor_id":            secondaryActorID,
				"cancelled_task_or_order_count": len(activeRows),
			}, now)
	})
	if err != nil {
		return nil, nil, err
	}
	encounter, err := s.GetEncounter(ctx, item.EncounterNo)
	if err != nil {
		return nil, nil, err
	}
	record, err := s.GetInpatientRecord(ctx, item.RecordId)
	return encounter, record, err
}

func withTerminalMetadata(
	raw []byte, terminalStatus string, occurredAtMS int64, secondaryActorID string,
) map[string]any {
	data := map[string]any{}
	_ = json.Unmarshal(raw, &data)
	data["termination_type"] = terminalStatus
	data["occurred_at_ms"] = occurredAtMS
	data["secondary_actor_id"] = secondaryActorID
	return data
}

func stringField(raw []byte, key string) string {
	data := map[string]any{}
	_ = json.Unmarshal(raw, &data)
	value, _ := data[key].(string)
	return strings.TrimSpace(value)
}
