package dal

import (
	"context"
	"encoding/json"

	"github.com/jmoiron/sqlx"
	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/dbx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

func (s *Store) AppendInpatientMDTOpinion(
	ctx context.Context, recordID, opinion, recommendation string,
	expectedVersion int64, actorID, requestID string,
) (*mra.InpatientRecordDTO, error) {
	now := s.now().UnixMilli()
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		if applied, err := s.operationApplied(ctx, tx, requestID,
			"INPATIENT_MDT_OPINION_APPEND", recordID); err != nil {
			return err
		} else if applied {
			return nil
		}
		var row inpatientRecordRow
		if err := sqlx.GetContext(ctx, tx, &row, inpatientRecordSelect+
			" WHERE record_id=? FOR UPDATE", recordID); err != nil {
			return notFound(err)
		}
		if row.ResourceType != "MDT" || row.Status != "IN_PROGRESS" {
			return errno.ErrInvalidParam.WithMsg("MDT record is not in progress")
		}
		if row.RowVersion != expectedVersion {
			return errno.ErrSessionBusy.WithMsg("MDT version conflict")
		}
		data := map[string]any{}
		if err := json.Unmarshal(row.DataJSON, &data); err != nil {
			return err
		}
		opinions := []any{}
		if existing, ok := data["opinions"].([]any); ok {
			opinions = existing
		}
		for _, raw := range opinions {
			entry, _ := raw.(map[string]any)
			if stringValue(entry["author_id"]) == actorID {
				return errno.ErrSessionBusy.WithMsg(
					"MDT member already submitted an opinion",
				)
			}
		}
		entryID := newID("MDTOP_")
		opinions = append(opinions, map[string]any{
			"opinion_id": entryID, "author_id": actorID, "opinion": opinion,
			"recommendation": recommendation, "recorded_at_ms": now,
		})
		data["opinions"] = opinions
		raw, err := json.Marshal(data)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE inpatient_records SET data_json=?,
 row_version=row_version+1,updated_at_ms=? WHERE record_id=? AND row_version=?`,
			raw, now, recordID, expectedVersion); err != nil {
			return err
		}
		if err := s.lifecycleEvent(ctx, tx, "MDT", recordID, "OPINION_RECORDED",
			map[string]any{
				"opinion_id": entryID, "author_id": actorID, "recorded_at_ms": now,
			}, now, now, actorID, requestID); err != nil {
			return err
		}
		return s.audit(ctx, tx, actorID, "INPATIENT_MDT_OPINION_APPEND", "mdt",
			recordID, requestID, map[string]any{
				"author_id": actorID, "version": expectedVersion + 1,
			}, now)
	})
	if err != nil {
		return nil, err
	}
	return s.GetInpatientRecord(ctx, recordID)
}
