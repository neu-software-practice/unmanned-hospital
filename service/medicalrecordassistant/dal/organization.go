package dal

import (
	"context"
	"database/sql"
	"errors"

	"github.com/jmoiron/sqlx"
	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/dbx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordassistant/authz"
)

type nurseStationRow struct {
	NurseStationId string `db:"nurse_station_id"`
	WardId         string `db:"ward_id"`
	Name           string `db:"name"`
	Enabled        bool   `db:"enabled"`
	Demo           bool   `db:"demo"`
	CreatedAtMs    int64  `db:"created_at_ms"`
	UpdatedAtMs    int64  `db:"updated_at_ms"`
}

func (r nurseStationRow) dto() *mra.NurseStationDTO {
	return &mra.NurseStationDTO{
		NurseStationId: r.NurseStationId, WardId: r.WardId, Name: r.Name, Enabled: r.Enabled,
		Demo: r.Demo, CreatedAtMs: r.CreatedAtMs, UpdatedAtMs: r.UpdatedAtMs,
	}
}

const nurseStationSelect = `SELECT nurse_station_id,ward_id,name,enabled,demo,created_at_ms,updated_at_ms
 FROM nurse_stations`

func (s *Store) CreateNurseStation(
	ctx context.Context, item *mra.NurseStationDTO, actorID, requestID string,
) (*mra.NurseStationDTO, error) {
	if existing, err := s.nurseStationByRequest(ctx, requestID); err == nil {
		return existing, nil
	} else if !errors.Is(err, errno.ErrNotFound) {
		return nil, err
	}
	now := s.now().UnixMilli()
	var row nurseStationRow
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		var enabled bool
		if err := tx.GetContext(ctx, &enabled, "SELECT enabled FROM wards WHERE ward_id=?", item.WardId); err != nil {
			return notFound(err)
		}
		if !enabled {
			return errno.ErrInvalidParam.WithMsg("ward is disabled")
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO nurse_stations
 (nurse_station_id,ward_id,name,enabled,demo,request_id,created_at_ms,updated_at_ms)
 VALUES(?,?,?,?,?,?,?,?)`,
			item.NurseStationId, item.WardId, item.Name, item.Enabled, item.Demo,
			requestID, now, now); err != nil {
			return duplicateConflict(err, "nurse station already exists")
		}
		if err := tx.GetContext(ctx, &row, nurseStationSelect+" WHERE nurse_station_id=?",
			item.NurseStationId); err != nil {
			return err
		}
		return s.audit(ctx, tx, actorID, "NURSE_STATION_CREATE", "nurse_station",
			item.NurseStationId, requestID, map[string]any{"ward_id": item.WardId, "name": item.Name}, now)
	})
	if err != nil {
		if existing, getErr := s.nurseStationByRequest(ctx, requestID); getErr == nil {
			return existing, nil
		}
		return nil, err
	}
	return row.dto(), nil
}

func (s *Store) nurseStationByRequest(ctx context.Context, requestID string) (*mra.NurseStationDTO, error) {
	var row nurseStationRow
	if err := s.db.GetContext(ctx, &row, nurseStationSelect+" WHERE request_id=?", requestID); err != nil {
		return nil, notFound(err)
	}
	return row.dto(), nil
}

func (s *Store) GetNurseStation(ctx context.Context, nurseStationID string) (*mra.NurseStationDTO, error) {
	var row nurseStationRow
	if err := s.db.GetContext(ctx, &row, nurseStationSelect+" WHERE nurse_station_id=?",
		nurseStationID); err != nil {
		return nil, notFound(err)
	}
	return row.dto(), nil
}

func (s *Store) ListNurseStations(
	ctx context.Context, wardID string, includeDisabled bool, limit, offset int32,
) ([]*mra.NurseStationDTO, error) {
	query := nurseStationSelect + " WHERE 1=1"
	args := []any{}
	if wardID != "" {
		query += " AND ward_id=?"
		args = append(args, wardID)
	}
	if !includeDisabled {
		query += " AND enabled=1"
	}
	query += " ORDER BY ward_id,name,nurse_station_id LIMIT ? OFFSET ?"
	args = append(args, limit, offset)
	var rows []nurseStationRow
	if err := sqlx.SelectContext(ctx, s.db, &rows, query, args...); err != nil {
		return nil, err
	}
	out := make([]*mra.NurseStationDTO, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.dto())
	}
	return out, nil
}

func (s *Store) AssignBedNurseStation(
	ctx context.Context, bedID, nurseStationID string, expectedVersion int64,
	reason, actorID, requestID string,
) (*mra.BedDTO, error) {
	now := s.now().UnixMilli()
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		if applied, err := s.operationApplied(ctx, tx, requestID, "BED_NURSE_STATION_ASSIGN", bedID); err != nil {
			return err
		} else if applied {
			return nil
		}
		var bed bedRow
		if err := tx.GetContext(ctx, &bed, bedSelect+" WHERE bed_id=? FOR UPDATE", bedID); err != nil {
			return notFound(err)
		}
		if bed.Version != expectedVersion {
			return errno.ErrSessionBusy.WithMsg("bed version conflict")
		}
		var station struct {
			WardID  string `db:"ward_id"`
			Enabled bool   `db:"enabled"`
		}
		if err := tx.GetContext(ctx, &station,
			"SELECT ward_id,enabled FROM nurse_stations WHERE nurse_station_id=? FOR UPDATE",
			nurseStationID); err != nil {
			return notFound(err)
		}
		if !station.Enabled || station.WardID != bed.WardId {
			return errno.ErrInvalidParam.WithMsg("nurse station must be enabled in the bed ward")
		}
		if _, err := tx.ExecContext(ctx, `UPDATE beds SET nurse_station_id=?,version=version+1,
 updated_at_ms=? WHERE bed_id=? AND version=?`,
			nurseStationID, now, bedID, expectedVersion); err != nil {
			return err
		}
		return s.audit(ctx, tx, actorID, "BED_NURSE_STATION_ASSIGN", "bed", bedID, requestID,
			map[string]any{"from": bed.NurseStationId, "to": nurseStationID, "reason": reason}, now)
	})
	if err != nil {
		return nil, err
	}
	return s.GetBed(ctx, bedID)
}

type staffCredentialRow struct {
	CredentialId      string `db:"credential_id"`
	StaffId           string `db:"staff_id"`
	StaffKind         string `db:"staff_kind"`
	JobRole           string `db:"job_role"`
	ProfessionalTitle string `db:"professional_title"`
	NursingLevel      string `db:"nursing_level"`
	Status            string `db:"status"`
	ValidFromMs       int64  `db:"valid_from_ms"`
	ValidUntilMs      int64  `db:"valid_until_ms"`
	CredentialVersion int64  `db:"credential_version"`
	Reason            string `db:"reason"`
	UpdatedAtMs       int64  `db:"updated_at_ms"`
}

func (r staffCredentialRow) dto() (*mra.StaffCredentialDTO, error) {
	return &mra.StaffCredentialDTO{
		CredentialId: r.CredentialId, StaffId: r.StaffId, StaffKind: r.StaffKind,
		JobRole: r.JobRole, ProfessionalTitle: r.ProfessionalTitle, NursingLevel: r.NursingLevel,
		Status: r.Status, Permissions: []string{}, ValidFromMs: r.ValidFromMs,
		ValidUntilMs: r.ValidUntilMs, Version: r.CredentialVersion, Reason: r.Reason,
		UpdatedAtMs: r.UpdatedAtMs,
	}, nil
}

const staffProfileSelect = `SELECT credential_id,staff_id,staff_kind,job_role,
 professional_title,nursing_level,status,valid_from_ms,valid_until_ms,
 credential_version,reason,updated_at_ms FROM inpatient_staff`

func (s *Store) UpsertStaffCredential(
	ctx context.Context, item *mra.StaffCredentialDTO, actorID, requestID string,
) (*mra.StaffCredentialDTO, error) {
	var existingID string
	if err := s.db.GetContext(ctx, &existingID, `SELECT credential_id FROM inpatient_staff
 WHERE request_id=?`, requestID); err == nil {
		credential, err := s.GetStaffCredentialByIdentity(ctx, item.StaffId)
		if err == nil && credential.CredentialId == existingID {
			return credential, nil
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	now := s.now().UnixMilli()
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		var prior struct {
			CredentialId      string `db:"credential_id"`
			CredentialVersion int64  `db:"credential_version"`
		}
		err := tx.GetContext(ctx, &prior, `SELECT credential_id,credential_version
 FROM inpatient_staff WHERE staff_id=? AND active_staff_slot=1 FOR UPDATE`,
			item.StaffId)
		if err == nil {
			item.Version = prior.CredentialVersion + 1
			existingID = prior.CredentialId
			if _, err := tx.ExecContext(ctx, `UPDATE inpatient_staff
 SET active_staff_slot=NULL WHERE credential_id=?`, existingID); err != nil {
				return err
			}
		} else if errors.Is(err, sql.ErrNoRows) {
			item.Version = 1
		} else {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO inpatient_staff
 (credential_id,staff_id,staff_kind,job_role,professional_title,nursing_level,status,
 valid_from_ms,valid_until_ms,credential_version,active_staff_slot,reason,
 actor_id,request_id,created_at_ms,updated_at_ms)
 VALUES(?,?,?,?,?,?,?,?,?,?,1,?,?,?,?,?)`,
			item.CredentialId, item.StaffId, item.StaffKind, item.JobRole, item.ProfessionalTitle,
			item.NursingLevel, item.Status, item.ValidFromMs, item.ValidUntilMs, item.Version,
			item.Reason, actorID, requestID, now, now); err != nil {
			return duplicateConflict(err, "staff credential request already applied")
		}
		return s.audit(ctx, tx, actorID, "STAFF_CREDENTIAL_UPSERT", "staff_credential",
			item.CredentialId, requestID, map[string]any{
				"staff_id": item.StaffId, "staff_kind": item.StaffKind, "status": item.Status,
				"version": item.Version, "reason": item.Reason,
			}, now)
	})
	if err != nil {
		if existing, getErr := s.GetStaffCredentialByIdentity(ctx, item.StaffId); getErr == nil &&
			existing.Reason == item.Reason {
			return existing, nil
		}
		return nil, err
	}
	return s.GetStaffCredentialByIdentity(ctx, item.StaffId)
}

func (s *Store) GetStaffCredentialByIdentity(
	ctx context.Context, staffID string,
) (*mra.StaffCredentialDTO, error) {
	var row staffCredentialRow
	if err := s.db.GetContext(ctx, &row, staffProfileSelect+
		" WHERE staff_id=? AND active_staff_slot=1", staffID); err != nil {
		return nil, notFound(err)
	}
	return row.dto()
}

func (s *Store) ListInpatientStaff(
	ctx context.Context, staffKind, status string, limit, offset int32,
) ([]*mra.StaffCredentialDTO, error) {
	query := staffProfileSelect + " WHERE active_staff_slot=1"
	args := []any{}
	if staffKind != "" {
		query += " AND staff_kind=?"
		args = append(args, staffKind)
	}
	if status != "" {
		query += " AND status=?"
		args = append(args, status)
	}
	query += " ORDER BY staff_kind,job_role,staff_id LIMIT ? OFFSET ?"
	args = append(args, limit, offset)
	var rows []staffCredentialRow
	if err := sqlx.SelectContext(ctx, s.db, &rows, query, args...); err != nil {
		return nil, err
	}
	out := make([]*mra.StaffCredentialDTO, 0, len(rows))
	for _, row := range rows {
		item, err := row.dto()
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, nil
}

func (s *Store) GetStaffAuthorization(
	ctx context.Context, staffID, staffKind, wardID, action string, atMS int64,
) (bool, []string, *mra.StaffCredentialDTO, error) {
	var row staffCredentialRow
	if err := s.db.GetContext(ctx, &row, staffProfileSelect+
		" WHERE staff_id=? AND active_staff_slot=1", staffID); err != nil {
		return false, []string{"credential_missing"}, nil, notFound(err)
	}
	credential, err := row.dto()
	if err != nil {
		return false, nil, nil, err
	}
	if atMS <= 0 {
		atMS = s.now().UnixMilli()
	}
	reasons := []string{"credential_found"}
	allowed := true
	if staffKind != "" && credential.StaffKind != staffKind {
		allowed = false
		reasons = append(reasons, "staff_kind_mismatch")
	}
	if credential.Status != "ACTIVE" {
		allowed = false
		reasons = append(reasons, "credential_not_active")
	}
	if credential.ValidFromMs > atMS || (credential.ValidUntilMs > 0 && credential.ValidUntilMs <= atMS) {
		allowed = false
		reasons = append(reasons, "credential_outside_validity")
	}
	if action != "" && !authz.Allows(credential, action) {
		allowed = false
		reasons = append(reasons, "action_not_permitted")
	}
	if wardID != "" {
		scoped, scopeReasons, err := s.staffWardScope(ctx, staffID, staffKind, wardID, atMS)
		reasons = append(reasons, scopeReasons...)
		if err != nil {
			return false, reasons, credential, err
		}
		allowed = allowed && scoped
	}
	return allowed, reasons, credential, nil
}

func (s *Store) staffWardScope(
	ctx context.Context, staffID, staffKind, wardID string, atMS int64,
) (bool, []string, error) {
	var count int
	if err := s.db.GetContext(ctx, &count, `SELECT COUNT(*) FROM inpatient_staff_ward_assignments
 WHERE staff_id=? AND ward_id=? AND active=1
 AND (valid_from_ms=0 OR valid_from_ms<=?) AND (valid_until_ms=0 OR valid_until_ms>?)`,
		staffID, wardID, atMS, atMS); err != nil {
		return false, nil, err
	}
	if count > 0 {
		return true, []string{"inpatient_staff_ward_assignment"}, nil
	}
	return false, []string{"ward_scope_missing"}, nil
}

type coverageRow struct {
	CoverageId     string `db:"coverage_id"`
	StaffId        string `db:"staff_id"`
	StaffKind      string `db:"staff_kind"`
	WardId         string `db:"ward_id"`
	NurseStationId string `db:"nurse_station_id"`
	CoverageRole   string `db:"coverage_role"`
	ScopesJSON     []byte `db:"scopes_json"`
	ValidFromMs    int64  `db:"valid_from_ms"`
	ValidUntilMs   int64  `db:"valid_until_ms"`
	Status         string `db:"status"`
	Reason         string `db:"reason"`
	RowVersion     int64  `db:"row_version"`
	UpdatedAtMs    int64  `db:"updated_at_ms"`
}

func (r coverageRow) dto() (*mra.CoverageAssignmentDTO, error) {
	scopes, err := decodeJSON[[]string](r.ScopesJSON)
	if err != nil {
		return nil, err
	}
	return &mra.CoverageAssignmentDTO{
		CoverageId: r.CoverageId, StaffId: r.StaffId, StaffKind: r.StaffKind,
		WardId: r.WardId, NurseStationId: r.NurseStationId, CoverageRole: r.CoverageRole,
		Scopes: scopes, ValidFromMs: r.ValidFromMs, ValidUntilMs: r.ValidUntilMs,
		Status: r.Status, Reason: r.Reason, Version: r.RowVersion, UpdatedAtMs: r.UpdatedAtMs,
	}, nil
}

const coverageSelect = `SELECT assignment_id AS coverage_id,staff_id,staff_kind,ward_id,
 nurse_station_id,assignment_role AS coverage_role,scopes_json,valid_from_ms,valid_until_ms,
 status,reason,row_version,updated_at_ms FROM inpatient_staff_ward_assignments
 WHERE source_kind='TEMPORARY_COVERAGE'`

func (s *Store) CreateCoverageAssignment(
	ctx context.Context, item *mra.CoverageAssignmentDTO, actorID, requestID string,
) (*mra.CoverageAssignmentDTO, error) {
	var existingID string
	if err := s.db.GetContext(ctx, &existingID,
		"SELECT assignment_id FROM inpatient_staff_ward_assignments WHERE request_id=?", requestID); err == nil {
		var row coverageRow
		if err := s.db.GetContext(ctx, &row, coverageSelect+" AND assignment_id=?", existingID); err != nil {
			return nil, err
		}
		return row.dto()
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	now := s.now().UnixMilli()
	raw, err := jsonValue(item.Scopes)
	if err != nil {
		return nil, err
	}
	err = dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		var wardEnabled bool
		if err := tx.GetContext(ctx, &wardEnabled, "SELECT enabled FROM wards WHERE ward_id=?",
			item.WardId); err != nil {
			return notFound(err)
		}
		if !wardEnabled {
			return errno.ErrInvalidParam.WithMsg("ward is disabled")
		}
		if item.NurseStationId != "" {
			var station struct {
				WardID  string `db:"ward_id"`
				Enabled bool   `db:"enabled"`
			}
			if err := tx.GetContext(ctx, &station, `SELECT ward_id,enabled FROM nurse_stations
 WHERE nurse_station_id=?`, item.NurseStationId); err != nil {
				return notFound(err)
			}
			if !station.Enabled || station.WardID != item.WardId {
				return errno.ErrInvalidParam.WithMsg("nurse station must be enabled in coverage ward")
			}
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO inpatient_staff_ward_assignments
 (assignment_id,staff_id,staff_kind,ward_id,nurse_station_id,assignment_role,scopes_json,
 valid_from_ms,valid_until_ms,status,active,reason,row_version,active_slot,created_by,
 request_id,created_at_ms,updated_at_ms,source_kind,scope_key)
 VALUES(?,?,?,?,?,?,?,?,?,'ACTIVE',1,?,1,1,?,?,?,?,'TEMPORARY_COVERAGE',?)`,
			item.CoverageId, item.StaffId, item.StaffKind, item.WardId, item.NurseStationId,
			item.CoverageRole, raw, item.ValidFromMs, item.ValidUntilMs, item.Reason,
			actorID, requestID, now, now,
			"COVER:"+item.StaffId+":"+item.WardId+":"+item.NurseStationId+":"+item.CoverageRole,
		); err != nil {
			return duplicateConflict(err, "active coverage assignment already exists")
		}
		return s.audit(ctx, tx, actorID, "COVERAGE_ASSIGN", "coverage", item.CoverageId,
			requestID, map[string]any{
				"staff_id": item.StaffId, "ward_id": item.WardId,
				"valid_from_ms": item.ValidFromMs, "valid_until_ms": item.ValidUntilMs,
			}, now)
	})
	if err != nil {
		return nil, err
	}
	var row coverageRow
	if err := s.db.GetContext(ctx, &row, coverageSelect+" AND assignment_id=?", item.CoverageId); err != nil {
		return nil, notFound(err)
	}
	return row.dto()
}

func (s *Store) CancelCoverageAssignment(
	ctx context.Context, coverageID string, expectedVersion int64,
	reason, actorID, requestID string,
) (*mra.CoverageAssignmentDTO, error) {
	now := s.now().UnixMilli()
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		if applied, err := s.operationApplied(ctx, tx, requestID, "COVERAGE_CANCEL", coverageID); err != nil {
			return err
		} else if applied {
			return nil
		}
		var row coverageRow
		if err := tx.GetContext(ctx, &row, coverageSelect+" AND assignment_id=? FOR UPDATE",
			coverageID); err != nil {
			return notFound(err)
		}
		if row.RowVersion != expectedVersion {
			return errno.ErrSessionBusy.WithMsg("coverage version conflict")
		}
		if row.Status == "CANCELLED" {
			return nil
		}
		if _, err := tx.ExecContext(ctx, `UPDATE inpatient_staff_ward_assignments
 SET status='CANCELLED',active=0,reason=?,row_version=row_version+1,
 active_slot=NULL,updated_at_ms=?
 WHERE assignment_id=? AND source_kind='TEMPORARY_COVERAGE' AND row_version=?`,
			reason, now, coverageID, expectedVersion); err != nil {
			return err
		}
		return s.audit(ctx, tx, actorID, "COVERAGE_CANCEL", "coverage", coverageID,
			requestID, map[string]any{"reason": reason, "version": expectedVersion + 1}, now)
	})
	if err != nil {
		return nil, err
	}
	var row coverageRow
	if err := s.db.GetContext(ctx, &row, coverageSelect+" AND assignment_id=?", coverageID); err != nil {
		return nil, notFound(err)
	}
	return row.dto()
}

func (s *Store) ListCoverageAssignments(
	ctx context.Context, staffID, wardID, status string, limit, offset int32,
) ([]*mra.CoverageAssignmentDTO, error) {
	query := coverageSelect
	args := []any{}
	if staffID != "" {
		query += " AND staff_id=?"
		args = append(args, staffID)
	}
	if wardID != "" {
		query += " AND ward_id=?"
		args = append(args, wardID)
	}
	if status != "" {
		query += " AND status=?"
		args = append(args, status)
	}
	query += " ORDER BY valid_from_ms DESC,coverage_id LIMIT ? OFFSET ?"
	args = append(args, limit, offset)
	var rows []coverageRow
	if err := sqlx.SelectContext(ctx, s.db, &rows, query, args...); err != nil {
		return nil, err
	}
	out := make([]*mra.CoverageAssignmentDTO, 0, len(rows))
	for _, row := range rows {
		item, err := row.dto()
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, nil
}

type wardStandardRow struct {
	StandardId             string `db:"standard_id"`
	WardId                 string `db:"ward_id"`
	StandardVersion        int64  `db:"standard_version"`
	WardType               string `db:"ward_type"`
	Status                 string `db:"status"`
	SupportedCareLevelsRaw []byte `db:"supported_care_levels_json"`
	ConfigRaw              []byte `db:"config_json"`
	EffectiveFromMs        int64  `db:"effective_from_ms"`
	EffectiveUntilMs       int64  `db:"effective_until_ms"`
	PublishedBy            string `db:"published_by"`
	PublishedAtMs          int64  `db:"published_at_ms"`
	RowVersion             int64  `db:"row_version"`
	Reason                 string `db:"reason"`
	UpdatedAtMs            int64  `db:"updated_at_ms"`
}

func (r wardStandardRow) dto() (*mra.WardStandardDTO, error) {
	levels, err := decodeJSON[[]string](r.SupportedCareLevelsRaw)
	if err != nil {
		return nil, err
	}
	return &mra.WardStandardDTO{
		StandardId: r.StandardId, WardId: r.WardId, StandardVersion: r.StandardVersion,
		WardType: r.WardType, Status: r.Status, SupportedCareLevels: levels,
		ConfigJson: string(r.ConfigRaw), EffectiveFromMs: r.EffectiveFromMs,
		EffectiveUntilMs: r.EffectiveUntilMs, PublishedBy: r.PublishedBy,
		PublishedAtMs: r.PublishedAtMs, Version: r.RowVersion, Reason: r.Reason,
		UpdatedAtMs: r.UpdatedAtMs,
	}, nil
}

const wardStandardSelect = `SELECT standard_id,ward_id,standard_version,ward_type,status,
 supported_care_levels_json,config_json,effective_from_ms,effective_until_ms,published_by,
 published_at_ms,row_version,reason,updated_at_ms FROM ward_standards`

func (s *Store) CreateWardStandard(
	ctx context.Context, item *mra.WardStandardDTO, actorID, requestID string,
) (*mra.WardStandardDTO, error) {
	var existingID string
	if err := s.db.GetContext(ctx, &existingID,
		"SELECT standard_id FROM ward_standards WHERE request_id=?", requestID); err == nil {
		var row wardStandardRow
		if err := s.db.GetContext(ctx, &row, wardStandardSelect+" WHERE standard_id=?", existingID); err != nil {
			return nil, err
		}
		return row.dto()
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	now := s.now().UnixMilli()
	levelsRaw, err := jsonValue(item.SupportedCareLevels)
	if err != nil {
		return nil, err
	}
	configRaw := []byte(item.ConfigJson)
	err = dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		var wardEnabled bool
		if err := tx.GetContext(ctx, &wardEnabled, "SELECT enabled FROM wards WHERE ward_id=?",
			item.WardId); err != nil {
			return notFound(err)
		}
		if !wardEnabled {
			return errno.ErrInvalidParam.WithMsg("ward is disabled")
		}
		var maxVersion int64
		if err := tx.GetContext(ctx, &maxVersion, `SELECT COALESCE(MAX(standard_version),0)
 FROM ward_standards WHERE ward_id=? FOR UPDATE`, item.WardId); err != nil {
			return err
		}
		item.StandardVersion = maxVersion + 1
		if _, err := tx.ExecContext(ctx, `INSERT INTO ward_standards
 (standard_id,ward_id,standard_version,ward_type,status,supported_care_levels_json,config_json,
 effective_from_ms,effective_until_ms,published_by,published_at_ms,retired_at_ms,row_version,
 active_ward_slot,reason,actor_id,request_id,created_at_ms,updated_at_ms)
 VALUES(?,?,?,?, 'DRAFT',?,?,?,?, '',0,0,1,NULL,?,?,?,?,?)`,
			item.StandardId, item.WardId, item.StandardVersion, item.WardType,
			levelsRaw, configRaw, item.EffectiveFromMs, item.EffectiveUntilMs,
			item.Reason, actorID, requestID, now, now); err != nil {
			return duplicateConflict(err, "ward standard version already exists")
		}
		return s.audit(ctx, tx, actorID, "WARD_STANDARD_CREATE", "ward_standard",
			item.StandardId, requestID, map[string]any{
				"ward_id": item.WardId, "version": item.StandardVersion,
				"ward_type": item.WardType,
			}, now)
	})
	if err != nil {
		return nil, err
	}
	var row wardStandardRow
	if err := s.db.GetContext(ctx, &row, wardStandardSelect+" WHERE standard_id=?",
		item.StandardId); err != nil {
		return nil, notFound(err)
	}
	return row.dto()
}

func (s *Store) PublishWardStandard(
	ctx context.Context, standardID string, expectedVersion int64,
	reason, actorID, requestID string,
) (*mra.WardStandardDTO, error) {
	now := s.now().UnixMilli()
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		if applied, err := s.operationApplied(ctx, tx, requestID, "WARD_STANDARD_PUBLISH", standardID); err != nil {
			return err
		} else if applied {
			return nil
		}
		var row wardStandardRow
		if err := tx.GetContext(ctx, &row, wardStandardSelect+" WHERE standard_id=? FOR UPDATE",
			standardID); err != nil {
			return notFound(err)
		}
		if row.Status == "PUBLISHED" {
			return nil
		}
		if row.Status != "DRAFT" || row.RowVersion != expectedVersion {
			return errno.ErrSessionBusy.WithMsg("ward standard version conflict or immutable")
		}
		if _, err := tx.ExecContext(ctx, `UPDATE ward_standards
 SET status='RETIRED',active_ward_slot=NULL,retired_at_ms=?,row_version=row_version+1,updated_at_ms=?
 WHERE ward_id=? AND status='PUBLISHED' AND active_ward_slot=1`, now, now, row.WardId); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE ward_standards
 SET status='PUBLISHED',published_by=?,published_at_ms=?,active_ward_slot=1,
 reason=?,row_version=row_version+1,updated_at_ms=? WHERE standard_id=? AND row_version=?`,
			actorID, now, reason, now, standardID, expectedVersion); err != nil {
			return err
		}
		return s.audit(ctx, tx, actorID, "WARD_STANDARD_PUBLISH", "ward_standard", standardID,
			requestID, map[string]any{"version": expectedVersion + 1, "reason": reason}, now)
	})
	if err != nil {
		return nil, err
	}
	var row wardStandardRow
	if err := s.db.GetContext(ctx, &row, wardStandardSelect+" WHERE standard_id=?", standardID); err != nil {
		return nil, notFound(err)
	}
	return row.dto()
}

func (s *Store) ListWardStandards(
	ctx context.Context, wardID, status string, limit, offset int32,
) ([]*mra.WardStandardDTO, error) {
	query := wardStandardSelect + " WHERE 1=1"
	args := []any{}
	if wardID != "" {
		query += " AND ward_id=?"
		args = append(args, wardID)
	}
	if status != "" {
		query += " AND status=?"
		args = append(args, status)
	}
	query += " ORDER BY ward_id,standard_version DESC LIMIT ? OFFSET ?"
	args = append(args, limit, offset)
	var rows []wardStandardRow
	if err := sqlx.SelectContext(ctx, s.db, &rows, query, args...); err != nil {
		return nil, err
	}
	out := make([]*mra.WardStandardDTO, 0, len(rows))
	for _, row := range rows {
		item, err := row.dto()
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, nil
}

func currentWardStandardTx(
	ctx context.Context, tx *sqlx.Tx, wardID string, atMS int64,
) (*wardStandardRow, error) {
	var row wardStandardRow
	if err := tx.GetContext(ctx, &row, wardStandardSelect+` WHERE ward_id=? AND status='PUBLISHED'
 AND active_ward_slot=1 AND effective_from_ms<=?
 AND (effective_until_ms=0 OR effective_until_ms>?) FOR UPDATE`,
		wardID, atMS, atMS); err != nil {
		return nil, err
	}
	return &row, nil
}
