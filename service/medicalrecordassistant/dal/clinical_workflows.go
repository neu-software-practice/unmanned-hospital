package dal

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"

	"github.com/jmoiron/sqlx"
	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/dbx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type inpatientRecordRow struct {
	RecordId     string `db:"record_id"`
	ResourceType string `db:"resource_type"`
	BusinessNo   string `db:"business_no"`
	EncounterNo  string `db:"encounter_no"`
	PatientId    string `db:"patient_id"`
	WardId       string `db:"ward_id"`
	Status       string `db:"status"`
	RowVersion   int64  `db:"row_version"`
	Priority     string `db:"priority"`
	SourceType   string `db:"source_type"`
	SourceId     string `db:"source_id"`
	EffectiveAt  int64  `db:"effective_at_ms"`
	AmountCents  int64  `db:"amount_cents"`
	DataJSON     []byte `db:"data_json"`
	CreatedAtMs  int64  `db:"created_at_ms"`
	UpdatedAtMs  int64  `db:"updated_at_ms"`
}

func (r inpatientRecordRow) dto() *mra.InpatientRecordDTO {
	return &mra.InpatientRecordDTO{
		RecordId: r.RecordId, ResourceType: r.ResourceType, BusinessNo: r.BusinessNo,
		EncounterNo: r.EncounterNo, PatientId: r.PatientId, WardId: r.WardId,
		Status: r.Status, Version: r.RowVersion, Priority: r.Priority,
		SourceType: r.SourceType, SourceId: r.SourceId, EffectiveAtMs: r.EffectiveAt,
		AmountCents: r.AmountCents, DataJson: string(r.DataJSON),
		CreatedAtMs: r.CreatedAtMs, UpdatedAtMs: r.UpdatedAtMs,
	}
}

const inpatientRecordSelect = `SELECT record_id,resource_type,business_no,encounter_no,
 patient_id,ward_id,status,row_version,priority,source_type,source_id,effective_at_ms,
 amount_cents,data_json,created_at_ms,updated_at_ms FROM inpatient_records`

func (s *Store) CreateInpatientRecord(
	ctx context.Context, item *mra.InpatientRecordDTO, initialStatus, dedupeKey, actorID, requestID string,
) (*mra.InpatientRecordDTO, error) {
	if existing, err := s.inpatientRecordByRequest(ctx, requestID); err == nil {
		return existing, nil
	} else if !errors.Is(err, errno.ErrNotFound) {
		return nil, err
	}
	now := s.now().UnixMilli()
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		patientID, wardID := item.PatientId, item.WardId
		if item.EncounterNo != "" {
			encounter, err := getEncounterBy(ctx, tx, "encounter_no=?", item.EncounterNo, true)
			if err != nil {
				return notFound(err)
			}
			patientID, wardID = encounter.PatientId, encounter.WardId
		}
		var dedupe any
		if dedupeKey != "" {
			dedupe = dedupeKey
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO inpatient_records
 (record_id,resource_type,business_no,encounter_no,patient_id,ward_id,status,row_version,
 priority,source_type,source_id,effective_at_ms,amount_cents,data_json,request_id,dedupe_key,
 created_by,created_at_ms,updated_at_ms)
 VALUES(?,?,?,?,?,?,?,1,?,?,?,?,?,?,?,?,?,?,?)`,
			item.RecordId, item.ResourceType, item.BusinessNo, item.EncounterNo,
			patientID, wardID, initialStatus, item.Priority, item.SourceType, item.SourceId,
			item.EffectiveAtMs, item.AmountCents, []byte(item.DataJson), requestID, dedupe,
			actorID, now, now); err != nil {
			return duplicateConflict(err, "record business number, source or request already applied")
		}
		if item.ResourceType == "CHARGE" && item.EncounterNo != "" &&
			item.Status != "VOIDED" && item.Status != "REVERSED" {
			if err := s.invalidatePreSettlementsTx(ctx, tx, item.EncounterNo, item.RecordId,
				actorID, requestID, now); err != nil {
				return err
			}
		}
		if item.ResourceType == "CHARGE" {
			if err := s.enqueueOutboxTx(ctx, tx, "CHARGE", item.RecordId, "CHARGE_CREATED",
				map[string]any{
					"record_id": item.RecordId, "encounter_no": item.EncounterNo,
					"patient_id": patientID, "amount_cents": item.AmountCents,
					"source_type": item.SourceType, "source_id": item.SourceId,
				}, requestID, now); err != nil {
				return err
			}
		}
		if (item.ResourceType == "ORDER" ||
			item.ResourceType == "MEDICATION_ORDER") && item.EncounterNo != "" {
			if err := s.enqueueOutboxTx(
				ctx, tx, item.ResourceType, item.RecordId,
				"INPATIENT_RECORD_CREATED",
				map[string]any{
					"resource_type": item.ResourceType,
					"record_id":     item.RecordId, "encounter_no": item.EncounterNo,
					"patient_id": patientID, "ward_id": wardID,
					"version": 1, "status": initialStatus,
					"priority": item.Priority, "source_type": item.SourceType,
					"source_id": item.SourceId,
				}, requestID, now,
			); err != nil {
				return err
			}
		}
		if err := s.lifecycleEvent(ctx, tx, item.ResourceType, item.RecordId, "CREATED",
			map[string]any{
				"business_no": item.BusinessNo, "encounter_no": item.EncounterNo,
				"status": initialStatus, "source_type": item.SourceType,
				"source_id": item.SourceId, "amount_cents": item.AmountCents,
			}, item.EffectiveAtMs, now, actorID, requestID); err != nil {
			return err
		}
		return s.audit(ctx, tx, actorID, "INPATIENT_RECORD_CREATE", item.ResourceType,
			item.RecordId, requestID, map[string]any{
				"business_no": item.BusinessNo, "status": initialStatus,
				"encounter_no": item.EncounterNo,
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

func (s *Store) inpatientRecordByRequest(
	ctx context.Context, requestID string,
) (*mra.InpatientRecordDTO, error) {
	var row inpatientRecordRow
	if err := sqlx.GetContext(ctx, s.db, &row, inpatientRecordSelect+" WHERE request_id=?",
		requestID); err != nil {
		return nil, notFound(err)
	}
	return row.dto(), nil
}

func (s *Store) FindInpatientRecordByRequest(
	ctx context.Context, requestID string,
) (*mra.InpatientRecordDTO, error) {
	return s.inpatientRecordByRequest(ctx, requestID)
}

func (s *Store) GetInpatientRecord(
	ctx context.Context, recordID string,
) (*mra.InpatientRecordDTO, error) {
	var row inpatientRecordRow
	if err := sqlx.GetContext(ctx, s.db, &row, inpatientRecordSelect+" WHERE record_id=?",
		recordID); err != nil {
		return nil, notFound(err)
	}
	return row.dto(), nil
}

func (s *Store) TransitionApplied(
	ctx context.Context, requestID, recordID string,
) (bool, error) {
	return s.operationApplied(
		ctx, s.db, requestID, "INPATIENT_RECORD_TRANSITION", recordID,
	)
}

func (s *Store) TransitionInpatientRecord(
	ctx context.Context, recordID, action, nextStatus, reason, dataJSON,
	secondaryActorID string, effectiveAtMS, expectedVersion int64,
	actorID, requestID string,
) (*mra.InpatientRecordDTO, error) {
	now := s.now().UnixMilli()
	if effectiveAtMS <= 0 {
		effectiveAtMS = now
	}
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		if applied, err := s.operationApplied(ctx, tx, requestID,
			"INPATIENT_RECORD_TRANSITION", recordID); err != nil {
			return err
		} else if applied {
			return nil
		}
		var row inpatientRecordRow
		if err := sqlx.GetContext(ctx, tx, &row, inpatientRecordSelect+
			" WHERE record_id=? FOR UPDATE", recordID); err != nil {
			return notFound(err)
		}
		if row.RowVersion != expectedVersion {
			return errno.ErrSessionBusy.WithMsg("record version conflict")
		}
		mergedData, err := mergeRecordData(row.DataJSON, dataJSON)
		if err != nil {
			return err
		}
		if row.ResourceType == "CLINICAL_REQUEST" && action == "REACTION" {
			mergedData, err = s.createTransfusionReactionTx(ctx, tx, &row,
				mergedData, actorID, requestID, now)
			if err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE inpatient_records SET status=?,data_json=?,
 row_version=row_version+1,updated_at_ms=? WHERE record_id=? AND row_version=?`,
			nextStatus, mergedData, now, recordID, expectedVersion); err != nil {
			return err
		}
		if row.ResourceType == "CHARGE" &&
			(nextStatus == "VOIDED" || nextStatus == "REVERSED") {
			if err := s.invalidatePreSettlementsTx(ctx, tx, row.EncounterNo, row.RecordId,
				actorID, requestID, now); err != nil {
				return err
			}
		}
		if row.ResourceType == "CHARGE" {
			if err := s.enqueueOutboxTx(ctx, tx, "CHARGE", row.RecordId, "CHARGE_"+nextStatus,
				map[string]any{
					"record_id": row.RecordId, "encounter_no": row.EncounterNo,
					"amount_cents": row.AmountCents, "from": row.Status, "to": nextStatus,
					"reason": reason,
				}, requestID, now); err != nil {
				return err
			}
		}
		if (row.ResourceType == "ORDER" ||
			row.ResourceType == "MEDICATION_ORDER") && row.EncounterNo != "" {
			if err := s.enqueueOutboxTx(
				ctx, tx, row.ResourceType, row.RecordId,
				"INPATIENT_RECORD_TRANSITIONED",
				map[string]any{
					"resource_type": row.ResourceType,
					"record_id":     row.RecordId, "encounter_no": row.EncounterNo,
					"patient_id": row.PatientId, "ward_id": row.WardId,
					"version": expectedVersion + 1, "from": row.Status,
					"status": nextStatus, "action": action, "reason": reason,
				}, requestID, now,
			); err != nil {
				return err
			}
		}
		if row.ResourceType == "DISCHARGE_APPLICATION" && action == "CONFIRM" {
			if err := s.confirmDischargeApplicationTx(ctx, tx, &row,
				nextStatus, effectiveAtMS, actorID, requestID, now); err != nil {
				return err
			}
		}
		if err := s.lifecycleEvent(ctx, tx, row.ResourceType, recordID, action,
			map[string]any{
				"from": row.Status, "to": nextStatus, "reason": reason,
				"actor": actorID, "secondary_actor_id": secondaryActorID,
				"effective_at_ms": effectiveAtMS,
			}, effectiveAtMS, now, actorID, requestID); err != nil {
			return err
		}
		return s.audit(ctx, tx, actorID, "INPATIENT_RECORD_TRANSITION", row.ResourceType,
			recordID, requestID, map[string]any{
				"action": action, "from": row.Status, "to": nextStatus,
				"reason": reason, "secondary_actor_id": secondaryActorID,
				"version": expectedVersion + 1,
			}, now)
	})
	if err != nil {
		return nil, err
	}
	return s.GetInpatientRecord(ctx, recordID)
}

func (s *Store) createTransfusionReactionTx(
	ctx context.Context, tx *sqlx.Tx, request *inpatientRecordRow,
	mergedData []byte, actorID, requestID string, now int64,
) ([]byte, error) {
	data := map[string]any{}
	if err := json.Unmarshal(mergedData, &data); err != nil {
		return nil, err
	}
	if !strings.EqualFold(stringValue(data["request_kind"]), "TRANSFUSION") {
		return mergedData, nil
	}
	var attending string
	if err := tx.GetContext(ctx, &attending, `SELECT attending_doctor_id
 FROM inpatient_encounters WHERE encounter_no=?`, request.EncounterNo); err != nil {
		return nil, err
	}
	reactionID := "IREC_REACTION_" + shortHash(request.RecordId)
	reactionRequest := "REACTION:" + request.RecordId
	reactionData, err := jsonValue(map[string]any{
		"category": "TRANSFUSION_REACTION", "severity": "HIGH",
		"source_request_record_id": request.RecordId,
		"description":              stringValue(data["reaction_description"]),
		"immediate_action":         stringValue(data["reaction_action"]),
		"occurred_at_ms":           now, "discovered_at_ms": now,
	})
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO inpatient_records
 (record_id,resource_type,business_no,encounter_no,patient_id,ward_id,status,row_version,
 priority,source_type,source_id,effective_at_ms,amount_cents,data_json,request_id,
 dedupe_key,created_by,created_at_ms,updated_at_ms)
 VALUES(?,?,?,?,?,?, 'OPEN',1,'URGENT','CLINICAL_REQUEST',?,?,0,?,?,?,?,?,?)`,
		reactionID, "ADVERSE_EVENT", "REACTION_"+shortHash(request.RecordId),
		request.EncounterNo, request.PatientId, request.WardId, request.RecordId,
		now, reactionData, reactionRequest, reactionRequest, actorID, now, now); err != nil &&
		!dbx.IsDuplicate(err) {
		return nil, err
	}
	data["reaction_event_record_id"] = reactionID
	updated, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	if attending != "" {
		if err := createNotificationTx(ctx, tx, attending, "DOCTOR", request.WardId,
			request.EncounterNo, request.PatientId, "ADVERSE_EVENT", reactionID,
			"疑似输血反应待处理", "CRITICAL", now+300_000, map[string]any{
				"request_record_id": request.RecordId,
				"description":       stringValue(data["reaction_description"]),
			}, reactionRequest+":doctor", now); err != nil {
			return nil, err
		}
	}
	return updated, nil
}

func mergeRecordData(currentRaw []byte, patchJSON string) ([]byte, error) {
	current := map[string]any{}
	if len(currentRaw) > 0 {
		if err := json.Unmarshal(currentRaw, &current); err != nil {
			return nil, err
		}
	}
	if patchJSON != "" {
		patch := map[string]any{}
		if err := json.Unmarshal([]byte(patchJSON), &patch); err != nil {
			return nil, errno.ErrInvalidParam.WithMsg("transition data must be a JSON object")
		}
		for key, value := range patch {
			current[key] = value
		}
	}
	return json.Marshal(current)
}

func (s *Store) ListInpatientRecords(
	ctx context.Context, encounterNo, patientID, wardID, resourceType, status string,
	limit, offset int32,
) ([]*mra.InpatientRecordDTO, error) {
	query := inpatientRecordSelect + " WHERE 1=1"
	args := []any{}
	for _, filter := range []struct {
		value  string
		clause string
	}{
		{encounterNo, " AND encounter_no=?"},
		{patientID, " AND patient_id=?"},
		{wardID, " AND ward_id=?"},
		{resourceType, " AND resource_type=?"},
		{status, " AND status=?"},
	} {
		if filter.value != "" {
			query += filter.clause
			args = append(args, filter.value)
		}
	}
	query += " ORDER BY effective_at_ms DESC,record_id DESC LIMIT ? OFFSET ?"
	args = append(args, limit, offset)
	var rows []inpatientRecordRow
	if err := sqlx.SelectContext(ctx, s.db, &rows, query, args...); err != nil {
		return nil, err
	}
	out := make([]*mra.InpatientRecordDTO, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.dto())
	}
	return out, nil
}

func (s *Store) invalidatePreSettlementsTx(
	ctx context.Context, tx *sqlx.Tx, encounterNo, changedRecordID,
	actorID, requestID string, now int64,
) error {
	var ids []string
	if err := sqlx.SelectContext(ctx, tx, &ids, `SELECT record_id FROM inpatient_records
 WHERE encounter_no=? AND resource_type='SETTLEMENT' AND status='PRE_SETTLED' FOR UPDATE`,
		encounterNo); err != nil {
		return err
	}
	for _, id := range ids {
		if _, err := tx.ExecContext(ctx, `UPDATE inpatient_records SET status='OPEN',
 row_version=row_version+1,updated_at_ms=? WHERE record_id=? AND status='PRE_SETTLED'`,
			now, id); err != nil {
			return err
		}
		if err := s.lifecycleEvent(ctx, tx, "SETTLEMENT", id, "INVALIDATED",
			map[string]any{"changed_record_id": changedRecordID},
			now, now, actorID, requestID); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) confirmDischargeApplicationTx(
	ctx context.Context, tx *sqlx.Tx, record *inpatientRecordRow,
	nextStatus string, effectiveAtMS int64,
	actorID, requestID string, now int64,
) error {
	encounter, err := getEncounterBy(ctx, tx, "encounter_no=?", record.EncounterNo, true)
	if err != nil {
		return notFound(err)
	}
	if err := dischargeGateTx(ctx, tx, record); err != nil {
		return err
	}
	if encounter.Status != "DISCHARGE_PENDING" && encounter.Status != "IN_HOSPITAL" &&
		encounter.Status != "ADMITTED" {
		return errno.ErrInvalidParam.WithMsg("encounter cannot be discharged")
	}
	if _, err := tx.ExecContext(ctx, `UPDATE inpatient_encounters SET
 status='DISCHARGED',discharged_at_ms=?,version=version+1,active_bed_slot=NULL,
 active_case_slot=NULL,updated_at_ms=? WHERE encounter_no=? AND version=?`,
		effectiveAtMS, now, record.EncounterNo, encounter.Version); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE beds SET status='CLEANING',version=version+1,
 updated_at_ms=? WHERE bed_id=?`, now, encounter.BedId); err != nil {
		return err
	}
	if err := createBedCleaningTaskTx(ctx, tx, encounter.BedId, encounter.WardId,
		record.EncounterNo, "出院后清洁", actorID, requestID, now, newID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE bed_occupancy_history SET ended_at_ms=?
 WHERE encounter_no=? AND bed_id=? AND ended_at_ms=0`, now, record.EncounterNo, encounter.BedId); err != nil {
		return err
	}
	return s.event(ctx, tx, record.EncounterNo, "DISCHARGE",
		map[string]any{
			"reason":                          "discharge application confirmed",
			"discharge_application_record_id": record.RecordId,
			"effective_discharged_at_ms":      effectiveAtMS,
		}, effectiveAtMS, now, actorID, requestID)
}

func dischargeGateTx(ctx context.Context, tx *sqlx.Tx, record *inpatientRecordRow) error {
	encounterNo := record.EncounterNo
	var count int
	if err := tx.GetContext(ctx, &count, `SELECT COUNT(*) FROM inpatient_records
 WHERE encounter_no=? AND status NOT IN
 ('COMPLETED','STOPPED','CANCELLED','REPORTED','CLOSED','VOIDED','REVERSED','SETTLED')
 AND resource_type IN
 ('ORDER','ORDER_GROUP','ORDER_SET','MEDICATION_ORDER','MEDICATION_ADMINISTRATION',
  'CLINICAL_REQUEST','SPECIMEN')`, encounterNo); err != nil {
		return err
	}
	if count > 0 {
		return errno.ErrInvalidParam.WithMsg("encounter has unfinished clinical workflows")
	}
	if err := tx.GetContext(ctx, &count, `SELECT COUNT(*) FROM inpatient_records
 WHERE encounter_no=? AND resource_type IN
 ('CRITICAL_VALUE','SAFETY_EVENT','ISOLATION','ADVERSE_EVENT')
 AND status NOT IN ('CLOSED','CANCELLED')`, encounterNo); err != nil {
		return err
	}
	if count > 0 {
		return errno.ErrInvalidParam.WithMsg("encounter has unresolved safety events")
	}
	if err := tx.GetContext(ctx, &count, `SELECT COUNT(*) FROM quality_defects
 WHERE encounter_no=? AND blocking=1 AND status IN
 ('OPEN','NEEDS_DOCTOR_DECISION','REMEDIATION_SUBMITTED')`, encounterNo); err != nil {
		return err
	}
	if count > 0 {
		return errno.ErrInvalidParam.WithMsg("encounter has blocking quality defects")
	}
	if err := tx.GetContext(ctx, &count, `SELECT COUNT(*) FROM inpatient_documents
 WHERE encounter_no=? AND doc_type='DISCHARGE_SUMMARY' AND status='SIGNED'`,
		encounterNo); err != nil {
		return err
	}
	if count == 0 {
		return errno.ErrInvalidParam.WithMsg("signed discharge summary is required")
	}
	if err := tx.GetContext(ctx, &count, `SELECT COUNT(*) FROM case_homepages
 WHERE encounter_no=? AND status='CONFIRMED'`, encounterNo); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return errno.ErrInvalidParam.WithMsg("confirmed case homepage is required")
		}
		return err
	}
	if count == 0 {
		return errno.ErrInvalidParam.WithMsg("confirmed case homepage is required")
	}
	var activeChargeCents int64
	if err := tx.GetContext(ctx, &activeChargeCents, `SELECT COALESCE(SUM(amount_cents),0)
 FROM inpatient_records WHERE encounter_no=? AND resource_type='CHARGE' AND status='ACTIVE'`,
		encounterNo); err != nil {
		return err
	}
	if activeChargeCents > 0 {
		var settledCoverage int64
		if err := tx.GetContext(ctx, &settledCoverage, `SELECT COALESCE(MAX(amount_cents),0)
 FROM inpatient_records WHERE encounter_no=? AND resource_type='SETTLEMENT' AND status='SETTLED'`,
			encounterNo); err != nil {
			return err
		}
		if settledCoverage < activeChargeCents {
			return errno.ErrInvalidParam.WithMsg("active inpatient charges are not fully settled")
		}
	}
	var activeDevices int
	if err := tx.GetContext(ctx, &activeDevices, `SELECT COUNT(*) FROM inpatient_care_devices
 WHERE encounter_no=? AND status='ACTIVE'`, encounterNo); err != nil {
		return err
	}
	deviceData := map[string]any{}
	_ = json.Unmarshal(record.DataJSON, &deviceData)
	confirmed, _ := deviceData["device_disposition_confirmed"].(bool)
	if activeDevices > 0 && !confirmed {
		return errno.ErrInvalidParam.WithMsg(
			"active care devices require an explicit discharge disposition",
		)
	}
	return nil
}

func (s *Store) enqueueOutboxTx(
	ctx context.Context, tx *sqlx.Tx, aggregateType, aggregateID, eventType string,
	payload any, requestID string, now int64,
) error {
	raw, err := jsonValue(payload)
	if err != nil {
		return err
	}
	sum := sha256.Sum256([]byte(strings.Join([]string{requestID, aggregateID, eventType}, ":")))
	_, err = tx.ExecContext(ctx, `INSERT INTO inpatient_outbox_events
 (outbox_id,aggregate_type,aggregate_id,event_type,payload_json,status,available_at_ms,
 attempts,max_attempts,last_error,created_at_ms,published_at_ms,request_id)
 VALUES(?,?,?,?,?,'PENDING',?,0,5,'',?,0,?)`,
		newID("OBX_"), aggregateType, aggregateID, eventType, raw, now, now,
		hex.EncodeToString(sum[:]))
	if dbx.IsDuplicate(err) {
		return nil
	}
	return err
}

type inpatientObservationRow struct {
	ObservationId  string          `db:"observation_id"`
	EncounterNo    string          `db:"encounter_no"`
	PatientId      string          `db:"patient_id"`
	WardId         string          `db:"ward_id"`
	NurseStationId string          `db:"nurse_station_id"`
	Category       string          `db:"category"`
	Code           string          `db:"code"`
	NumericValue   sql.NullFloat64 `db:"numeric_value"`
	Unit           string          `db:"unit"`
	MeasuredAtMs   int64           `db:"measured_at_ms"`
	RecordedAtMs   int64           `db:"recorded_at_ms"`
	Abnormal       bool            `db:"abnormal"`
	RiskLevel      string          `db:"risk_level"`
	DataJSON       []byte          `db:"data_json"`
	RecordedBy     string          `db:"recorded_by"`
}

func (r inpatientObservationRow) dto() *mra.InpatientObservationDTO {
	return &mra.InpatientObservationDTO{
		ObservationId: r.ObservationId, EncounterNo: r.EncounterNo, PatientId: r.PatientId,
		WardId: r.WardId, NurseStationId: r.NurseStationId, Category: r.Category,
		Code: r.Code, NumericValue: r.NumericValue.Float64,
		HasNumericValue: r.NumericValue.Valid, Unit: r.Unit,
		MeasuredAtMs: r.MeasuredAtMs, RecordedAtMs: r.RecordedAtMs,
		Abnormal: r.Abnormal, RiskLevel: r.RiskLevel, DataJson: string(r.DataJSON),
		RecordedBy: r.RecordedBy,
	}
}

const observationSelect = `SELECT observation_id,encounter_no,patient_id,ward_id,
 nurse_station_id,category,code,numeric_value,unit,measured_at_ms,recorded_at_ms,
 abnormal,risk_level,data_json,recorded_by FROM inpatient_observations`

func (s *Store) RecordInpatientObservation(
	ctx context.Context, item *mra.InpatientObservationDTO, requestID, actorID string,
) (*mra.InpatientObservationDTO, error) {
	var existingID string
	if err := s.db.GetContext(ctx, &existingID,
		"SELECT observation_id FROM inpatient_observations WHERE request_id=?", requestID); err == nil {
		var row inpatientObservationRow
		if err := sqlx.GetContext(ctx, s.db, &row, observationSelect+
			" WHERE observation_id=?", existingID); err != nil {
			return nil, err
		}
		return row.dto(), nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	now := s.now().UnixMilli()
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		return s.recordObservationTx(ctx, tx, item, requestID, actorID, now)
	})
	if err != nil {
		return nil, err
	}
	var row inpatientObservationRow
	if err := sqlx.GetContext(ctx, s.db, &row, observationSelect+
		" WHERE observation_id=?", item.ObservationId); err != nil {
		return nil, notFound(err)
	}
	return row.dto(), nil
}

func (s *Store) recordObservationTx(
	ctx context.Context, tx *sqlx.Tx, item *mra.InpatientObservationDTO,
	requestID, actorID string, now int64,
) error {
	encounter, err := getEncounterBy(ctx, tx, "encounter_no=?", item.EncounterNo, false)
	if err != nil {
		return notFound(err)
	}
	if encounter.Status != "IN_HOSPITAL" && encounter.Status != "ADMITTED" {
		return errno.ErrInvalidParam.WithMsg("encounter is not active")
	}
	var numeric any
	if item.HasNumericValue {
		numeric = item.NumericValue
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO inpatient_observations
 (observation_id,encounter_no,patient_id,ward_id,nurse_station_id,category,code,
 numeric_value,unit,measured_at_ms,recorded_at_ms,abnormal,risk_level,data_json,
 request_id,recorded_by)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		item.ObservationId, item.EncounterNo, encounter.PatientId, encounter.WardId,
		item.NurseStationId, item.Category, item.Code, numeric, item.Unit,
		item.MeasuredAtMs, now, item.Abnormal, item.RiskLevel,
		[]byte(item.DataJson), requestID, actorID); err != nil {
		return duplicateConflict(err, "observation request already applied")
	}
	if item.Abnormal || item.RiskLevel == "HIGH" || item.RiskLevel == "CRITICAL" {
		_, err := tx.ExecContext(ctx, `INSERT INTO nursing_tasks
 (task_id,encounter_no,patient_id,ward_id,nurse_station_id,task_type,title,requirements,
 priority,planned_at_ms,due_at_ms,assigned_staff_id,status,result_json,abnormal,
 double_check_required,primary_staff_id,checker_staff_id,started_at_ms,completed_at_ms,
 row_version,demo,source_type,source_id,source_version,request_id,created_by,
 created_at_ms,updated_at_ms)
 VALUES(?,?,?,?,?, 'ABNORMAL_OBSERVATION','处理异常观察结果',?, 'URGENT',?,?, '', 'PENDING',
 JSON_OBJECT(),1,0,'','',0,0,1,0,'OBSERVATION',?,1,?,?,?,?)`,
			newID("NTASK_"), item.EncounterNo, encounter.PatientId, encounter.WardId,
			item.NurseStationId, item.Code, now, now+300_000,
			item.ObservationId, requestID+":observation", actorID, now, now)
		if err != nil && !dbx.IsDuplicate(err) {
			return err
		}
		if encounter.AttendingDoctorId != "" {
			severity := "HIGH"
			if item.RiskLevel == "CRITICAL" {
				severity = "CRITICAL"
			} else if item.RiskLevel == "MODERATE" || item.RiskLevel == "LOW" {
				severity = "WARNING"
			}
			if err := createNotificationTx(ctx, tx, encounter.AttendingDoctorId, "DOCTOR",
				encounter.WardId, encounter.EncounterNo, encounter.PatientId,
				"OBSERVATION", item.ObservationId,
				"异常观察结果: "+item.Code, severity, now+300_000,
				map[string]any{
					"category": item.Category, "code": item.Code,
					"unit": item.Unit, "risk_level": item.RiskLevel,
				}, "OBSERVATION:"+item.ObservationId, now); err != nil {
				return err
			}
		}
	}
	return s.audit(ctx, tx, actorID, "INPATIENT_OBSERVATION_RECORD", "observation",
		item.ObservationId, requestID, map[string]any{
			"encounter_no": item.EncounterNo, "category": item.Category,
			"code": item.Code, "abnormal": item.Abnormal, "risk_level": item.RiskLevel,
		}, now)
}

func (s *Store) ListInpatientObservations(
	ctx context.Context, encounterNo, category, code string, limit, offset int32,
) ([]*mra.InpatientObservationDTO, error) {
	query := observationSelect + " WHERE encounter_no=?"
	args := []any{encounterNo}
	if category != "" {
		query += " AND category=?"
		args = append(args, category)
	}
	if code != "" {
		query += " AND code=?"
		args = append(args, code)
	}
	query += " ORDER BY measured_at_ms DESC,observation_id DESC LIMIT ? OFFSET ?"
	args = append(args, limit, offset)
	var rows []inpatientObservationRow
	if err := sqlx.SelectContext(ctx, s.db, &rows, query, args...); err != nil {
		return nil, err
	}
	out := make([]*mra.InpatientObservationDTO, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.dto())
	}
	return out, nil
}
