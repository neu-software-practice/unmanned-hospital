package dal

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/jmoiron/sqlx"
	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/dbx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

func (s *Store) AppendInpatientTransfusionProcess(
	ctx context.Context, recordID string, observedAtMS int64,
	infusionRateMLMin, remainingVolumeML float64, vitalSignsJSON, content string,
	expectedVersion int64, actorID, requestID string,
) (*mra.InpatientRecordDTO, error) {
	now := s.now().UnixMilli()
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		if applied, err := s.operationApplied(ctx, tx, requestID,
			"INPATIENT_TRANSFUSION_PROCESS_APPEND", recordID); err != nil {
			return err
		} else if applied {
			return nil
		}
		var row inpatientRecordRow
		if err := sqlx.GetContext(ctx, tx, &row, inpatientRecordSelect+
			" WHERE record_id=? FOR UPDATE", recordID); err != nil {
			return notFound(err)
		}
		data := map[string]any{}
		if err := json.Unmarshal(row.DataJSON, &data); err != nil {
			return err
		}
		if row.ResourceType != "CLINICAL_REQUEST" ||
			!strings.EqualFold(stringValue(data["request_kind"]), "TRANSFUSION") ||
			row.Status != "TRANSFUSING" {
			return errno.ErrInvalidParam.WithMsg("transfusion is not in progress")
		}
		if row.RowVersion != expectedVersion {
			return errno.ErrSessionBusy.WithMsg("transfusion version conflict")
		}
		var vitalSigns any
		if err := json.Unmarshal([]byte(vitalSignsJSON), &vitalSigns); err != nil {
			return errno.ErrInvalidParam.WithMsg("vital signs must be valid JSON")
		}
		entries := []any{}
		if existing, ok := data["process_entries"].([]any); ok {
			entries = existing
		}
		lastObservedAt := int64(0)
		lastRemaining := 0.0
		if len(entries) > 0 {
			last, _ := entries[len(entries)-1].(map[string]any)
			lastObservedAt = jsonInt64(last["observed_at_ms"])
			lastRemaining = jsonFloat64(last["remaining_volume_ml"])
			if observedAtMS <= lastObservedAt {
				return errno.ErrInvalidParam.WithMsg(
					"transfusion observations must be in chronological order",
				)
			}
			if lastRemaining > 0 && remainingVolumeML > lastRemaining {
				return errno.ErrInvalidParam.WithMsg(
					"remaining blood volume cannot increase",
				)
			}
		}
		entryID := newID("TRANPROC_")
		entries = append(entries, map[string]any{
			"process_id": entryID, "observed_at_ms": observedAtMS,
			"recorded_at_ms": now, "infusion_rate_ml_min": infusionRateMLMin,
			"vital_signs": vitalSigns, "remaining_volume_ml": remainingVolumeML,
			"content": content, "recorded_by": actorID,
		})
		data["process_entries"] = entries
		raw, err := json.Marshal(data)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE inpatient_records SET data_json=?,
 row_version=row_version+1,updated_at_ms=? WHERE record_id=? AND row_version=?`,
			raw, now, recordID, expectedVersion); err != nil {
			return err
		}
		if err := s.lifecycleEvent(ctx, tx, "TRANSFUSION", recordID,
			"PROCESS_RECORDED", map[string]any{
				"process_id": entryID, "observed_at_ms": observedAtMS,
				"infusion_rate_ml_min": infusionRateMLMin,
				"remaining_volume_ml":  remainingVolumeML,
			}, observedAtMS, now, actorID, requestID); err != nil {
			return err
		}
		return s.audit(ctx, tx, actorID, "INPATIENT_TRANSFUSION_PROCESS_APPEND",
			"transfusion", recordID, requestID, map[string]any{
				"process_id": entryID, "version": expectedVersion + 1,
			}, now)
	})
	if err != nil {
		return nil, err
	}
	return s.GetInpatientRecord(ctx, recordID)
}

func jsonInt64(value any) int64 {
	switch typed := value.(type) {
	case float64:
		return int64(typed)
	case int64:
		return typed
	case int:
		return int64(typed)
	default:
		return 0
	}
}

func jsonFloat64(value any) float64 {
	switch typed := value.(type) {
	case float64:
		return typed
	case int64:
		return float64(typed)
	case int:
		return float64(typed)
	default:
		return 0
	}
}
