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

func (s *Store) EmitInpatientDemoAdapterEvent(
	ctx context.Context, eventKind, recordID, sourceDeliveryID string,
	occurredAtMS, expectedVersion int64, payloadJSON, actorID, requestID string,
) (*mra.InpatientRecordDTO, error) {
	now := s.now().UnixMilli()
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		if applied, err := s.operationApplied(ctx, tx, requestID,
			"INPATIENT_DEMO_ADAPTER_EVENT", recordID); err != nil {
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
		if err := validateDemoEventTarget(row.ResourceType, data, eventKind); err != nil {
			return err
		}
		events := []any{}
		if existing, ok := data["demo_events"].([]any); ok {
			events = existing
		}
		for _, raw := range events {
			existing, _ := raw.(map[string]any)
			if stringValue(existing["source_delivery_id"]) == sourceDeliveryID {
				return nil
			}
		}
		if row.RowVersion != expectedVersion {
			return errno.ErrSessionBusy.WithMsg("demo adapter event version conflict")
		}
		var payload any
		if err := json.Unmarshal([]byte(payloadJSON), &payload); err != nil {
			return errno.ErrInvalidParam.WithMsg("demo adapter payload must be valid JSON")
		}
		eventID := newID("DEMOEVT_")
		event := map[string]any{
			"event_id": eventID, "event_kind": eventKind,
			"source_delivery_id": sourceDeliveryID, "occurred_at_ms": occurredAtMS,
			"recorded_at_ms": now, "recorded_by": actorID, "payload": payload,
			"demo": true, "adapter": "DEMO_ADAPTER",
			"evidence_boundary": "SIMULATION_ONLY",
		}
		events = append(events, event)
		data["demo_events"] = events
		raw, err := json.Marshal(data)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE inpatient_records SET data_json=?,
 row_version=row_version+1,updated_at_ms=? WHERE record_id=? AND row_version=?`,
			raw, now, recordID, expectedVersion); err != nil {
			return err
		}
		if err := s.enqueueOutboxTx(ctx, tx, "DEMO_ADAPTER_EVENT", eventID,
			"DEMO_ADAPTER_EVENT_RECORDED", map[string]any{
				"record_id": recordID, "event_kind": eventKind,
				"source_delivery_id": sourceDeliveryID, "demo": true,
				"adapter": "DEMO_ADAPTER", "evidence_boundary": "SIMULATION_ONLY",
			}, sourceDeliveryID, now); err != nil {
			return err
		}
		if err := s.lifecycleEvent(ctx, tx, "DEMO_ADAPTER", recordID,
			"SIMULATED_EVENT_RECORDED", map[string]any{
				"event_id": eventID, "event_kind": eventKind,
				"source_delivery_id": sourceDeliveryID, "demo": true,
				"evidence_boundary": "SIMULATION_ONLY",
			}, occurredAtMS, now, actorID, requestID); err != nil {
			return err
		}
		return s.audit(ctx, tx, actorID, "INPATIENT_DEMO_ADAPTER_EVENT",
			"inpatient_record", recordID, requestID, map[string]any{
				"event_id": eventID, "event_kind": eventKind,
				"source_delivery_id": sourceDeliveryID, "demo": true,
				"evidence_boundary": "SIMULATION_ONLY",
			}, now)
	})
	if err != nil {
		return nil, err
	}
	return s.GetInpatientRecord(ctx, recordID)
}

func validateDemoEventTarget(
	resourceType string, data map[string]any, eventKind string,
) error {
	requestKind := strings.ToUpper(stringValue(data["request_kind"]))
	switch eventKind {
	case "SURGERY":
		if resourceType == "CLINICAL_REQUEST" && requestKind == "SURGERY" {
			return nil
		}
	case "TRANSFUSION":
		if resourceType == "CLINICAL_REQUEST" && requestKind == "TRANSFUSION" {
			return nil
		}
	case "NUTRITION":
		if resourceType == "CLINICAL_REQUEST" && requestKind == "NUTRITION" {
			return nil
		}
	case "INFECTION_CONTROL":
		if resourceType == "ISOLATION" {
			return nil
		}
	case "SPD":
		if resourceType == "CONSUMABLE_USAGE" || resourceType == "IMPLANT_USAGE" {
			return nil
		}
	}
	return errno.ErrInvalidParam.WithMsg(
		"demo adapter event does not match the target record domain",
	)
}
