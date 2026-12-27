package dal

import (
	"context"

	"github.com/jmoiron/sqlx"
	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/dbx"
)

func (s *Store) CreateInpatientRecordBatch(
	ctx context.Context,
	items []*mra.InpatientRecordDTO, statuses, requestIDs []string,
	actorID string,
) ([]*mra.InpatientRecordDTO, error) {
	now := s.now().UnixMilli()
	var patientID, wardID string
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		if len(items) > 0 {
			encounter, err := getEncounterBy(ctx, tx, "encounter_no=?",
				items[0].EncounterNo, true)
			if err != nil {
				return notFound(err)
			}
			patientID, wardID = encounter.PatientId, encounter.WardId
		}
		for index, item := range items {
			if _, err := tx.ExecContext(ctx, `INSERT INTO inpatient_records
 (record_id,resource_type,business_no,encounter_no,patient_id,ward_id,status,
 row_version,priority,source_type,source_id,effective_at_ms,amount_cents,data_json,
 request_id,dedupe_key,created_by,created_at_ms,updated_at_ms)
 VALUES(?,?,?,?,?,?,?,1,?,?,?,?,?,?,?,NULL,?,?,?)`,
				item.RecordId, item.ResourceType, item.BusinessNo, item.EncounterNo,
				patientID, wardID, statuses[index], item.Priority, item.SourceType,
				item.SourceId, item.EffectiveAtMs, item.AmountCents,
				[]byte(item.DataJson), requestIDs[index], actorID, now, now); err != nil {
				return duplicateConflict(err, "order-set application already exists")
			}
			if err := s.lifecycleEvent(ctx, tx, item.ResourceType, item.RecordId,
				"CREATED", map[string]any{
					"business_no": item.BusinessNo, "status": statuses[index],
					"source_type": item.SourceType, "source_id": item.SourceId,
				}, item.EffectiveAtMs, now, actorID, requestIDs[index]); err != nil {
				return err
			}
			if err := s.audit(ctx, tx, actorID, "INPATIENT_RECORD_CREATE",
				item.ResourceType, item.RecordId, requestIDs[index], map[string]any{
					"business_no": item.BusinessNo, "status": statuses[index],
				}, now); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	out := make([]*mra.InpatientRecordDTO, 0, len(items))
	for _, item := range items {
		record, err := s.GetInpatientRecord(ctx, item.RecordId)
		if err != nil {
			return nil, err
		}
		out = append(out, record)
	}
	return out, nil
}
