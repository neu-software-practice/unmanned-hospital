package dal

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/jmoiron/sqlx"
	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/dbx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type wardShiftRow struct {
	ShiftId           string `db:"shift_id"`
	WardId            string `db:"ward_id"`
	ShiftType         string `db:"shift_type"`
	CoverageScope     string `db:"coverage_scope"`
	PrimaryStaffId    string `db:"primary_staff_id"`
	BackupStaffId     string `db:"backup_staff_id"`
	EscalationStaffId string `db:"escalation_staff_id"`
	StartsAtMs        int64  `db:"starts_at_ms"`
	EndsAtMs          int64  `db:"ends_at_ms"`
	Status            string `db:"status"`
	RowVersion        int64  `db:"row_version"`
	Reason            string `db:"reason"`
	CreatedAtMs       int64  `db:"created_at_ms"`
}

func (r wardShiftRow) dto() *mra.WardShiftDTO {
	return &mra.WardShiftDTO{
		ShiftId: r.ShiftId, WardId: r.WardId, ShiftType: r.ShiftType,
		CoverageScope: r.CoverageScope, PrimaryStaffId: r.PrimaryStaffId,
		BackupStaffId: r.BackupStaffId, EscalationStaffId: r.EscalationStaffId,
		StartsAtMs: r.StartsAtMs, EndsAtMs: r.EndsAtMs, Status: r.Status,
		Version: r.RowVersion, Reason: r.Reason, CreatedAtMs: r.CreatedAtMs,
	}
}

const wardShiftSelect = `SELECT shift_id,ward_id,shift_type,coverage_scope,primary_staff_id,
 backup_staff_id,escalation_staff_id,starts_at_ms,ends_at_ms,status,row_version,reason,created_at_ms
 FROM ward_shift_schedules`

func (s *Store) CreateWardShift(
	ctx context.Context, item *mra.WardShiftDTO, actorID, requestID string,
) (*mra.WardShiftDTO, error) {
	var existingID string
	if err := s.db.GetContext(ctx, &existingID,
		"SELECT shift_id FROM ward_shift_schedules WHERE request_id=?", requestID); err == nil {
		var row wardShiftRow
		if err := s.db.GetContext(ctx, &row, wardShiftSelect+" WHERE shift_id=?", existingID); err != nil {
			return nil, err
		}
		return row.dto(), nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	now := s.now().UnixMilli()
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		var enabled bool
		if err := tx.GetContext(ctx, &enabled, "SELECT enabled FROM wards WHERE ward_id=?",
			item.WardId); err != nil {
			return notFound(err)
		}
		if !enabled {
			return errno.ErrInvalidParam.WithMsg("ward is disabled")
		}
		var overlap int
		if err := tx.GetContext(ctx, &overlap, `SELECT COUNT(*) FROM ward_shift_schedules
 WHERE primary_staff_id=? AND status IN ('DRAFT','PUBLISHED')
 AND starts_at_ms<? AND ends_at_ms>?`,
			item.PrimaryStaffId, item.EndsAtMs, item.StartsAtMs); err != nil {
			return err
		}
		if overlap > 0 {
			return errno.ErrSessionBusy.WithMsg("staff already has an overlapping ward shift")
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO ward_shift_schedules
 (shift_id,ward_id,shift_type,coverage_scope,primary_staff_id,backup_staff_id,
 escalation_staff_id,starts_at_ms,ends_at_ms,status,published_by,published_at_ms,
 row_version,reason,request_id,created_by,created_at_ms,updated_at_ms)
 VALUES(?,?,?,?,?,?,?,?,?, 'DRAFT','',0,1,?,?,?,?,?)`,
			item.ShiftId, item.WardId, item.ShiftType, item.CoverageScope,
			item.PrimaryStaffId, item.BackupStaffId, item.EscalationStaffId,
			item.StartsAtMs, item.EndsAtMs, item.Reason, requestID, actorID, now, now); err != nil {
			return duplicateConflict(err, "shift request already applied")
		}
		return s.audit(ctx, tx, actorID, "WARD_SHIFT_CREATE", "ward_shift", item.ShiftId,
			requestID, map[string]any{
				"ward_id": item.WardId, "primary_staff_id": item.PrimaryStaffId,
				"starts_at_ms": item.StartsAtMs, "ends_at_ms": item.EndsAtMs,
			}, now)
	})
	if err != nil {
		return nil, err
	}
	var row wardShiftRow
	if err := s.db.GetContext(ctx, &row, wardShiftSelect+" WHERE shift_id=?", item.ShiftId); err != nil {
		return nil, notFound(err)
	}
	return row.dto(), nil
}

func (s *Store) SetWardShiftPublished(
	ctx context.Context, shiftID string, published bool, expectedVersion int64,
	reason, actorID, requestID string,
) (*mra.WardShiftDTO, error) {
	now := s.now().UnixMilli()
	next := "DRAFT"
	if published {
		next = "PUBLISHED"
	}
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		if applied, err := s.operationApplied(ctx, tx, requestID,
			"WARD_SHIFT_PUBLISH", shiftID); err != nil {
			return err
		} else if applied {
			return nil
		}
		var row wardShiftRow
		if err := sqlx.GetContext(ctx, tx, &row, wardShiftSelect+" WHERE shift_id=? FOR UPDATE",
			shiftID); err != nil {
			return notFound(err)
		}
		if row.RowVersion != expectedVersion {
			return errno.ErrSessionBusy.WithMsg("shift version conflict")
		}
		if row.Status == "CANCELLED" {
			return errno.ErrInvalidParam.WithMsg("cancelled shift cannot be republished")
		}
		if row.Status == next {
			return nil
		}
		if _, err := tx.ExecContext(ctx, `UPDATE ward_shift_schedules
 SET status=?,published_by=?,published_at_ms=?,row_version=row_version+1,
 reason=?,updated_at_ms=? WHERE shift_id=? AND row_version=?`,
			next, actorID, now, reason, now, shiftID, expectedVersion); err != nil {
			return err
		}
		return s.audit(ctx, tx, actorID, "WARD_SHIFT_PUBLISH", "ward_shift", shiftID,
			requestID, map[string]any{
				"published": published, "reason": reason, "version": expectedVersion + 1,
			}, now)
	})
	if err != nil {
		return nil, err
	}
	var row wardShiftRow
	if err := s.db.GetContext(ctx, &row, wardShiftSelect+" WHERE shift_id=?", shiftID); err != nil {
		return nil, notFound(err)
	}
	return row.dto(), nil
}

func (s *Store) ListWardShifts(
	ctx context.Context, wardID, status string, fromMS, toMS int64,
	limit, offset int32,
) ([]*mra.WardShiftDTO, error) {
	query := wardShiftSelect + " WHERE 1=1"
	args := []any{}
	if wardID != "" {
		query += " AND ward_id=?"
		args = append(args, wardID)
	}
	if status != "" {
		query += " AND status=?"
		args = append(args, status)
	}
	if fromMS > 0 {
		query += " AND ends_at_ms>?"
		args = append(args, fromMS)
	}
	if toMS > 0 {
		query += " AND starts_at_ms<?"
		args = append(args, toMS)
	}
	query += " ORDER BY starts_at_ms,shift_id LIMIT ? OFFSET ?"
	args = append(args, limit, offset)
	var rows []wardShiftRow
	if err := sqlx.SelectContext(ctx, s.db, &rows, query, args...); err != nil {
		return nil, err
	}
	out := make([]*mra.WardShiftDTO, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.dto())
	}
	return out, nil
}

type attendingChangeRow struct {
	ChangeId        string `db:"change_id"`
	EncounterNo     string `db:"encounter_no"`
	PatientId       string `db:"patient_id"`
	WardId          string `db:"ward_id"`
	FromDoctorId    string `db:"from_doctor_id"`
	ToDoctorId      string `db:"to_doctor_id"`
	EffectiveAtMs   int64  `db:"effective_at_ms"`
	Reason          string `db:"reason"`
	PendingItemsRaw []byte `db:"pending_items_json"`
	Status          string `db:"status"`
	AcceptedAtMs    int64  `db:"accepted_at_ms"`
	RowVersion      int64  `db:"row_version"`
}

func (r attendingChangeRow) dto() *mra.AttendingDoctorChangeDTO {
	return &mra.AttendingDoctorChangeDTO{
		ChangeId: r.ChangeId, EncounterNo: r.EncounterNo, PatientId: r.PatientId,
		WardId: r.WardId, FromDoctorId: r.FromDoctorId, ToDoctorId: r.ToDoctorId,
		EffectiveAtMs: r.EffectiveAtMs, Reason: r.Reason,
		PendingItemsJson: string(r.PendingItemsRaw), Status: r.Status,
		AcceptedAtMs: r.AcceptedAtMs, Version: r.RowVersion,
	}
}

const attendingChangeSelect = `SELECT change_id,encounter_no,patient_id,ward_id,
 from_doctor_id,to_doctor_id,effective_at_ms,reason,pending_items_json,status,
 accepted_at_ms,row_version FROM attending_doctor_changes`

func (s *Store) ChangeAttendingDoctor(
	ctx context.Context, encounterNo, toDoctorID string,
	effectiveAtMS int64, pendingItemsJSON, reason string,
	expectedVersion int64, actorID, requestID, changeID string,
) (*mra.AttendingDoctorChangeDTO, error) {
	now := s.now().UnixMilli()
	if effectiveAtMS <= 0 {
		effectiveAtMS = now
	}
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		encounter, err := getEncounterBy(ctx, tx, "encounter_no=?", encounterNo, true)
		if err != nil {
			return notFound(err)
		}
		if encounter.Version != expectedVersion {
			return errno.ErrSessionBusy.WithMsg("encounter version conflict")
		}
		if encounter.Status != "IN_HOSPITAL" && encounter.Status != "ADMITTED" {
			return errno.ErrInvalidParam.WithMsg("encounter is not active")
		}
		if encounter.AttendingDoctorId == toDoctorID {
			return errno.ErrInvalidParam.WithMsg("doctor is already attending")
		}
		var pending int
		if err := tx.GetContext(ctx, &pending, `SELECT COUNT(*) FROM attending_doctor_changes
 WHERE encounter_no=? AND status IN ('PENDING','ACCEPTED')`, encounterNo); err != nil {
			return err
		}
		if pending > 0 {
			return errno.ErrSessionBusy.WithMsg("encounter already has a pending attending change")
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO attending_doctor_changes
 (change_id,encounter_no,patient_id,ward_id,from_doctor_id,to_doctor_id,effective_at_ms,
 reason,pending_items_json,status,accepted_at_ms,row_version,request_id,created_by,created_at_ms)
 VALUES(?,?,?,?,?,?,?,?,?, 'PENDING',0,1,?,?,?)`,
			changeID, encounterNo, encounter.PatientId, encounter.WardId,
			encounter.AttendingDoctorId, toDoctorID, effectiveAtMS, reason,
			pendingItemsJSON, requestID, actorID, now); err != nil {
			return duplicateConflict(err, "attending doctor change request already applied")
		}
		return s.audit(ctx, tx, actorID, "ATTENDING_DOCTOR_CHANGE_REQUEST", "encounter",
			encounterNo, requestID, map[string]any{
				"change_id": changeID, "from": encounter.AttendingDoctorId,
				"to": toDoctorID, "effective_at_ms": effectiveAtMS,
			}, now)
	})
	if err != nil {
		return nil, err
	}
	var row attendingChangeRow
	if err := sqlx.GetContext(ctx, s.db, &row, attendingChangeSelect+" WHERE change_id=?",
		changeID); err != nil {
		return nil, notFound(err)
	}
	return row.dto(), nil
}

func (s *Store) AcceptAttendingDoctorChange(
	ctx context.Context, changeID string, expectedVersion int64,
	actorID, requestID string,
) (*mra.AttendingDoctorChangeDTO, error) {
	now := s.now().UnixMilli()
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		if applied, err := s.operationApplied(ctx, tx, requestID,
			"ATTENDING_DOCTOR_CHANGE_ACCEPT", changeID); err != nil {
			return err
		} else if applied {
			return nil
		}
		var row attendingChangeRow
		if err := sqlx.GetContext(ctx, tx, &row, attendingChangeSelect+
			" WHERE change_id=? FOR UPDATE", changeID); err != nil {
			return notFound(err)
		}
		if row.Status == "COMPLETED" {
			return nil
		}
		if row.RowVersion != expectedVersion {
			return errno.ErrSessionBusy.WithMsg("attending change version conflict")
		}
		if row.Status != "PENDING" || row.ToDoctorId != actorID {
			return errno.ErrInvalidParam.WithMsg("only target doctor can accept pending change")
		}
		status := "ACCEPTED"
		if row.EffectiveAtMs <= now {
			status = "COMPLETED"
			if err := applyAttendingDoctorChangeTx(ctx, tx, &row, now, actorID, requestID); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE attending_doctor_changes SET status=?,
 accepted_at_ms=?,row_version=row_version+1 WHERE change_id=? AND row_version=?`,
			status, now, changeID, expectedVersion); err != nil {
			return err
		}
		return s.audit(ctx, tx, actorID, "ATTENDING_DOCTOR_CHANGE_ACCEPT", "encounter",
			row.EncounterNo, requestID, map[string]any{
				"change_id": changeID, "status": status, "version": expectedVersion + 1,
			}, now)
	})
	if err != nil {
		return nil, err
	}
	var row attendingChangeRow
	if err := sqlx.GetContext(ctx, s.db, &row, attendingChangeSelect+" WHERE change_id=?",
		changeID); err != nil {
		return nil, notFound(err)
	}
	return row.dto(), nil
}

func (s *Store) GetAttendingDoctorChange(
	ctx context.Context, changeID string,
) (*mra.AttendingDoctorChangeDTO, error) {
	var row attendingChangeRow
	if err := sqlx.GetContext(ctx, s.db, &row, attendingChangeSelect+" WHERE change_id=?",
		changeID); err != nil {
		return nil, notFound(err)
	}
	return row.dto(), nil
}

func applyAttendingDoctorChangeTx(
	ctx context.Context, tx *sqlx.Tx, change *attendingChangeRow,
	now int64, actorID, requestID string,
) error {
	encounter, err := getEncounterBy(ctx, tx, "encounter_no=?", change.EncounterNo, true)
	if err != nil {
		return notFound(err)
	}
	if encounter.AttendingDoctorId != change.FromDoctorId {
		return errno.ErrSessionBusy.WithMsg("attending doctor changed concurrently")
	}
	if _, err := tx.ExecContext(ctx, `UPDATE inpatient_encounters SET attending_doctor_id=?,
 version=version+1,updated_at_ms=? WHERE encounter_no=? AND version=?`,
		change.ToDoctorId, now, change.EncounterNo, encounter.Version); err != nil {
		return err
	}
	payload, err := jsonValue(map[string]any{
		"change_id": change.ChangeId, "from": change.FromDoctorId,
		"to": change.ToDoctorId, "pending_items_json": string(change.PendingItemsRaw),
		"reason": change.Reason,
	})
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO encounter_events
 (event_id,encounter_no,event_type,payload_json,effective_at_ms,recorded_at_ms,
 actor_id,request_id,idempotency_key) VALUES(?,?,?,?,?,?,?,?,?)`,
		newID("EEV_"), change.EncounterNo, "ATTENDING_DOCTOR_CHANGE", payload,
		change.EffectiveAtMs, now, actorID, requestID,
		fmt.Sprintf("attending-change:%s", change.ChangeId))
	return duplicateConflict(err, "attending change already applied")
}

func (s *Store) ApplyDueAttendingDoctorChangesOnce(ctx context.Context) (bool, error) {
	now := s.now().UnixMilli()
	var ids []string
	if err := sqlx.SelectContext(ctx, s.db, &ids, `SELECT change_id FROM attending_doctor_changes
 WHERE status='ACCEPTED' AND effective_at_ms<=? ORDER BY effective_at_ms LIMIT 100`, now); err != nil {
		return false, err
	}
	processed := false
	var firstErr error
	for _, changeID := range ids {
		changed, err := s.applyDueAttendingChange(ctx, changeID, now)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		processed = processed || changed
	}
	return processed, firstErr
}

func (s *Store) applyDueAttendingChange(ctx context.Context, changeID string, now int64) (bool, error) {
	changed := false
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		var row attendingChangeRow
		if err := sqlx.GetContext(ctx, tx, &row, attendingChangeSelect+
			" WHERE change_id=? FOR UPDATE", changeID); err != nil {
			return err
		}
		if row.Status != "ACCEPTED" || row.EffectiveAtMs > now {
			return nil
		}
		if err := applyAttendingDoctorChangeTx(ctx, tx, &row, now,
			"SYSTEM_DOCTOR_CHANGE", "ATTENDING_CHANGE_APPLY:"+changeID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE attending_doctor_changes SET status='COMPLETED',
 row_version=row_version+1 WHERE change_id=? AND status='ACCEPTED'`, changeID); err != nil {
			return err
		}
		changed = true
		return nil
	})
	if err != nil {
		return false, err
	}
	return changed, nil
}

func (s *Store) GetNurseStationBoard(
	ctx context.Context, nurseStationID string, taskLimit int32,
) (*mra.NurseStationBoardDTO, error) {
	station, err := s.GetNurseStation(ctx, nurseStationID)
	if err != nil {
		return nil, err
	}
	board := &mra.NurseStationBoardDTO{
		NurseStationId: station.NurseStationId, WardId: station.WardId,
		GeneratedAtMs: s.now().UnixMilli(),
	}
	var bedRows []bedRow
	if err := sqlx.SelectContext(ctx, s.db, &bedRows, bedSelect+
		" WHERE nurse_station_id=? ORDER BY room_no,bed_no", nurseStationID); err != nil {
		return nil, err
	}
	for _, row := range bedRows {
		board.Beds = append(board.Beds, row.dto())
	}
	rows := []struct {
		EncounterNo       string `db:"encounter_no"`
		PatientId         string `db:"patient_id"`
		WardId            string `db:"ward_id"`
		BedId             string `db:"bed_id"`
		AttendingDoctorId string `db:"attending_doctor_id"`
		NursingLevel      string `db:"nursing_level"`
		AdmittedAtMs      int64  `db:"admitted_at_ms"`
		ProfileJSON       []byte `db:"profile_json"`
		IsolationKind     string `db:"isolation_kind"`
	}{}
	if err := sqlx.SelectContext(ctx, s.db, &rows, `SELECT e.encounter_no,e.patient_id,
 e.ward_id,e.bed_id,e.attending_doctor_id,e.nursing_level,e.admitted_at_ms,
 c.profile_json,b.isolation_kind FROM inpatient_encounters e
 JOIN beds b ON b.bed_id=e.bed_id
 JOIN inpatient_cases c ON c.case_no=e.case_no
 WHERE b.nurse_station_id=? AND e.status IN ('ADMITTED','IN_HOSPITAL','DISCHARGE_PENDING')
 ORDER BY b.room_no,b.bed_no`, nurseStationID); err != nil {
		return nil, err
	}
	for _, row := range rows {
		profile, err := decodeJSON[*mra.CaseProfile](row.ProfileJSON)
		if err != nil {
			return nil, err
		}
		risks := make([]string, 0, 1+len(profile.Allergies))
		for _, allergy := range profile.Allergies {
			risks = append(risks, "ALLERGY:"+allergy)
		}
		if row.IsolationKind != "" {
			risks = append(risks, "ISOLATION:"+row.IsolationKind)
		}
		currentLevel, _ := s.currentNursingLevel(ctx, row.EncounterNo)
		if currentLevel != "" {
			row.NursingLevel = currentLevel
		}
		board.Patients = append(board.Patients, &mra.NurseStationPatientDTO{
			EncounterNo: row.EncounterNo, PatientId: row.PatientId,
			DisplayName: profile.DisplayName, Gender: profile.Gender, Age: profile.Age,
			WardId: row.WardId, BedId: row.BedId, NurseStationId: nurseStationID,
			AttendingDoctorId: row.AttendingDoctorId, NursingLevel: row.NursingLevel,
			AdmittedAtMs: row.AdmittedAtMs, IsolationKind: row.IsolationKind,
			RiskSummary: risks,
		})
	}
	tasks, err := s.ListNursingTasks(ctx, "", station.WardId, nurseStationID, "", "",
		"", taskLimit, 0)
	if err != nil {
		return nil, err
	}
	board.Tasks = tasks
	handovers, err := s.ListClinicalHandovers(ctx, "", station.WardId, nurseStationID,
		"", "PENDING", taskLimit, 0)
	if err != nil {
		return nil, err
	}
	board.Handovers = handovers
	for _, task := range tasks {
		if (task.Status == "PENDING" || task.Status == "IN_PROGRESS") &&
			task.DueAtMs < board.GeneratedAtMs {
			board.Alerts = append(board.Alerts, "OVERDUE_TASK:"+task.TaskId)
		}
	}
	for _, bed := range board.Beds {
		if bed.Status == "CLEANING" {
			board.Alerts = append(board.Alerts, "CLEANING_BED:"+bed.BedId)
		}
	}
	return board, nil
}

func (s *Store) currentNursingLevel(ctx context.Context, encounterNo string) (string, error) {
	var items []string
	if err := sqlx.SelectContext(ctx, s.db, &items, `SELECT nursing_level
 FROM patient_nursing_levels WHERE encounter_no=? AND active_encounter_slot=1`, encounterNo); err != nil {
		return "", err
	}
	if len(items) == 1 {
		return items[0], nil
	}
	return "", nil
}
