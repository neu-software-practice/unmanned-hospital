package dal

import (
	"context"
	"encoding/json"

	"github.com/jmoiron/sqlx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/dbx"
)

func (s *Store) EscalateOverdueConsultationsOnce(ctx context.Context) (bool, error) {
	now := s.now().UnixMilli()
	processed := false
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		rows := []struct {
			RecordId    string `db:"record_id"`
			DataJSON    []byte `db:"data_json"`
			AttendingId string `db:"attending_doctor_id"`
			EncounterNo string `db:"encounter_no"`
			PatientId   string `db:"patient_id"`
			WardId      string `db:"ward_id"`
		}{}
		if err := sqlx.SelectContext(ctx, tx, &rows, `SELECT r.record_id,r.data_json,
 e.attending_doctor_id,r.encounter_no,r.patient_id,r.ward_id
 FROM inpatient_records r JOIN inpatient_encounters e ON e.encounter_no=r.encounter_no
 WHERE r.resource_type='CLINICAL_REQUEST' AND r.status IN ('REQUESTED','ACCEPTED')
 AND JSON_UNQUOTE(JSON_EXTRACT(r.data_json,'$.request_kind'))='CONSULT'
 AND CAST(JSON_UNQUOTE(JSON_EXTRACT(r.data_json,'$.expected_due_at_ms')) AS SIGNED)<=?
 AND JSON_EXTRACT(r.data_json,'$.escalated_at_ms') IS NULL
 ORDER BY r.effective_at_ms LIMIT 100 FOR UPDATE`, now); err != nil {
			return err
		}
		for _, row := range rows {
			data := map[string]any{}
			if err := json.Unmarshal(row.DataJSON, &data); err != nil {
				return err
			}
			data["escalated_at_ms"] = now
			raw, err := json.Marshal(data)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE inpatient_records SET data_json=?,
 row_version=row_version+1,updated_at_ms=? WHERE record_id=?`, raw, now, row.RecordId); err != nil {
				return err
			}
			recipient := stringValue(data["assigned_doctor_id"])
			if recipient == "" {
				recipient = row.AttendingId
			}
			if recipient != "" {
				if err := createNotificationTx(ctx, tx, recipient, "DOCTOR", row.WardId,
					row.EncounterNo, row.PatientId, "CONSULTATION", row.RecordId,
					"会诊响应超时，请立即处理", "CRITICAL", now,
					map[string]any{
						"target_department": data["target_department"],
						"urgency":           data["urgency"], "expected_due_at_ms": data["expected_due_at_ms"],
					}, "CONSULT_ESCALATION:"+row.RecordId, now); err != nil {
					return err
				}
			}
			if err := s.lifecycleEvent(ctx, tx, "CLINICAL_REQUEST", row.RecordId,
				"ESCALATED", map[string]any{
					"recipient_id": recipient, "expected_due_at_ms": data["expected_due_at_ms"],
				}, now, now, "SYSTEM_CONSULT_ESCALATION",
				"CONSULT_ESCALATION:"+row.RecordId); err != nil {
				return err
			}
			processed = true
		}
		return nil
	})
	return processed, err
}
