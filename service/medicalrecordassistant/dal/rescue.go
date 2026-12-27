package dal

import (
	"context"
	"encoding/json"

	"github.com/jmoiron/sqlx"
	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/dbx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

func (s *Store) AppendInpatientRescue(
	ctx context.Context, recordID string, occurredAtMS int64, participantIDs []string,
	contentJSON string, expectedVersion int64, actorID, requestID string,
) (*mra.InpatientRecordDTO, error) {
	now := s.now().UnixMilli()
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		if applied, err := s.operationApplied(ctx, tx, requestID,
			"RESCUE_ENTRY_APPEND", recordID); err != nil {
			return err
		} else if applied {
			return nil
		}
		var row inpatientRecordRow
		if err := sqlx.GetContext(ctx, tx, &row, inpatientRecordSelect+
			" WHERE record_id=? FOR UPDATE", recordID); err != nil {
			return notFound(err)
		}
		if row.ResourceType != "RESCUE" {
			return errno.ErrInvalidParam.WithMsg("record is not a rescue")
		}
		if row.Status != "IN_PROGRESS" {
			return errno.ErrInvalidParam.WithMsg("rescue is not in progress")
		}
		if row.RowVersion != expectedVersion {
			return errno.ErrSessionBusy.WithMsg("rescue version conflict")
		}
		data := map[string]any{}
		if err := json.Unmarshal(row.DataJSON, &data); err != nil {
			return err
		}
		var content any
		if err := json.Unmarshal([]byte(contentJSON), &content); err != nil {
			return errno.ErrInvalidParam.WithMsg("rescue content must be valid JSON")
		}
		entries := []any{}
		if existing, ok := data["entries"].([]any); ok {
			entries = existing
		}
		entry := map[string]any{
			"entry_id": newID("RESENT_"), "occurred_at_ms": occurredAtMS,
			"recorded_at_ms": now, "participant_ids": participantIDs,
			"content": content, "recorded_by": actorID,
		}
		entries = append(entries, entry)
		data["entries"] = entries
		raw, err := json.Marshal(data)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE inpatient_records SET data_json=?,
 row_version=row_version+1,updated_at_ms=? WHERE record_id=? AND row_version=?`,
			raw, now, recordID, expectedVersion); err != nil {
			return err
		}
		if err := s.lifecycleEvent(ctx, tx, "RESCUE", recordID, "ENTRY_APPENDED",
			map[string]any{
				"entry_id": entry["entry_id"], "occurred_at_ms": occurredAtMS,
				"recorded_at_ms": now, "participant_ids": participantIDs,
			}, occurredAtMS, now, actorID, requestID); err != nil {
			return err
		}
		return s.audit(ctx, tx, actorID, "RESCUE_ENTRY_APPEND", "rescue",
			recordID, requestID, map[string]any{
				"occurred_at_ms": occurredAtMS, "recorded_at_ms": now,
				"participant_ids": participantIDs, "version": expectedVersion + 1,
			}, now)
	})
	if err != nil {
		return nil, err
	}
	return s.GetInpatientRecord(ctx, recordID)
}
