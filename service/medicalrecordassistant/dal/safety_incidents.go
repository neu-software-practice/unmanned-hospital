package dal

import (
	"context"
	"strings"

	"github.com/jmoiron/sqlx"
	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/dbx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

func (s *Store) InvestigateInpatientSafetyIncident(
	ctx context.Context, recordID, updatedDataJSON string, correctiveActions []string,
	dueAtMS int64, actorID, secondaryActorID, requestID string,
) (*mra.InpatientRecordDTO, []string, error) {
	now := s.now().UnixMilli()
	followUpIDs := []string{}
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		if applied, err := s.operationApplied(ctx, tx, requestID,
			"INPATIENT_SAFETY_INVESTIGATION", recordID); err != nil {
			return err
		} else if applied {
			return nil
		}
		var incident inpatientRecordRow
		if err := sqlx.GetContext(ctx, tx, &incident, inpatientRecordSelect+
			" WHERE record_id=? FOR UPDATE", recordID); err != nil {
			return notFound(err)
		}
		if incident.ResourceType != "ADVERSE_EVENT" &&
			incident.ResourceType != "OCCUPATIONAL_EXPOSURE" {
			return errno.ErrInvalidParam.WithMsg("record is not a safety incident")
		}
		if incident.Status != "OPEN" && incident.Status != "ACKNOWLEDGED" &&
			incident.Status != "ESCALATED" {
			return errno.ErrInvalidParam.WithMsg("safety incident cannot be investigated in current state")
		}
		if _, err := tx.ExecContext(ctx, `UPDATE inpatient_records
 SET status='RESOLVED',data_json=?,row_version=row_version+1,updated_at_ms=?
 WHERE record_id=? AND row_version=?`,
			[]byte(updatedDataJSON), now, recordID, incident.RowVersion); err != nil {
			return err
		}
		for _, action := range correctiveActions {
			action = strings.TrimSpace(action)
			if action == "" {
				continue
			}
			hash := shortHash(recordID + ":" + action)
			followUpID := "IREC_FUP_" + hash
			data, err := jsonValue(map[string]any{
				"kind": "SAFETY_CORRECTIVE_ACTION", "incident_record_id": recordID,
				"action": action, "due_at_ms": dueAtMS, "status": "PLANNED",
				"secondary_actor_id": secondaryActorID,
			})
			if err != nil {
				return err
			}
			requestKey := "INCIDENT:" + hash
			_, err = tx.ExecContext(ctx, `INSERT INTO inpatient_records
 (record_id,resource_type,business_no,encounter_no,patient_id,ward_id,status,row_version,
 priority,source_type,source_id,effective_at_ms,amount_cents,data_json,request_id,
 dedupe_key,created_by,created_at_ms,updated_at_ms)
 VALUES(?,?,?,?,?,?, 'PLANNED',1,'NORMAL','ADVERSE_EVENT',?,?,0,?,?,?,?,?,?)`,
				followUpID, "FOLLOW_UP", "CORR_"+hash, incident.EncounterNo,
				incident.PatientId, incident.WardId, recordID, dueAtMS,
				data, requestKey, "CORRECTIVE:"+hash, actorID, now, now)
			if err != nil && !dbx.IsDuplicate(err) {
				return err
			}
			followUpIDs = append(followUpIDs, followUpID)
		}
		if err := s.lifecycleEvent(ctx, tx, incident.ResourceType, recordID,
			"INVESTIGATED", map[string]any{
				"status": "RESOLVED", "corrective_action_count": len(followUpIDs),
				"due_at_ms": dueAtMS, "secondary_actor_id": secondaryActorID,
			}, now, now, actorID, requestID); err != nil {
			return err
		}
		return s.audit(ctx, tx, actorID, "INPATIENT_SAFETY_INVESTIGATION",
			incident.ResourceType, recordID, requestID, map[string]any{
				"from": incident.Status, "to": "RESOLVED",
				"corrective_action_count": len(followUpIDs),
				"secondary_actor_id":      secondaryActorID,
			}, now)
	})
	if err != nil {
		return nil, nil, err
	}
	record, err := s.GetInpatientRecord(ctx, recordID)
	if err != nil {
		return nil, nil, err
	}
	return record, followUpIDs, nil
}
