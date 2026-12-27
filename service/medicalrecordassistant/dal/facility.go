package dal

import (
	"context"
	"errors"
	"strings"

	"github.com/jmoiron/sqlx"
	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/dbx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type wardRow struct {
	WardId       string `db:"ward_id"`
	Name         string `db:"name"`
	Department   string `db:"department"`
	CampusId     string `db:"campus_id"`
	DepartmentId string `db:"department_id"`
	Enabled      bool   `db:"enabled"`
	Demo         bool   `db:"demo"`
	CreatedAtMs  int64  `db:"created_at_ms"`
}

func (r wardRow) dto() *mra.WardDTO {
	return &mra.WardDTO{
		WardId:     r.WardId,
		Name:       r.Name,
		Department: r.Department,
		CampusId:   r.CampusId, DepartmentId: r.DepartmentId,
		Enabled:     r.Enabled,
		Demo:        r.Demo,
		CreatedAtMs: r.CreatedAtMs,
	}
}

const wardSelect = "SELECT ward_id,name,department,campus_id,department_id,enabled,demo,created_at_ms FROM wards"

func (s *Store) CreateWard(
	ctx context.Context,
	item *mra.WardDTO,
	actorID, requestID string,
) (*mra.WardDTO, error) {
	if existing, err := s.wardByRequest(ctx, requestID); err == nil {
		return existing, nil
	} else if !errors.Is(err, errno.ErrNotFound) {
		return nil, err
	}
	var row wardRow
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO wards
 (ward_id,name,department,campus_id,department_id,enabled,demo,request_id,created_at_ms)
 VALUES(?,?,?,?,?,?,?,?,?)`,
			item.WardId, item.Name, item.Department, item.CampusId, item.DepartmentId,
			item.Enabled, item.Demo,
			requestID, item.CreatedAtMs); err != nil {
			return duplicateConflict(err, "ward request already applied")
		}
		if err := tx.GetContext(ctx, &row, wardSelect+" WHERE ward_id=?", item.WardId); err != nil {
			return err
		}
		if err := grantWardScopeTx(
			ctx, tx, actorID, item.WardId, actorID, requestID, item.CreatedAtMs,
		); err != nil {
			return err
		}
		return s.audit(
			ctx, tx, actorID, "WARD_CREATE", "ward", item.WardId, requestID,
			map[string]any{"name": item.Name, "department": item.Department}, item.CreatedAtMs,
		)
	})
	if err != nil {
		if errno.CodeOf(err) == errno.ErrSessionBusy.Code {
			if existing, getErr := s.wardByRequest(ctx, requestID); getErr == nil {
				return existing, nil
			}
		}
		return nil, err
	}
	return row.dto(), nil
}

func (s *Store) wardByRequest(ctx context.Context, requestID string) (*mra.WardDTO, error) {
	var row wardRow
	if err := s.db.GetContext(ctx, &row, wardSelect+" WHERE request_id=?", requestID); err != nil {
		return nil, notFound(err)
	}
	return row.dto(), nil
}

func (s *Store) ListWards(
	ctx context.Context, includeDisabled bool, limit, offset int32,
) ([]*mra.WardDTO, error) {
	query := wardSelect
	if !includeDisabled {
		query += " WHERE enabled=1"
	}
	query += " ORDER BY department,name,ward_id LIMIT ? OFFSET ?"
	var rows []wardRow
	if err := sqlx.SelectContext(ctx, s.db, &rows, query, limit, offset); err != nil {
		return nil, err
	}
	out := make([]*mra.WardDTO, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.dto())
	}
	return out, nil
}

type bedRow struct {
	BedId          string `db:"bed_id"`
	WardId         string `db:"ward_id"`
	NurseStationId string `db:"nurse_station_id"`
	RoomNo         string `db:"room_no"`
	BedNo          string `db:"bed_no"`
	Status         string `db:"status"`
	AllowedGender  string `db:"allowed_gender"`
	IsolationKind  string `db:"isolation_kind"`
	BedClass       string `db:"bed_class"`
	Version        int64  `db:"version"`
	Demo           bool   `db:"demo"`
	UpdatedAtMs    int64  `db:"updated_at_ms"`
}

func (r bedRow) dto() *mra.BedDTO {
	return &mra.BedDTO{
		BedId:          r.BedId,
		WardId:         r.WardId,
		RoomNo:         r.RoomNo,
		BedNo:          r.BedNo,
		Status:         r.Status,
		AllowedGender:  r.AllowedGender,
		IsolationKind:  r.IsolationKind,
		BedClass:       r.BedClass,
		Version:        r.Version,
		Demo:           r.Demo,
		UpdatedAtMs:    r.UpdatedAtMs,
		NurseStationId: r.NurseStationId,
	}
}

const bedSelect = `SELECT bed_id,ward_id,nurse_station_id,room_no,bed_no,status,allowed_gender,isolation_kind,bed_class,
 version,demo,updated_at_ms FROM beds`

func (s *Store) CreateBed(
	ctx context.Context,
	item *mra.BedDTO,
	actorID, requestID string,
) (*mra.BedDTO, error) {
	normalizedBedClass := strings.ToUpper(strings.TrimSpace(item.BedClass))
	if normalizedBedClass == "" {
		normalizedBedClass = "STANDARD"
	}
	if existing, err := s.bedByRequest(ctx, requestID); err == nil {
		if !sameBedRequest(existing, item, normalizedBedClass) {
			return nil, errno.ErrSessionBusy.WithMsg(
				"bed request payload mismatch",
			)
		}
		return existing, nil
	} else if !errors.Is(err, errno.ErrNotFound) {
		return nil, err
	}
	now := s.now().UnixMilli()
	var row bedRow
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		var enabled bool
		if err := tx.GetContext(ctx, &enabled,
			"SELECT enabled FROM wards WHERE ward_id=?", item.WardId); err != nil {
			return notFound(err)
		}
		if !enabled {
			return errno.ErrInvalidParam.WithMsg("ward is disabled")
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO beds
 (bed_id,ward_id,room_no,bed_no,status,allowed_gender,isolation_kind,bed_class,
 version,demo,request_id,created_at_ms,updated_at_ms)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			item.BedId, item.WardId, item.RoomNo, item.BedNo, item.Status, item.AllowedGender,
			item.IsolationKind, normalizedBedClass, item.Version, item.Demo, requestID, now,
			item.UpdatedAtMs); err != nil {
			if dbx.IsDuplicate(err) {
				return errno.ErrInvalidParam.WithMsg("bed position already exists")
			}
			return err
		}
		if err := tx.GetContext(ctx, &row, bedSelect+" WHERE bed_id=?", item.BedId); err != nil {
			return err
		}
		return s.audit(
			ctx, tx, actorID, "BED_CREATE", "bed", item.BedId, requestID,
			map[string]any{"ward_id": item.WardId, "room_no": item.RoomNo, "bed_no": item.BedNo}, now,
		)
	})
	if err != nil {
		return nil, err
	}
	return row.dto(), nil
}

func sameBedRequest(existing, requested *mra.BedDTO, bedClass string) bool {
	return existing.WardId == requested.WardId &&
		existing.RoomNo == requested.RoomNo &&
		existing.BedNo == requested.BedNo &&
		existing.AllowedGender == requested.AllowedGender &&
		existing.IsolationKind == requested.IsolationKind &&
		existing.BedClass == bedClass &&
		existing.Demo == requested.Demo
}

func (s *Store) bedByRequest(ctx context.Context, requestID string) (*mra.BedDTO, error) {
	var row bedRow
	if err := s.db.GetContext(ctx, &row, bedSelect+" WHERE request_id=?", requestID); err != nil {
		return nil, notFound(err)
	}
	return row.dto(), nil
}

func (s *Store) ListBeds(
	ctx context.Context, wardID, status string, limit, offset int32,
) ([]*mra.BedDTO, error) {
	query := bedSelect + " WHERE 1=1"
	args := []any{}
	if wardID != "" {
		query += " AND ward_id=?"
		args = append(args, wardID)
	}
	if status != "" {
		query += " AND status=?"
		args = append(args, status)
	}
	query += " ORDER BY ward_id,room_no,bed_no LIMIT ? OFFSET ?"
	args = append(args, limit, offset)
	var rows []bedRow
	if err := sqlx.SelectContext(ctx, s.db, &rows, query, args...); err != nil {
		return nil, err
	}
	out := make([]*mra.BedDTO, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.dto())
	}
	return out, nil
}

func (s *Store) GetBed(ctx context.Context, bedID string) (*mra.BedDTO, error) {
	var row bedRow
	if err := s.db.GetContext(ctx, &row, bedSelect+" WHERE bed_id=?", bedID); err != nil {
		return nil, notFound(err)
	}
	return row.dto(), nil
}

func (s *Store) UpdateBedStatus(
	ctx context.Context,
	bedID, status string,
	expectedVersion int64,
	actorID, reason, requestID string,
) (*mra.BedDTO, error) {
	now := s.now().UnixMilli()
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		if applied, err := s.operationApplied(ctx, tx, requestID, "BED_STATUS_UPDATE", bedID); err != nil {
			return err
		} else if applied {
			return nil
		}
		var row bedRow
		if err := tx.GetContext(ctx, &row, bedSelect+" WHERE bed_id=? FOR UPDATE", bedID); err != nil {
			return notFound(err)
		}
		if row.Version != expectedVersion {
			return errno.ErrSessionBusy.WithMsg("bed version conflict")
		}
		if row.Status == "OCCUPIED" || status == "OCCUPIED" {
			return errno.ErrInvalidParam.WithMsg("occupied bed must change through admission, transfer or discharge")
		}
		if row.Status == status {
			return nil
		}
		result, err := tx.ExecContext(ctx, `UPDATE beds SET status=?,version=version+1,updated_at_ms=?
 WHERE bed_id=? AND version=?`,
			status, now, bedID, expectedVersion)
		if err != nil {
			return err
		}
		if err := dbx.MustAffectOne(result); err != nil {
			return errno.ErrSessionBusy.WithMsg("bed version conflict")
		}
		return s.audit(
			ctx, tx, actorID, "BED_STATUS_UPDATE", "bed", bedID, requestID,
			map[string]any{"from": row.Status, "to": status, "reason": reason, "version": expectedVersion + 1},
			now,
		)
	})
	if err != nil {
		return nil, err
	}
	return s.GetBed(ctx, bedID)
}
