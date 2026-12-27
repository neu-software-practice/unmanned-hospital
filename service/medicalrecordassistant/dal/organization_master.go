package dal

import (
	"context"
	"errors"

	"github.com/jmoiron/sqlx"
	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/dbx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type campusRow struct {
	CampusId   string `db:"campus_id"`
	Name       string `db:"name"`
	Status     string `db:"status"`
	RowVersion int64  `db:"row_version"`
	CreatedAt  int64  `db:"created_at_ms"`
	UpdatedAt  int64  `db:"updated_at_ms"`
}

func (r campusRow) dto() *mra.CampusDTO {
	return &mra.CampusDTO{
		CampusId: r.CampusId, Name: r.Name, Status: r.Status,
		Version: r.RowVersion, CreatedAtMs: r.CreatedAt,
		UpdatedAtMs: r.UpdatedAt,
	}
}

const campusSelect = `SELECT campus_id,name,status,row_version,created_at_ms,
 updated_at_ms FROM hospital_campuses`

func (s *Store) CreateCampus(
	ctx context.Context, item *mra.CampusDTO, actorID, requestID string,
) (*mra.CampusDTO, error) {
	if existing, err := s.campusByRequest(ctx, requestID); err == nil {
		if existing.Name != item.Name {
			return nil, errno.ErrSessionBusy.WithMsg(
				"campus request payload mismatch",
			)
		}
		return existing, nil
	} else if !errors.Is(err, errno.ErrNotFound) {
		return nil, err
	}
	var row campusRow
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO hospital_campuses
 (campus_id,name,status,row_version,request_id,created_by,created_at_ms,updated_at_ms)
 VALUES(?,?,'ACTIVE',1,?,?,?,?)`,
			item.CampusId, item.Name, requestID, actorID,
			item.CreatedAtMs, item.CreatedAtMs); err != nil {
			return duplicateConflict(err, "campus name or request already exists")
		}
		if err := tx.GetContext(ctx, &row, campusSelect+" WHERE campus_id=?",
			item.CampusId); err != nil {
			return err
		}
		return s.audit(ctx, tx, actorID, "CAMPUS_CREATE", "campus",
			item.CampusId, requestID, map[string]any{"name": item.Name},
			item.CreatedAtMs)
	})
	if err != nil {
		if existing, getErr := s.campusByRequest(ctx, requestID); getErr == nil {
			if existing.Name != item.Name {
				return nil, errno.ErrSessionBusy.WithMsg(
					"campus request payload mismatch",
				)
			}
			return existing, nil
		}
		return nil, err
	}
	return row.dto(), nil
}

func (s *Store) campusByRequest(
	ctx context.Context, requestID string,
) (*mra.CampusDTO, error) {
	var row campusRow
	if err := sqlx.GetContext(ctx, s.db, &row, campusSelect+" WHERE request_id=?",
		requestID); err != nil {
		return nil, notFound(err)
	}
	return row.dto(), nil
}

func (s *Store) ListCampuses(
	ctx context.Context, includeDisabled bool, limit, offset int32,
) ([]*mra.CampusDTO, error) {
	query := campusSelect
	if !includeDisabled {
		query += " WHERE status='ACTIVE'"
	}
	query += " ORDER BY name,campus_id LIMIT ? OFFSET ?"
	var rows []campusRow
	if err := sqlx.SelectContext(ctx, s.db, &rows, query, limit, offset); err != nil {
		return nil, err
	}
	out := make([]*mra.CampusDTO, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.dto())
	}
	return out, nil
}

type departmentRow struct {
	DepartmentId string `db:"department_id"`
	CampusId     string `db:"campus_id"`
	Name         string `db:"name"`
	Status       string `db:"status"`
	RowVersion   int64  `db:"row_version"`
	CreatedAt    int64  `db:"created_at_ms"`
	UpdatedAt    int64  `db:"updated_at_ms"`
}

func (r departmentRow) dto() *mra.DepartmentDTO {
	return &mra.DepartmentDTO{
		DepartmentId: r.DepartmentId, CampusId: r.CampusId,
		Name: r.Name, Status: r.Status, Version: r.RowVersion,
		CreatedAtMs: r.CreatedAt, UpdatedAtMs: r.UpdatedAt,
	}
}

const departmentSelect = `SELECT department_id,campus_id,name,status,row_version,
 created_at_ms,updated_at_ms FROM hospital_departments`

func (s *Store) CreateDepartment(
	ctx context.Context, item *mra.DepartmentDTO, actorID, requestID string,
) (*mra.DepartmentDTO, error) {
	if existing, err := s.departmentByRequest(ctx, requestID); err == nil {
		if existing.CampusId != item.CampusId || existing.Name != item.Name {
			return nil, errno.ErrSessionBusy.WithMsg(
				"department request payload mismatch",
			)
		}
		return existing, nil
	} else if !errors.Is(err, errno.ErrNotFound) {
		return nil, err
	}
	var row departmentRow
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		var campusStatus string
		if err := tx.GetContext(ctx, &campusStatus, `SELECT status FROM hospital_campuses
 WHERE campus_id=?`, item.CampusId); err != nil {
			return notFound(err)
		}
		if campusStatus != "ACTIVE" {
			return errno.ErrInvalidParam.WithMsg("campus is disabled")
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO hospital_departments
 (department_id,campus_id,name,status,row_version,request_id,created_by,
 created_at_ms,updated_at_ms)
 VALUES(?,?,?,'ACTIVE',1,?,?,?,?)`,
			item.DepartmentId, item.CampusId, item.Name, requestID, actorID,
			item.CreatedAtMs, item.CreatedAtMs); err != nil {
			return duplicateConflict(err, "department name or request already exists")
		}
		if err := tx.GetContext(ctx, &row, departmentSelect+" WHERE department_id=?",
			item.DepartmentId); err != nil {
			return err
		}
		return s.audit(ctx, tx, actorID, "DEPARTMENT_CREATE", "department",
			item.DepartmentId, requestID, map[string]any{
				"campus_id": item.CampusId, "name": item.Name,
			}, item.CreatedAtMs)
	})
	if err != nil {
		if existing, getErr := s.departmentByRequest(ctx, requestID); getErr == nil {
			if existing.CampusId != item.CampusId || existing.Name != item.Name {
				return nil, errno.ErrSessionBusy.WithMsg(
					"department request payload mismatch",
				)
			}
			return existing, nil
		}
		return nil, err
	}
	return row.dto(), nil
}

func (s *Store) departmentByRequest(
	ctx context.Context, requestID string,
) (*mra.DepartmentDTO, error) {
	var row departmentRow
	if err := sqlx.GetContext(ctx, s.db, &row, departmentSelect+" WHERE request_id=?",
		requestID); err != nil {
		return nil, notFound(err)
	}
	return row.dto(), nil
}

func (s *Store) GetDepartment(
	ctx context.Context, departmentID string,
) (*mra.DepartmentDTO, error) {
	var row departmentRow
	if err := sqlx.GetContext(ctx, s.db, &row, departmentSelect+
		" WHERE department_id=?", departmentID); err != nil {
		return nil, notFound(err)
	}
	return row.dto(), nil
}

func (s *Store) SetDepartmentDisabled(
	ctx context.Context, departmentID string, disabled bool, expectedVersion int64,
	reason, actorID, requestID string,
) (*mra.DepartmentDTO, error) {
	now := s.now().UnixMilli()
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		if applied, err := s.operationApplied(ctx, tx, requestID,
			"DEPARTMENT_STATUS", departmentID); err != nil {
			return err
		} else if applied {
			return nil
		}
		var row departmentRow
		if err := tx.GetContext(ctx, &row, departmentSelect+
			" WHERE department_id=? FOR UPDATE", departmentID); err != nil {
			return notFound(err)
		}
		if row.RowVersion != expectedVersion {
			return errno.ErrSessionBusy.WithMsg("department version conflict")
		}
		status := "ACTIVE"
		if disabled {
			status = "DISABLED"
			var enabledWards int
			if err := tx.GetContext(ctx, &enabledWards, `SELECT COUNT(*) FROM wards
 WHERE department_id=? AND enabled=1`, departmentID); err != nil {
				return err
			}
			if enabledWards > 0 {
				return errno.ErrInvalidParam.WithMsg(
					"department still has enabled wards; migrate them before disabling",
				)
			}
		}
		if row.Status == status {
			return nil
		}
		if _, err := tx.ExecContext(ctx, `UPDATE hospital_departments SET status=?,
 row_version=row_version+1,updated_at_ms=? WHERE department_id=? AND row_version=?`,
			status, now, departmentID, expectedVersion); err != nil {
			return err
		}
		return s.audit(ctx, tx, actorID, "DEPARTMENT_STATUS", "department",
			departmentID, requestID, map[string]any{
				"status": status, "reason": reason, "version": expectedVersion + 1,
			}, now)
	})
	if err != nil {
		return nil, err
	}
	var row departmentRow
	if err := sqlx.GetContext(ctx, s.db, &row, departmentSelect+
		" WHERE department_id=?", departmentID); err != nil {
		return nil, notFound(err)
	}
	return row.dto(), nil
}

func (s *Store) ListDepartments(
	ctx context.Context, campusID string, includeDisabled bool,
	limit, offset int32,
) ([]*mra.DepartmentDTO, error) {
	query := departmentSelect + " WHERE 1=1"
	args := []any{}
	if campusID != "" {
		query += " AND campus_id=?"
		args = append(args, campusID)
	}
	if !includeDisabled {
		query += " AND status='ACTIVE'"
	}
	query += " ORDER BY name,department_id LIMIT ? OFFSET ?"
	args = append(args, limit, offset)
	var rows []departmentRow
	if err := sqlx.SelectContext(ctx, s.db, &rows, query, args...); err != nil {
		return nil, err
	}
	out := make([]*mra.DepartmentDTO, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.dto())
	}
	return out, nil
}
