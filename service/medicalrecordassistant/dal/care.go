package dal

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/jmoiron/sqlx"
	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/dbx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type careSourceRow struct {
	SourceId           string `db:"source_id"`
	Name               string `db:"name"`
	SourceType         string `db:"source_type"`
	WardId             string `db:"ward_id"`
	TaskCategoriesJSON []byte `db:"task_categories_json"`
	Enabled            bool   `db:"enabled"`
	Demo               bool   `db:"demo"`
	CreatedAtMs        int64  `db:"created_at_ms"`
}

func (r careSourceRow) dto() (*mra.CareSourceDTO, error) {
	categories, err := decodeJSON[[]string](r.TaskCategoriesJSON)
	if err != nil {
		return nil, err
	}
	if categories == nil {
		categories = []string{}
	}
	return &mra.CareSourceDTO{
		SourceId:       r.SourceId,
		Name:           r.Name,
		SourceType:     r.SourceType,
		WardId:         r.WardId,
		TaskCategories: categories,
		Enabled:        r.Enabled,
		Demo:           r.Demo,
		CreatedAtMs:    r.CreatedAtMs,
	}, nil
}

const careSourceSelect = `SELECT source_id,name,source_type,ward_id,task_categories_json,enabled,demo,created_at_ms
 FROM care_sources`

func (s *Store) CreateCareSource(
	ctx context.Context,
	item *mra.CareSourceDTO,
	actorID, requestID string,
) (*mra.CareSourceDTO, error) {
	if existing, err := s.careSourceByRequest(ctx, requestID); err == nil {
		return existing, nil
	} else if !errors.Is(err, errno.ErrNotFound) {
		return nil, err
	}
	categoriesJSON, err := jsonValue(item.TaskCategories)
	if err != nil {
		return nil, err
	}
	var row careSourceRow
	err = dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		var wardEnabled bool
		if err := tx.GetContext(ctx, &wardEnabled,
			"SELECT enabled FROM wards WHERE ward_id=?", item.WardId); err != nil {
			return notFound(err)
		}
		if !wardEnabled {
			return errno.ErrInvalidParam.WithMsg("ward is disabled")
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO care_sources
 (source_id,name,source_type,ward_id,task_categories_json,enabled,demo,request_id,created_at_ms)
 VALUES(?,?,?,?,?,?,?,?,?)`,
			item.SourceId, item.Name, item.SourceType, item.WardId, categoriesJSON,
			item.Enabled, item.Demo, requestID, item.CreatedAtMs); err != nil {
			return duplicateConflict(err, "care source request already applied")
		}
		if err := tx.GetContext(ctx, &row,
			careSourceSelect+" WHERE source_id=?", item.SourceId); err != nil {
			return err
		}
		return s.audit(
			ctx, tx, actorID, "CARE_SOURCE_CREATE", "care_source", item.SourceId, requestID,
			map[string]any{"ward_id": item.WardId, "source_type": item.SourceType}, item.CreatedAtMs,
		)
	})
	if err != nil {
		if errno.CodeOf(err) == errno.ErrSessionBusy.Code {
			if existing, getErr := s.careSourceByRequest(ctx, requestID); getErr == nil {
				return existing, nil
			}
		}
		return nil, err
	}
	return row.dto()
}

func (s *Store) careSourceByRequest(
	ctx context.Context, requestID string,
) (*mra.CareSourceDTO, error) {
	var row careSourceRow
	if err := s.db.GetContext(ctx, &row,
		careSourceSelect+" WHERE request_id=?", requestID); err != nil {
		return nil, notFound(err)
	}
	return row.dto()
}

func (s *Store) UpdateCareSource(
	ctx context.Context,
	sourceID, name string,
	categories []string,
	enabled bool,
	actorID, reason, requestID string,
) (*mra.CareSourceDTO, error) {
	categoriesJSON, err := jsonValue(categories)
	if err != nil {
		return nil, err
	}
	now := s.now().UnixMilli()
	err = dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		if applied, err := s.operationApplied(ctx, tx, requestID, "CARE_SOURCE_UPDATE", sourceID); err != nil {
			return err
		} else if applied {
			return nil
		}
		var current struct {
			Name               string `db:"name"`
			Enabled            bool   `db:"enabled"`
			TaskCategoriesJSON []byte `db:"task_categories_json"`
		}
		if err := tx.GetContext(ctx, &current, `SELECT name,enabled,task_categories_json
 FROM care_sources WHERE source_id=? FOR UPDATE`, sourceID); err != nil {
			return notFound(err)
		}
		result, err := tx.ExecContext(ctx, `UPDATE care_sources
 SET name=?,task_categories_json=?,enabled=? WHERE source_id=?`, name, categoriesJSON, enabled, sourceID)
		if err != nil {
			return err
		}
		if err := dbx.MustAffectOne(result); err != nil {
			return err
		}
		return s.audit(
			ctx, tx, actorID, "CARE_SOURCE_UPDATE", "care_source", sourceID, requestID,
			map[string]any{
				"from_enabled":  current.Enabled,
				"to_enabled":    enabled,
				"reason":        reason,
				"updated_at_ms": now,
			},
			now,
		)
	})
	if err != nil {
		return nil, err
	}
	var row careSourceRow
	if err := s.db.GetContext(ctx, &row, careSourceSelect+" WHERE source_id=?", sourceID); err != nil {
		return nil, notFound(err)
	}
	return row.dto()
}

func (s *Store) ListCareSources(
	ctx context.Context, wardID string, includeDisabled bool, limit, offset int32,
) ([]*mra.CareSourceDTO, error) {
	query := careSourceSelect + " WHERE 1=1"
	args := []any{}
	if wardID != "" {
		query += " AND ward_id=?"
		args = append(args, wardID)
	}
	if !includeDisabled {
		query += " AND enabled=1"
	}
	query += " ORDER BY ward_id,source_type,source_id LIMIT ? OFFSET ?"
	args = append(args, limit, offset)
	var rows []careSourceRow
	if err := sqlx.SelectContext(ctx, s.db, &rows, query, args...); err != nil {
		return nil, err
	}
	out := make([]*mra.CareSourceDTO, 0, len(rows))
	for _, row := range rows {
		item, err := row.dto()
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, nil
}

type careTaskRow struct {
	TaskId         string `db:"task_id"`
	EncounterNo    string `db:"encounter_no"`
	TaskName       string `db:"task_name"`
	Requirements   string `db:"requirements"`
	TaskKind       string `db:"task_kind"`
	Priority       string `db:"priority"`
	DueAtMs        int64  `db:"due_at_ms"`
	SourceId       string `db:"source_id"`
	SourceName     string `db:"source_name"`
	SourceType     string `db:"source_type"`
	Status         string `db:"status"`
	DispatchedBy   string `db:"dispatched_by"`
	DispatchedAtMs int64  `db:"dispatched_at_ms"`
	CompletedBy    string `db:"completed_by"`
	CompletedAtMs  int64  `db:"completed_at_ms"`
	Demo           bool   `db:"demo"`
	Version        int64  `db:"version"`
}

func (r careTaskRow) dto() *mra.CareTaskDTO {
	return &mra.CareTaskDTO{
		TaskId:         r.TaskId,
		EncounterNo:    r.EncounterNo,
		TaskName:       r.TaskName,
		Requirements:   r.Requirements,
		TaskKind:       r.TaskKind,
		Priority:       r.Priority,
		DueAtMs:        r.DueAtMs,
		SourceId:       r.SourceId,
		SourceName:     r.SourceName,
		SourceType:     r.SourceType,
		Status:         r.Status,
		DispatchedBy:   r.DispatchedBy,
		DispatchedAtMs: r.DispatchedAtMs,
		CompletedBy:    r.CompletedBy,
		CompletedAtMs:  r.CompletedAtMs,
		Demo:           r.Demo,
		Version:        r.Version,
	}
}

const careTaskSelect = `SELECT t.task_id,t.encounter_no,t.task_name,t.requirements,t.task_kind,t.priority,
 t.due_at_ms,t.source_id,s.name AS source_name,s.source_type AS source_type,t.status,t.dispatched_by,
 t.dispatched_at_ms,t.completed_by,t.completed_at_ms,t.demo,t.version
 FROM care_tasks t JOIN care_sources s ON s.source_id=t.source_id`

func (s *Store) taskByRequest(
	ctx context.Context, requestID string,
) (*mra.CareTaskDTO, error) {
	var row careTaskRow
	if err := s.db.GetContext(ctx, &row,
		careTaskSelect+" WHERE t.request_id=?", requestID); err != nil {
		return nil, notFound(err)
	}
	return row.dto(), nil
}

func (s *Store) taskByID(
	ctx context.Context, q sqlx.QueryerContext, taskID string, lock bool,
) (*careTaskRow, error) {
	query := careTaskSelect + " WHERE t.task_id=?"
	if lock {
		query += " FOR UPDATE"
	}
	var row careTaskRow
	if err := sqlx.GetContext(ctx, q, &row, query, taskID); err != nil {
		return nil, err
	}
	return &row, nil
}

func (s *Store) CreateCareTask(
	ctx context.Context,
	item *mra.CareTaskDTO,
	actorID, requestID string,
) (*mra.CareTaskDTO, error) {
	if existing, err := s.taskByRequest(ctx, requestID); err == nil {
		return existing, nil
	} else if !errors.Is(err, errno.ErrNotFound) {
		return nil, err
	}
	now := s.now().UnixMilli()
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		var encounter struct {
			WardId string `db:"ward_id"`
			Status string `db:"status"`
			Demo   bool   `db:"demo"`
		}
		if err := tx.GetContext(ctx, &encounter, `SELECT ward_id,status,demo
 FROM inpatient_encounters WHERE encounter_no=? FOR UPDATE`, item.EncounterNo); err != nil {
			return notFound(err)
		}
		if encounter.Status != "ADMITTED" && encounter.Status != "IN_HOSPITAL" && encounter.Status != "DISCHARGE_PENDING" {
			return errno.ErrInvalidParam.WithMsg("encounter is not active")
		}
		var source struct {
			WardId             string `db:"ward_id"`
			Enabled            bool   `db:"enabled"`
			Demo               bool   `db:"demo"`
			TaskCategoriesJSON []byte `db:"task_categories_json"`
		}
		if err := tx.GetContext(ctx, &source, `SELECT ward_id,enabled,demo,task_categories_json
 FROM care_sources WHERE source_id=? FOR UPDATE`, item.SourceId); err != nil {
			return notFound(err)
		}
		if !source.Enabled || source.WardId != encounter.WardId {
			return errno.ErrInvalidParam.WithMsg("care source is unavailable for this ward")
		}
		var categories []string
		if err := json.Unmarshal(source.TaskCategoriesJSON, &categories); err != nil {
			return err
		}
		if !slices.Contains(categories, item.TaskKind) {
			return errno.ErrInvalidParam.WithMsg("care source cannot handle this task kind")
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO care_tasks
 (task_id,encounter_no,task_name,requirements,task_kind,priority,due_at_ms,source_id,status,
 dispatched_by,dispatched_at_ms,completed_by,completed_at_ms,demo,version,request_id,created_at_ms,updated_at_ms)
 VALUES(?,?,?,?,?,?,?,?,'DISPATCHED',?,?,'',0,?,1,?,?,?)`,
			item.TaskId, item.EncounterNo, item.TaskName, item.Requirements, item.TaskKind, item.Priority,
			item.DueAtMs, item.SourceId, actorID, item.DispatchedAtMs, source.Demo, requestID, now, now); err != nil {
			return duplicateConflict(err, "care task request already applied")
		}
		if err := s.event(
			ctx, tx, item.EncounterNo, "CARE_TASK_DISPATCHED",
			map[string]any{"task_id": item.TaskId, "source_id": item.SourceId, "task_kind": item.TaskKind},
			item.DispatchedAtMs, now, actorID, requestID,
		); err != nil {
			return err
		}
		return s.audit(
			ctx, tx, actorID, "CARE_TASK_DISPATCH", "care_task", item.TaskId, requestID,
			map[string]any{"encounter_no": item.EncounterNo, "source_id": item.SourceId}, now,
		)
	})
	if err != nil {
		if errno.CodeOf(err) == errno.ErrSessionBusy.Code {
			if existing, getErr := s.taskByRequest(ctx, requestID); getErr == nil {
				return existing, nil
			}
		}
		return nil, err
	}
	row, err := s.taskByID(ctx, s.db, item.TaskId, false)
	if err != nil {
		return nil, err
	}
	return row.dto(), nil
}

func (s *Store) ConfirmCareTask(
	ctx context.Context,
	taskID, actorID, requestID string,
) (*mra.CareTaskDTO, error) {
	now := s.now().UnixMilli()
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		row, err := s.taskByID(ctx, tx, taskID, true)
		if err != nil {
			return notFound(err)
		}
		if row.Status == "COMPLETED" {
			return nil
		}
		if row.Status != "DISPATCHED" {
			return errno.ErrInvalidParam.WithMsg("care task is not dispatched")
		}
		result, err := tx.ExecContext(ctx, `UPDATE care_tasks SET
 status='COMPLETED',completed_by=?,completed_at_ms=?,version=version+1,updated_at_ms=?
 WHERE task_id=? AND status='DISPATCHED'`,
			actorID, now, now, taskID)
		if err != nil {
			return err
		}
		if err := dbx.MustAffectOne(result); err != nil {
			return errno.ErrSessionBusy.WithMsg("care task changed concurrently")
		}
		if err := s.event(
			ctx, tx, row.EncounterNo, "CARE_TASK_COMPLETED",
			map[string]any{"task_id": taskID, "source_id": row.SourceId},
			now, now, actorID, requestID,
		); err != nil {
			return duplicateConflict(err, "care task request already applied")
		}
		return s.audit(
			ctx, tx, actorID, "CARE_TASK_CONFIRM", "care_task", taskID, requestID,
			map[string]any{"encounter_no": row.EncounterNo}, now,
		)
	})
	if err != nil {
		return nil, err
	}
	row, err := s.taskByID(ctx, s.db, taskID, false)
	if err != nil {
		return nil, err
	}
	return row.dto(), nil
}

func (s *Store) ListCareTasks(
	ctx context.Context, encounterNo, status, sourceID string, limit, offset int32,
) ([]*mra.CareTaskDTO, error) {
	query := careTaskSelect + " WHERE 1=1"
	args := []any{}
	if encounterNo != "" {
		query += " AND t.encounter_no=?"
		args = append(args, encounterNo)
	}
	if status != "" {
		query += " AND t.status=?"
		args = append(args, status)
	}
	if sourceID != "" {
		query += " AND t.source_id=?"
		args = append(args, sourceID)
	}
	query += " ORDER BY t.dispatched_at_ms DESC,t.task_id DESC LIMIT ? OFFSET ?"
	args = append(args, limit, offset)
	var rows []careTaskRow
	if err := sqlx.SelectContext(ctx, s.db, &rows, query, args...); err != nil {
		return nil, err
	}
	out := make([]*mra.CareTaskDTO, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.dto())
	}
	return out, nil
}
