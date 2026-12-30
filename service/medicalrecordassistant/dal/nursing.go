package dal

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"sort"

	"github.com/jmoiron/sqlx"
	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/dbx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordassistant/biz"
)

type nursingLevelRow struct {
	LevelOrderId     string `db:"level_order_id"`
	EncounterNo      string `db:"encounter_no"`
	PatientId        string `db:"patient_id"`
	WardId           string `db:"ward_id"`
	NursingLevel     string `db:"nursing_level"`
	Basis            string `db:"basis"`
	EffectiveFromMs  int64  `db:"effective_from_ms"`
	EffectiveUntilMs int64  `db:"effective_until_ms"`
	StandardId       string `db:"standard_id"`
	OrderedBy        string `db:"ordered_by"`
	RowVersion       int64  `db:"row_version"`
	CreatedAtMs      int64  `db:"created_at_ms"`
}

func (r nursingLevelRow) dto() *mra.NursingLevelDTO {
	return &mra.NursingLevelDTO{
		LevelOrderId: r.LevelOrderId, EncounterNo: r.EncounterNo, PatientId: r.PatientId,
		WardId: r.WardId, NursingLevel: r.NursingLevel, Basis: r.Basis,
		EffectiveFromMs: r.EffectiveFromMs, EffectiveUntilMs: r.EffectiveUntilMs,
		StandardId: r.StandardId, OrderedBy: r.OrderedBy, Version: r.RowVersion,
		CreatedAtMs: r.CreatedAtMs,
	}
}

const nursingLevelSelect = `SELECT level_order_id,encounter_no,patient_id,ward_id,
 nursing_level,basis,effective_from_ms,effective_until_ms,standard_id,ordered_by,
 row_version,created_at_ms FROM patient_nursing_levels`

func (s *Store) SetPatientNursingLevel(
	ctx context.Context, encounterNo, nursingLevel, basis string,
	effectiveFromMS, expectedVersion int64,
	reason, actorID, requestID, orderID string,
) (*mra.NursingLevelDTO, error) {
	now := s.now().UnixMilli()
	if effectiveFromMS <= 0 {
		effectiveFromMS = now
	}
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		if applied, err := s.operationApplied(ctx, tx, requestID,
			"PATIENT_NURSING_LEVEL_SET", encounterNo); err != nil {
			return err
		} else if applied {
			return nil
		}
		encounter, err := getEncounterBy(ctx, tx, "encounter_no=?", encounterNo, true)
		if err != nil {
			return notFound(err)
		}
		if encounter.Version != expectedVersion {
			return errno.ErrSessionBusy.WithMsg("encounter version conflict")
		}
		if encounter.Status == "DISCHARGED" || encounter.Status == "ARCHIVED" {
			return errno.ErrInvalidParam.WithMsg("closed encounter cannot change nursing level")
		}
		standard, err := currentWardStandardTx(ctx, tx, encounter.WardId, effectiveFromMS)
		if err != nil {
			return errno.ErrInvalidParam.WithMsg("ward has no effective service standard")
		}
		supported, err := decodeJSON[[]string](standard.SupportedCareLevelsRaw)
		if err != nil {
			return err
		}
		if !slices.Contains(supported, nursingLevel) {
			return errno.ErrInvalidParam.WithMsg("ward standard does not support this nursing level")
		}
		var current nursingLevelRow
		err = tx.GetContext(ctx, &current, nursingLevelSelect+
			" WHERE encounter_no=? AND active_encounter_slot=1 FOR UPDATE", encounterNo)
		if err == nil {
			if effectiveFromMS <= current.EffectiveFromMs {
				return errno.ErrSessionBusy.WithMsg("nursing level effective time must advance")
			}
			if _, err := tx.ExecContext(ctx, `UPDATE patient_nursing_levels
 SET effective_until_ms=?,ended_by=?,reason=?,active_encounter_slot=NULL,row_version=row_version+1
 WHERE level_order_id=?`, effectiveFromMS, actorID, reason, current.LevelOrderId); err != nil {
				return err
			}
		} else if !errors.Is(err, sql.ErrNoRows) {
			return err
		} else if encounter.NursingLevel != "" {
			baselineStart := encounter.AdmittedAtMs
			if baselineStart <= 0 {
				baselineStart = encounter.RecordedAtMs
			}
			if baselineStart < effectiveFromMS {
				if _, err := tx.ExecContext(ctx, `INSERT INTO patient_nursing_levels
 (level_order_id,encounter_no,patient_id,ward_id,nursing_level,basis,effective_from_ms,
 effective_until_ms,standard_id,ordered_by,ended_by,reason,row_version,
 active_encounter_slot,request_id,created_at_ms)
 VALUES(?,?,?,?,?,'INITIAL',?,?,?,?,?,?,1,NULL,?,?)`,
					newID("LVL_"), encounterNo, encounter.PatientId, encounter.WardId,
					encounter.NursingLevel, baselineStart, effectiveFromMS,
					encounter.StandardId, encounter.AttendingDoctorId, actorID,
					"initial nursing level snapshot", newID("LVL_BASE_"), now); err != nil {
					return duplicateConflict(err, "nursing level baseline already applied")
				}
			}
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO patient_nursing_levels
 (level_order_id,encounter_no,patient_id,ward_id,nursing_level,basis,effective_from_ms,
 effective_until_ms,standard_id,ordered_by,ended_by,reason,row_version,active_encounter_slot,
 request_id,created_at_ms)
 VALUES(?,?,?,?,?,?,?,0,?,?,'',?,1,1,?,?)`,
			orderID, encounterNo, encounter.PatientId, encounter.WardId, nursingLevel,
			basis, effectiveFromMS, standard.StandardId, actorID, reason, requestID, now); err != nil {
			return duplicateConflict(err, "nursing level change already applied")
		}
		if _, err := tx.ExecContext(ctx, `UPDATE inpatient_encounters
 SET nursing_level=?,version=version+1,updated_at_ms=? WHERE encounter_no=? AND version=?`,
			nursingLevel, now, encounterNo, expectedVersion); err != nil {
			return err
		}
		if err := s.lifecycleEvent(ctx, tx, "PATIENT_NURSING_LEVEL", orderID, "CHANGED",
			map[string]any{
				"encounter_no": encounterNo, "from": encounter.NursingLevel,
				"to": nursingLevel, "basis": basis, "standard_id": standard.StandardId,
				"effective_from_ms": effectiveFromMS, "reason": reason,
			}, effectiveFromMS, now, actorID, requestID); err != nil {
			return err
		}
		return s.audit(ctx, tx, actorID, "PATIENT_NURSING_LEVEL_SET", "encounter",
			encounterNo, requestID, map[string]any{
				"level_order_id": orderID, "nursing_level": nursingLevel,
				"standard_id": standard.StandardId,
			}, now)
	})
	if err != nil {
		return nil, err
	}
	var row nursingLevelRow
	if err := sqlx.GetContext(ctx, s.db, &row, nursingLevelSelect+
		" WHERE level_order_id=?", orderID); err != nil {
		return nil, notFound(err)
	}
	return row.dto(), nil
}

func (s *Store) ListPatientNursingLevels(
	ctx context.Context, encounterNo string, includeHistory bool, limit, offset int32,
) ([]*mra.NursingLevelDTO, error) {
	query := nursingLevelSelect + " WHERE encounter_no=?"
	if !includeHistory {
		query += " AND active_encounter_slot=1"
	}
	query += " ORDER BY effective_from_ms DESC,level_order_id DESC LIMIT ? OFFSET ?"
	var rows []nursingLevelRow
	if err := sqlx.SelectContext(ctx, s.db, &rows, query, encounterNo, limit, offset); err != nil {
		return nil, err
	}
	out := make([]*mra.NursingLevelDTO, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.dto())
	}
	return out, nil
}

type nursingTaskRow struct {
	TaskId              string `db:"task_id"`
	EncounterNo         string `db:"encounter_no"`
	PatientId           string `db:"patient_id"`
	WardId              string `db:"ward_id"`
	NurseStationId      string `db:"nurse_station_id"`
	TaskType            string `db:"task_type"`
	Title               string `db:"title"`
	Requirements        string `db:"requirements"`
	Priority            string `db:"priority"`
	PlannedAtMs         int64  `db:"planned_at_ms"`
	DueAtMs             int64  `db:"due_at_ms"`
	AssignedStaffId     string `db:"assigned_staff_id"`
	Status              string `db:"status"`
	ResultJSON          []byte `db:"result_json"`
	Abnormal            bool   `db:"abnormal"`
	DoubleCheckRequired bool   `db:"double_check_required"`
	PrimaryStaffId      string `db:"primary_staff_id"`
	CheckerStaffId      string `db:"checker_staff_id"`
	CompletedAtMs       int64  `db:"completed_at_ms"`
	RowVersion          int64  `db:"row_version"`
	Demo                bool   `db:"demo"`
	SourceType          string `db:"source_type"`
	SourceId            string `db:"source_id"`
	SourceVersion       int64  `db:"source_version"`
}

func (r nursingTaskRow) dto() *mra.NursingTaskDTO {
	return &mra.NursingTaskDTO{
		TaskId: r.TaskId, EncounterNo: r.EncounterNo, PatientId: r.PatientId,
		WardId: r.WardId, NurseStationId: r.NurseStationId, TaskType: r.TaskType,
		Title: r.Title, Requirements: r.Requirements, Priority: r.Priority,
		PlannedAtMs: r.PlannedAtMs, DueAtMs: r.DueAtMs,
		AssignedStaffId: r.AssignedStaffId, Status: r.Status,
		ResultJson: string(r.ResultJSON), Abnormal: r.Abnormal,
		DoubleCheckRequired: r.DoubleCheckRequired, PrimaryStaffId: r.PrimaryStaffId,
		CheckerStaffId: r.CheckerStaffId, CompletedAtMs: r.CompletedAtMs,
		Version: r.RowVersion, Demo: r.Demo,
		SourceType: r.SourceType, SourceId: r.SourceId,
		SourceVersion: r.SourceVersion,
	}
}

const nursingTaskSelect = `SELECT task_id,encounter_no,patient_id,ward_id,nurse_station_id,
 task_type,title,requirements,priority,planned_at_ms,due_at_ms,assigned_staff_id,status,
 result_json,abnormal,double_check_required,primary_staff_id,checker_staff_id,completed_at_ms,
 row_version,demo,source_type,source_id,source_version FROM nursing_tasks`

func (s *Store) CreateNursingTask(
	ctx context.Context, item *mra.NursingTaskDTO, actorID, requestID string,
) (*mra.NursingTaskDTO, error) {
	if item.Status == "" {
		item.Status = "PENDING"
	}
	now := s.now().UnixMilli()
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		if applied, err := s.operationApplied(ctx, tx, requestID,
			"NURSING_TASK_CREATE", item.TaskId); err != nil {
			return err
		} else if applied {
			return nil
		}
		encounter, err := getEncounterBy(ctx, tx, "encounter_no=?", item.EncounterNo, false)
		if err != nil {
			return notFound(err)
		}
		if encounter.Status != "IN_HOSPITAL" && encounter.Status != "ADMITTED" {
			return errno.ErrInvalidParam.WithMsg("encounter is not active")
		}
		var station struct {
			WardID  string `db:"ward_id"`
			Enabled bool   `db:"enabled"`
		}
		if err := tx.GetContext(ctx, &station, `SELECT ward_id,enabled FROM nurse_stations
 WHERE nurse_station_id=?`, item.NurseStationId); err != nil {
			return notFound(err)
		}
		if !station.Enabled || station.WardID != encounter.WardId {
			return errno.ErrInvalidParam.WithMsg("nurse station does not serve current encounter ward")
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO nursing_tasks
 (task_id,encounter_no,patient_id,ward_id,nurse_station_id,task_type,title,requirements,
 priority,planned_at_ms,due_at_ms,assigned_staff_id,status,result_json,abnormal,
 double_check_required,primary_staff_id,checker_staff_id,started_at_ms,completed_at_ms,
 row_version,demo,source_type,source_id,source_version,request_id,created_by,
 created_at_ms,updated_at_ms)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?, 'PENDING',JSON_OBJECT(),0,?,'','',0,0,1,?,
 ?,?,?,?,?,?,?)`,
			item.TaskId, item.EncounterNo, encounter.PatientId, encounter.WardId,
			item.NurseStationId, item.TaskType, item.Title, item.Requirements,
			item.Priority, item.PlannedAtMs, item.DueAtMs, item.AssignedStaffId,
			item.DoubleCheckRequired, item.Demo, item.SourceType, item.SourceId,
			item.SourceVersion, requestID, actorID, now, now); err != nil {
			return duplicateConflict(err, "nursing task request already applied")
		}
		if err := s.lifecycleEvent(ctx, tx, "NURSING_TASK", item.TaskId, "CREATED",
			map[string]any{
				"encounter_no": item.EncounterNo, "task_type": item.TaskType,
				"priority": item.Priority, "due_at_ms": item.DueAtMs,
			}, now, now, actorID, requestID); err != nil {
			return err
		}
		return s.audit(ctx, tx, actorID, "NURSING_TASK_CREATE", "nursing_task", item.TaskId,
			requestID, map[string]any{"encounter_no": item.EncounterNo}, now)
	})
	if err != nil {
		return nil, err
	}
	var row nursingTaskRow
	if err := sqlx.GetContext(ctx, s.db, &row, nursingTaskSelect+" WHERE task_id=?", item.TaskId); err != nil {
		return nil, notFound(err)
	}
	return row.dto(), nil
}

func (s *Store) GetNursingTask(ctx context.Context, taskID string) (*mra.NursingTaskDTO, error) {
	var row nursingTaskRow
	if err := sqlx.GetContext(ctx, s.db, &row, nursingTaskSelect+" WHERE task_id=?", taskID); err != nil {
		return nil, notFound(err)
	}
	return row.dto(), nil
}

func (s *Store) FindNursingTaskByRequest(
	ctx context.Context, requestID string,
) (*mra.NursingTaskDTO, error) {
	var row nursingTaskRow
	if err := sqlx.GetContext(ctx, s.db, &row, nursingTaskSelect+
		" WHERE request_id=?", requestID); err != nil {
		return nil, notFound(err)
	}
	return row.dto(), nil
}

func (s *Store) AssignNursingTask(
	ctx context.Context, taskID, assignedStaffID string, expectedVersion int64,
	reason, actorID, requestID string,
) (*mra.NursingTaskDTO, error) {
	now := s.now().UnixMilli()
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		if applied, err := s.operationApplied(ctx, tx, requestID, "NURSING_TASK_ASSIGN", taskID); err != nil {
			return err
		} else if applied {
			return nil
		}
		var row nursingTaskRow
		if err := sqlx.GetContext(ctx, tx, &row, nursingTaskSelect+" WHERE task_id=? FOR UPDATE",
			taskID); err != nil {
			return notFound(err)
		}
		if row.RowVersion != expectedVersion {
			return errno.ErrSessionBusy.WithMsg("nursing task version conflict")
		}
		if row.Status != "PENDING" && row.Status != "IN_PROGRESS" {
			return errno.ErrInvalidParam.WithMsg("completed nursing task cannot be reassigned")
		}
		if _, err := tx.ExecContext(ctx, `UPDATE nursing_tasks SET assigned_staff_id=?,
 row_version=row_version+1,updated_at_ms=? WHERE task_id=? AND row_version=?`,
			assignedStaffID, now, taskID, expectedVersion); err != nil {
			return err
		}
		if err := s.lifecycleEvent(ctx, tx, "NURSING_TASK", taskID, "ASSIGNED",
			map[string]any{"from": row.AssignedStaffId, "to": assignedStaffID, "reason": reason},
			now, now, actorID, requestID); err != nil {
			return err
		}
		return s.audit(ctx, tx, actorID, "NURSING_TASK_ASSIGN", "nursing_task", taskID,
			requestID, map[string]any{
				"from": row.AssignedStaffId, "to": assignedStaffID,
				"reason": reason, "version": expectedVersion + 1,
			}, now)
	})
	if err != nil {
		return nil, err
	}
	return s.GetNursingTask(ctx, taskID)
}

func (s *Store) UpdateNursingTaskPriority(
	ctx context.Context, taskID, priority string, expectedVersion int64,
	reason, actorID, requestID string,
) (*mra.NursingTaskDTO, error) {
	now := s.now().UnixMilli()
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		if applied, err := s.operationApplied(
			ctx, tx, requestID, "NURSING_TASK_PRIORITY_UPDATE", taskID,
		); err != nil {
			return err
		} else if applied {
			return nil
		}
		var row nursingTaskRow
		if err := sqlx.GetContext(
			ctx, tx, &row, nursingTaskSelect+" WHERE task_id=? FOR UPDATE", taskID,
		); err != nil {
			return notFound(err)
		}
		if row.RowVersion != expectedVersion {
			return errno.ErrSessionBusy.WithMsg("nursing task version conflict")
		}
		if row.Status != "PENDING" && row.Status != "IN_PROGRESS" {
			return errno.ErrInvalidParam.WithMsg("closed nursing task cannot change priority")
		}
		if row.Priority == priority {
			return nil
		}
		if _, err := tx.ExecContext(ctx, `UPDATE nursing_tasks SET priority=?,
 row_version=row_version+1,updated_at_ms=? WHERE task_id=? AND row_version=?`,
			priority, now, taskID, expectedVersion); err != nil {
			return err
		}
		if err := s.lifecycleEvent(ctx, tx, "NURSING_TASK", taskID,
			"PRIORITY_CHANGED", map[string]any{
				"from": row.Priority, "to": priority, "reason": reason,
			}, now, now, actorID, requestID); err != nil {
			return err
		}
		return s.audit(ctx, tx, actorID, "NURSING_TASK_PRIORITY_UPDATE",
			"nursing_task", taskID, requestID, map[string]any{
				"from": row.Priority, "to": priority, "reason": reason,
				"version": expectedVersion + 1,
			}, now)
	})
	if err != nil {
		return nil, err
	}
	return s.GetNursingTask(ctx, taskID)
}

func (s *Store) RescheduleAgentNursingStation(
	ctx context.Context, wardID, nurseStationID string,
	items []biz.AgentNursingTaskRescheduleItem,
	planHash, reason, actorID, requestID string,
) ([]*mra.NursingTaskDTO, error) {
	now := s.now().UnixMilli()
	normalized := append([]biz.AgentNursingTaskRescheduleItem(nil), items...)
	sort.Slice(normalized, func(i, j int) bool {
		return normalized[i].TaskID < normalized[j].TaskID
	})
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		if applied, err := s.operationApplied(
			ctx, tx, requestID, "NURSING_STATION_RESCHEDULE", nurseStationID,
		); err != nil {
			return err
		} else if applied {
			return nil
		}
		rows := make([]nursingTaskRow, 0, len(normalized))
		for _, item := range normalized {
			var row nursingTaskRow
			if err := sqlx.GetContext(
				ctx, tx, &row, nursingTaskSelect+" WHERE task_id=? FOR UPDATE",
				item.TaskID,
			); err != nil {
				return notFound(err)
			}
			if row.WardId != wardID ||
				row.NurseStationId != nurseStationID ||
				row.Status != "PENDING" ||
				row.RowVersion != item.ExpectedVersion {
				return errno.ErrSessionBusy.WithMsg(
					"nursing station task is stale or outside scope",
				)
			}
			rows = append(rows, row)
		}
		for index, row := range rows {
			item := normalized[index]
			if _, err := tx.ExecContext(ctx, `UPDATE nursing_tasks
 SET assigned_staff_id=?,priority=?,due_at_ms=?,
 row_version=row_version+1,updated_at_ms=? WHERE task_id=? AND row_version=?`,
				item.AssignedStaffID, item.Priority, item.DueAtMS, now,
				item.TaskID, item.ExpectedVersion); err != nil {
				return err
			}
			if err := s.lifecycleEvent(
				ctx, tx, "NURSING_TASK", item.TaskID, "STATION_RESCHEDULED",
				map[string]any{
					"plan_hash": planHash, "from_staff_id": row.AssignedStaffId,
					"to_staff_id":   item.AssignedStaffID,
					"from_priority": row.Priority, "to_priority": item.Priority,
					"from_due_at_ms": row.DueAtMs, "to_due_at_ms": item.DueAtMS,
					"reason": reason,
				}, now, now, actorID, requestID,
			); err != nil {
				return err
			}
		}
		return s.audit(
			ctx, tx, actorID, "NURSING_STATION_RESCHEDULE",
			"nurse_station", nurseStationID, requestID,
			map[string]any{
				"ward_id": wardID, "plan_hash": planHash,
				"task_count": len(normalized), "reason": reason,
			}, now,
		)
	})
	if err != nil {
		return nil, err
	}
	out := make([]*mra.NursingTaskDTO, 0, len(normalized))
	for _, item := range normalized {
		task, getErr := s.GetNursingTask(ctx, item.TaskID)
		if getErr != nil {
			return nil, getErr
		}
		out = append(out, task)
	}
	return out, nil
}

func (s *Store) CompleteNursingTask(
	ctx context.Context, taskID, outcome, resultJSON string,
	abnormal, doubleCheckRequired bool, checkerStaffID string,
	expectedVersion int64, reason, actorID, requestID string,
) (*mra.NursingTaskDTO, error) {
	now := s.now().UnixMilli()
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		if applied, err := s.operationApplied(ctx, tx, requestID, "NURSING_TASK_COMPLETE", taskID); err != nil {
			return err
		} else if applied {
			return nil
		}
		var row nursingTaskRow
		if err := sqlx.GetContext(ctx, tx, &row, nursingTaskSelect+" WHERE task_id=? FOR UPDATE",
			taskID); err != nil {
			return notFound(err)
		}
		if row.Status == outcome {
			return nil
		}
		if row.RowVersion != expectedVersion {
			return errno.ErrSessionBusy.WithMsg("nursing task version conflict")
		}
		if row.Status != "PENDING" && row.Status != "IN_PROGRESS" {
			return errno.ErrInvalidParam.WithMsg("nursing task is already closed")
		}
		requiredCheck := row.DoubleCheckRequired || doubleCheckRequired
		if outcome == "COMPLETED" && requiredCheck &&
			(checkerStaffID == "" || checkerStaffID == actorID) {
			return errno.ErrInvalidParam.WithMsg("independent checker is required")
		}
		if _, err := tx.ExecContext(ctx, `UPDATE nursing_tasks
 SET status=?,result_json=?,abnormal=?,double_check_required=?,
 primary_staff_id=?,checker_staff_id=?,completed_at_ms=?,row_version=row_version+1,updated_at_ms=?
 WHERE task_id=? AND row_version=?`,
			outcome, resultJSON, abnormal, requiredCheck, actorID, checkerStaffID,
			now, now, taskID, expectedVersion); err != nil {
			return err
		}
		if err := s.lifecycleEvent(ctx, tx, "NURSING_TASK", taskID, outcome,
			map[string]any{
				"outcome": outcome, "abnormal": abnormal, "primary_staff_id": actorID,
				"checker_staff_id": checkerStaffID, "reason": reason,
			}, now, now, actorID, requestID); err != nil {
			return err
		}
		return s.audit(ctx, tx, actorID, "NURSING_TASK_COMPLETE", "nursing_task", taskID,
			requestID, map[string]any{
				"outcome": outcome, "abnormal": abnormal, "checker_staff_id": checkerStaffID,
				"reason": reason, "version": expectedVersion + 1,
			}, now)
	})
	if err != nil {
		return nil, err
	}
	return s.GetNursingTask(ctx, taskID)
}

func (s *Store) ListNursingTasks(
	ctx context.Context, encounterNo, wardID, nurseStationID, assignedStaffID,
	status, taskType string, limit, offset int32,
) ([]*mra.NursingTaskDTO, error) {
	query := nursingTaskSelect + " WHERE 1=1"
	args := []any{}
	if encounterNo != "" {
		query += " AND encounter_no=?"
		args = append(args, encounterNo)
	}
	if wardID != "" {
		query += " AND ward_id=?"
		args = append(args, wardID)
	}
	if nurseStationID != "" {
		query += " AND nurse_station_id=?"
		args = append(args, nurseStationID)
	}
	if assignedStaffID != "" {
		query += " AND assigned_staff_id=?"
		args = append(args, assignedStaffID)
	}
	if status != "" {
		query += " AND status=?"
		args = append(args, status)
	}
	if taskType != "" {
		query += " AND task_type=?"
		args = append(args, taskType)
	}
	query += ` ORDER BY FIELD(priority,'RESCUE','EMERGENT','URGENT','NORMAL'),due_at_ms,task_id
 LIMIT ? OFFSET ?`
	args = append(args, limit, offset)
	var rows []nursingTaskRow
	if err := sqlx.SelectContext(ctx, s.db, &rows, query, args...); err != nil {
		return nil, err
	}
	out := make([]*mra.NursingTaskDTO, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.dto())
	}
	return out, nil
}

type handoverRow struct {
	HandoverId       string `db:"handover_id"`
	EncounterNo      string `db:"encounter_no"`
	PatientId        string `db:"patient_id"`
	WardId           string `db:"ward_id"`
	NurseStationId   string `db:"nurse_station_id"`
	ShiftCode        string `db:"shift_code"`
	FromStaffId      string `db:"from_staff_id"`
	ToStaffId        string `db:"to_staff_id"`
	Status           string `db:"status"`
	SnapshotJSON     []byte `db:"snapshot_json"`
	HandoverNote     string `db:"handover_note"`
	AcknowledgedAtMs int64  `db:"acknowledged_at_ms"`
	RowVersion       int64  `db:"row_version"`
	CreatedAtMs      int64  `db:"created_at_ms"`
}

func (r handoverRow) dto() *mra.ClinicalHandoverDTO {
	return &mra.ClinicalHandoverDTO{
		HandoverId: r.HandoverId, EncounterNo: r.EncounterNo, PatientId: r.PatientId,
		WardId: r.WardId, NurseStationId: r.NurseStationId, ShiftCode: r.ShiftCode,
		FromStaffId: r.FromStaffId, ToStaffId: r.ToStaffId, Status: r.Status,
		SnapshotJson: string(r.SnapshotJSON), HandoverNote: r.HandoverNote,
		AcknowledgedAtMs: r.AcknowledgedAtMs, Version: r.RowVersion, CreatedAtMs: r.CreatedAtMs,
	}
}

const handoverSelect = `SELECT handover_id,encounter_no,patient_id,ward_id,nurse_station_id,
 shift_code,from_staff_id,to_staff_id,status,snapshot_json,handover_note,
 acknowledged_at_ms,row_version,created_at_ms FROM clinical_handovers`

func (s *Store) CreateClinicalHandover(
	ctx context.Context, handoverID, encounterNo, nurseStationID, shiftCode,
	toStaffID, note, actorID, requestID string,
) (*mra.ClinicalHandoverDTO, error) {
	now := s.now().UnixMilli()
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		if applied, err := s.operationApplied(ctx, tx, requestID,
			"CLINICAL_HANDOVER_CREATE", handoverID); err != nil {
			return err
		} else if applied {
			return nil
		}
		encounter, err := getEncounterBy(ctx, tx, "encounter_no=?", encounterNo, true)
		if err != nil {
			return notFound(err)
		}
		var station struct {
			WardID  string `db:"ward_id"`
			Enabled bool   `db:"enabled"`
		}
		if err := tx.GetContext(ctx, &station, `SELECT ward_id,enabled FROM nurse_stations
 WHERE nurse_station_id=?`, nurseStationID); err != nil {
			return notFound(err)
		}
		if !station.Enabled || station.WardID != encounter.WardId {
			return errno.ErrInvalidParam.WithMsg("nurse station does not serve encounter ward")
		}
		var level string
		if err := tx.GetContext(ctx, &level, `SELECT nursing_level FROM patient_nursing_levels
 WHERE encounter_no=? AND active_encounter_slot=1`, encounterNo); err != nil &&
			!errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if level == "" {
			level = encounter.NursingLevel
		}
		var pendingTasks []struct {
			TaskID  string `db:"task_id"`
			Title   string `db:"title"`
			Status  string `db:"status"`
			DueAtMs int64  `db:"due_at_ms"`
		}
		if err := sqlx.SelectContext(ctx, tx, &pendingTasks, `SELECT task_id,title,status,due_at_ms
 FROM nursing_tasks WHERE encounter_no=? AND status IN ('PENDING','IN_PROGRESS')
 ORDER BY due_at_ms,task_id`, encounterNo); err != nil {
			return err
		}
		snapshot := map[string]any{
			"encounter_no": encounterNo, "patient_id": encounter.PatientId,
			"bed_id": encounter.BedId, "ward_id": encounter.WardId,
			"attending_doctor_id": encounter.AttendingDoctorId,
			"nursing_level":       level, "diagnosis": encounter.AdmissionDiagnosis,
			"chief_complaint": encounter.ChiefComplaint, "pending_tasks": pendingTasks,
			"snapshot_version": encounter.Version, "captured_at_ms": now,
		}
		snapshotRaw, err := json.Marshal(snapshot)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO clinical_handovers
 (handover_id,encounter_no,patient_id,ward_id,nurse_station_id,shift_code,from_staff_id,
 to_staff_id,status,snapshot_json,handover_note,acknowledged_at_ms,row_version,request_id,
 created_at_ms,updated_at_ms)
 VALUES(?,?,?,?,?,?,?,?, 'PENDING',?,?,0,1,?,?,?)`,
			handoverID, encounterNo, encounter.PatientId, encounter.WardId, nurseStationID,
			shiftCode, actorID, toStaffID, snapshotRaw, note, requestID, now, now); err != nil {
			return duplicateConflict(err, "handover request already applied")
		}
		if err := s.lifecycleEvent(ctx, tx, "CLINICAL_HANDOVER", handoverID, "CREATED",
			map[string]any{"encounter_no": encounterNo, "from": actorID, "to": toStaffID},
			now, now, actorID, requestID); err != nil {
			return err
		}
		return s.audit(ctx, tx, actorID, "CLINICAL_HANDOVER_CREATE", "handover",
			handoverID, requestID, map[string]any{"encounter_no": encounterNo, "to": toStaffID}, now)
	})
	if err != nil {
		return nil, err
	}
	var row handoverRow
	if err := sqlx.GetContext(ctx, s.db, &row, handoverSelect+" WHERE handover_id=?", handoverID); err != nil {
		return nil, notFound(err)
	}
	return row.dto(), nil
}

func (s *Store) GetClinicalHandover(
	ctx context.Context, handoverID string,
) (*mra.ClinicalHandoverDTO, error) {
	var row handoverRow
	if err := sqlx.GetContext(ctx, s.db, &row, handoverSelect+" WHERE handover_id=?",
		handoverID); err != nil {
		return nil, notFound(err)
	}
	return row.dto(), nil
}

func (s *Store) AcknowledgeClinicalHandover(
	ctx context.Context, handoverID string, expectedVersion int64,
	reason, actorID, requestID string,
) (*mra.ClinicalHandoverDTO, error) {
	now := s.now().UnixMilli()
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		if applied, err := s.operationApplied(ctx, tx, requestID,
			"CLINICAL_HANDOVER_ACK", handoverID); err != nil {
			return err
		} else if applied {
			return nil
		}
		var row handoverRow
		if err := sqlx.GetContext(ctx, tx, &row, handoverSelect+" WHERE handover_id=? FOR UPDATE",
			handoverID); err != nil {
			return notFound(err)
		}
		if row.Status == "ACKNOWLEDGED" {
			return nil
		}
		if row.RowVersion != expectedVersion {
			return errno.ErrSessionBusy.WithMsg("handover version conflict")
		}
		if row.Status != "PENDING" {
			return errno.ErrInvalidParam.WithMsg("handover cannot be acknowledged")
		}
		if row.ToStaffId != actorID {
			return errno.ErrInvalidParam.WithMsg("only the receiving staff can acknowledge handover")
		}
		if _, err := tx.ExecContext(ctx, `UPDATE clinical_handovers SET status='ACKNOWLEDGED',
 acknowledged_at_ms=?,row_version=row_version+1,updated_at_ms=? WHERE handover_id=? AND row_version=?`,
			now, now, handoverID, expectedVersion); err != nil {
			return err
		}
		if err := s.lifecycleEvent(ctx, tx, "CLINICAL_HANDOVER", handoverID, "ACKNOWLEDGED",
			map[string]any{"reason": reason}, now, now, actorID, requestID); err != nil {
			return err
		}
		return s.audit(ctx, tx, actorID, "CLINICAL_HANDOVER_ACK", "handover", handoverID,
			requestID, map[string]any{"reason": reason, "version": expectedVersion + 1}, now)
	})
	if err != nil {
		return nil, err
	}
	var row handoverRow
	if err := sqlx.GetContext(ctx, s.db, &row, handoverSelect+" WHERE handover_id=?", handoverID); err != nil {
		return nil, notFound(err)
	}
	return row.dto(), nil
}

func (s *Store) ListClinicalHandovers(
	ctx context.Context, encounterNo, wardID, nurseStationID, toStaffID, status string,
	limit, offset int32,
) ([]*mra.ClinicalHandoverDTO, error) {
	query := handoverSelect + " WHERE 1=1"
	args := []any{}
	for _, filter := range []struct {
		value  string
		clause string
	}{
		{encounterNo, " AND encounter_no=?"},
		{wardID, " AND ward_id=?"},
		{nurseStationID, " AND nurse_station_id=?"},
		{toStaffID, " AND to_staff_id=?"},
		{status, " AND status=?"},
	} {
		if filter.value != "" {
			query += filter.clause
			args = append(args, filter.value)
		}
	}
	query += " ORDER BY created_at_ms DESC,handover_id DESC LIMIT ? OFFSET ?"
	args = append(args, limit, offset)
	var rows []handoverRow
	if err := sqlx.SelectContext(ctx, s.db, &rows, query, args...); err != nil {
		return nil, err
	}
	out := make([]*mra.ClinicalHandoverDTO, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.dto())
	}
	return out, nil
}
