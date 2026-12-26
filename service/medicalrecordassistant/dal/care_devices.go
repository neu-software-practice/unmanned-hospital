package dal

import (
	"context"
	"database/sql"
	"errors"

	"github.com/jmoiron/sqlx"
	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/dbx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type careDeviceRow struct {
	DeviceId         string `db:"device_id"`
	EncounterNo      string `db:"encounter_no"`
	PatientId        string `db:"patient_id"`
	WardId           string `db:"ward_id"`
	NurseStationId   string `db:"nurse_station_id"`
	DeviceType       string `db:"device_type"`
	DeviceIdentifier string `db:"device_identifier"`
	Status           string `db:"status"`
	PlacedAtMs       int64  `db:"placed_at_ms"`
	PlacedBy         string `db:"placed_by"`
	LastReviewedAtMs int64  `db:"last_reviewed_at_ms"`
	LastReviewedBy   string `db:"last_reviewed_by"`
	ReviewDueAtMs    int64  `db:"review_due_at_ms"`
	RemovedAtMs      int64  `db:"removed_at_ms"`
	RemovedBy        string `db:"removed_by"`
	RemovalReason    string `db:"removal_reason"`
	Version          int64  `db:"version"`
	DataJSON         []byte `db:"data_json"`
	CreatedAtMs      int64  `db:"created_at_ms"`
	UpdatedAtMs      int64  `db:"updated_at_ms"`
}

func (r careDeviceRow) dto() *mra.InpatientCareDeviceDTO {
	return &mra.InpatientCareDeviceDTO{
		DeviceId: r.DeviceId, EncounterNo: r.EncounterNo, PatientId: r.PatientId,
		WardId: r.WardId, NurseStationId: r.NurseStationId, DeviceType: r.DeviceType,
		DeviceIdentifier: r.DeviceIdentifier, Status: r.Status, PlacedAtMs: r.PlacedAtMs,
		PlacedBy: r.PlacedBy, LastReviewedAtMs: r.LastReviewedAtMs,
		LastReviewedBy: r.LastReviewedBy, ReviewDueAtMs: r.ReviewDueAtMs,
		RemovedAtMs: r.RemovedAtMs, RemovedBy: r.RemovedBy,
		RemovalReason: r.RemovalReason, Version: r.Version,
		DataJson: string(r.DataJSON), CreatedAtMs: r.CreatedAtMs,
		UpdatedAtMs: r.UpdatedAtMs,
	}
}

const careDeviceSelect = `SELECT device_id,encounter_no,patient_id,ward_id,nurse_station_id,
 device_type,device_identifier,status,placed_at_ms,placed_by,last_reviewed_at_ms,
 last_reviewed_by,review_due_at_ms,removed_at_ms,removed_by,removal_reason,version,
 data_json,created_at_ms,updated_at_ms FROM inpatient_care_devices`

func (s *Store) PlaceInpatientCareDevice(
	ctx context.Context, item *mra.InpatientCareDeviceDTO, taskID, actorID, requestID string,
) (*mra.InpatientCareDeviceDTO, string, error) {
	if existing, task, err := s.careDeviceByRequest(ctx, requestID); err == nil {
		return existing, task, nil
	} else if !errors.Is(err, errno.ErrNotFound) {
		return nil, "", err
	}
	now := s.now().UnixMilli()
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		encounter, err := getEncounterBy(ctx, tx, "encounter_no=?", item.EncounterNo, true)
		if err != nil {
			return notFound(err)
		}
		if encounter.Status != "ADMITTED" && encounter.Status != "IN_HOSPITAL" {
			return errno.ErrInvalidParam.WithMsg("encounter is not active")
		}
		var station string
		err = tx.GetContext(ctx, &station, `SELECT COALESCE(b.nurse_station_id,'')
 FROM inpatient_encounters e JOIN beds b ON b.bed_id=e.bed_id WHERE e.encounter_no=?`, item.EncounterNo)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO inpatient_care_devices
 (device_id,encounter_no,patient_id,ward_id,nurse_station_id,device_type,device_identifier,
 status,placed_at_ms,placed_by,last_reviewed_at_ms,last_reviewed_by,review_due_at_ms,
 removed_at_ms,removed_by,removal_reason,version,data_json,request_id,active_device_slot,
 created_at_ms,updated_at_ms)
 VALUES(?,?,?,?,?,?,?, 'ACTIVE',?,?,0,'',?,0,'','',1,?,?,1,?,?)`,
			item.DeviceId, encounter.EncounterNo, encounter.PatientId, encounter.WardId, station,
			item.DeviceType, item.DeviceIdentifier, item.PlacedAtMs, actorID,
			item.ReviewDueAtMs, []byte(item.DataJson), requestID, now, now); err != nil {
			return duplicateConflict(err, "device is already active or request already applied")
		}
		if err := insertDeviceReviewTaskTx(ctx, tx, encounter.PatientId, encounter.WardId,
			station, item.DeviceId, item.DeviceType, item.ReviewDueAtMs, taskID,
			requestID, actorID, now); err != nil {
			return err
		}
		if err := s.lifecycleEvent(ctx, tx, "CARE_DEVICE", item.DeviceId, "PLACED",
			map[string]any{
				"device_type": item.DeviceType, "identifier": item.DeviceIdentifier,
				"review_due_at_ms": item.ReviewDueAtMs,
			}, item.PlacedAtMs, now, actorID, requestID); err != nil {
			return err
		}
		return s.audit(ctx, tx, actorID, "CARE_DEVICE_PLACE", "care_device",
			item.DeviceId, requestID, map[string]any{
				"encounter_no": item.EncounterNo, "device_type": item.DeviceType,
				"identifier": item.DeviceIdentifier,
			}, now)
	})
	if err != nil {
		return nil, "", err
	}
	device, err := s.GetInpatientCareDevice(ctx, item.DeviceId)
	return device, taskID, err
}

func insertDeviceReviewTaskTx(
	ctx context.Context, tx *sqlx.Tx, patientID, wardID, stationID, deviceID,
	deviceType string, dueAtMS int64, taskID, requestID, actorID string, now int64,
) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO nursing_tasks
 (task_id,encounter_no,patient_id,ward_id,nurse_station_id,task_type,title,requirements,
 priority,planned_at_ms,due_at_ms,assigned_staff_id,status,result_json,abnormal,
 double_check_required,primary_staff_id,checker_staff_id,started_at_ms,completed_at_ms,
 row_version,demo,request_id,created_by,created_at_ms,updated_at_ms)
 SELECT ?,e.encounter_no,e.patient_id,e.ward_id,?,'DEVICE_DAILY_REVIEW',
 ?,?, 'URGENT',?,?, '', 'PENDING',JSON_OBJECT('device_id',?),0,0,'','',0,0,1,0,?,?,?,?
 FROM inpatient_encounters e WHERE e.encounter_no=(SELECT encounter_no
 FROM inpatient_care_devices WHERE device_id=?)`,
		taskID, stationID, "设备每日复核: "+deviceType,
		"核对位置、固定、通畅、感染征象和继续使用指征", now, dueAtMS, deviceID,
		requestID, actorID, now, now, deviceID)
	return duplicateConflict(err, "device review task request already applied")
}

func (s *Store) GetInpatientCareDevice(
	ctx context.Context, deviceID string,
) (*mra.InpatientCareDeviceDTO, error) {
	var row careDeviceRow
	if err := sqlx.GetContext(ctx, s.db, &row, careDeviceSelect+" WHERE device_id=?",
		deviceID); err != nil {
		return nil, notFound(err)
	}
	return row.dto(), nil
}

func (s *Store) careDeviceByRequest(
	ctx context.Context, requestID string,
) (*mra.InpatientCareDeviceDTO, string, error) {
	var row careDeviceRow
	if err := sqlx.GetContext(ctx, s.db, &row, careDeviceSelect+" WHERE request_id=?",
		requestID); err != nil {
		return nil, "", notFound(err)
	}
	var taskID string
	err := s.db.GetContext(ctx, &taskID, `SELECT task_id FROM nursing_tasks
 WHERE request_id=? AND task_type='DEVICE_DAILY_REVIEW'`, requestID)
	return row.dto(), taskID, err
}

func (s *Store) ReviewInpatientCareDevice(
	ctx context.Context, deviceID string, expectedVersion, nextDueAtMS int64,
	reviewJSON, reason, actorID, requestID, taskID string,
) (*mra.InpatientCareDeviceDTO, string, error) {
	now := s.now().UnixMilli()
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		if applied, err := s.operationApplied(ctx, tx, requestID,
			"CARE_DEVICE_REVIEW", deviceID); err != nil {
			return err
		} else if applied {
			return nil
		}
		var row careDeviceRow
		if err := sqlx.GetContext(ctx, tx, &row, careDeviceSelect+
			" WHERE device_id=? FOR UPDATE", deviceID); err != nil {
			return notFound(err)
		}
		if row.Status != "ACTIVE" {
			return errno.ErrInvalidParam.WithMsg("removed device cannot be reviewed")
		}
		if row.Version != expectedVersion {
			return errno.ErrSessionBusy.WithMsg("device version conflict")
		}
		mergedData, err := mergeRecordData(row.DataJSON, reviewJSON)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE inpatient_care_devices
 SET last_reviewed_at_ms=?,last_reviewed_by=?,review_due_at_ms=?,version=version+1,
 data_json=?,updated_at_ms=? WHERE device_id=? AND version=?`,
			now, actorID, nextDueAtMS, mergedData, now, deviceID, expectedVersion); err != nil {
			return err
		}
		if err := insertDeviceReviewTaskTx(ctx, tx, row.PatientId, row.WardId,
			row.NurseStationId, row.DeviceId, row.DeviceType, nextDueAtMS,
			taskID, requestID, actorID, now); err != nil {
			return err
		}
		if err := s.lifecycleEvent(ctx, tx, "CARE_DEVICE", deviceID, "REVIEWED",
			map[string]any{"next_review_due_at_ms": nextDueAtMS, "reason": reason},
			now, now, actorID, requestID); err != nil {
			return err
		}
		return s.audit(ctx, tx, actorID, "CARE_DEVICE_REVIEW", "care_device",
			deviceID, requestID, map[string]any{
				"next_review_due_at_ms": nextDueAtMS, "reason": reason,
				"version": expectedVersion + 1,
			}, now)
	})
	if err != nil {
		return nil, "", err
	}
	device, err := s.GetInpatientCareDevice(ctx, deviceID)
	return device, taskID, err
}

func (s *Store) RemoveInpatientCareDevice(
	ctx context.Context, deviceID string, expectedVersion int64,
	reason, removalJSON, actorID, requestID string,
) (*mra.InpatientCareDeviceDTO, error) {
	now := s.now().UnixMilli()
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		if applied, err := s.operationApplied(ctx, tx, requestID,
			"CARE_DEVICE_REMOVE", deviceID); err != nil {
			return err
		} else if applied {
			return nil
		}
		var row careDeviceRow
		if err := sqlx.GetContext(ctx, tx, &row, careDeviceSelect+
			" WHERE device_id=? FOR UPDATE", deviceID); err != nil {
			return notFound(err)
		}
		if row.Status == "REMOVED" {
			return nil
		}
		if row.Version != expectedVersion {
			return errno.ErrSessionBusy.WithMsg("device version conflict")
		}
		mergedData, err := mergeRecordData(row.DataJSON, removalJSON)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE inpatient_care_devices
 SET status='REMOVED',removed_at_ms=?,removed_by=?,removal_reason=?,
 active_device_slot=NULL,version=version+1,data_json=?,updated_at_ms=?
 WHERE device_id=? AND version=?`,
			now, actorID, reason, mergedData, now, deviceID, expectedVersion); err != nil {
			return err
		}
		if err := s.lifecycleEvent(ctx, tx, "CARE_DEVICE", deviceID, "REMOVED",
			map[string]any{"reason": reason}, now, now, actorID, requestID); err != nil {
			return err
		}
		return s.audit(ctx, tx, actorID, "CARE_DEVICE_REMOVE", "care_device",
			deviceID, requestID, map[string]any{
				"reason": reason, "version": expectedVersion + 1,
			}, now)
	})
	if err != nil {
		return nil, err
	}
	return s.GetInpatientCareDevice(ctx, deviceID)
}

func (s *Store) ListInpatientCareDevices(
	ctx context.Context, encounterNo, status, deviceType string, limit, offset int32,
) ([]*mra.InpatientCareDeviceDTO, error) {
	query := careDeviceSelect + ` WHERE encounter_no=?`
	args := []any{encounterNo}
	if status != "" {
		query += " AND status=?"
		args = append(args, status)
	}
	if deviceType != "" {
		query += " AND device_type=?"
		args = append(args, deviceType)
	}
	query += " ORDER BY status DESC,review_due_at_ms,device_id LIMIT ? OFFSET ?"
	args = append(args, limit, offset)
	var rows []careDeviceRow
	if err := sqlx.SelectContext(ctx, s.db, &rows, query, args...); err != nil {
		return nil, err
	}
	out := make([]*mra.InpatientCareDeviceDTO, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.dto())
	}
	return out, nil
}
