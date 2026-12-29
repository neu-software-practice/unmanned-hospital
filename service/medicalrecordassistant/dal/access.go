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

func accessCondition(alias string) string {
	return alias + `.active=1 AND (` + alias + `.valid_from_ms=0 OR ` + alias + `.valid_from_ms<=?)` +
		` AND (` + alias + `.valid_until_ms=0 OR ` + alias + `.valid_until_ms>?)`
}

func patientGrantAccessCondition(alias string) string {
	return alias + `.active=1 AND (` + alias + `.valid_until_ms=0 OR ` + alias + `.valid_until_ms>?)`
}

func (s *Store) RequireWardAccess(ctx context.Context, doctorID, wardID string) error {
	nowMS := s.now().UnixMilli()
	var count int
	if err := s.db.GetContext(ctx, &count, `SELECT COUNT(*) FROM inpatient_staff_ward_assignments a
 WHERE a.staff_id=? AND a.ward_id=? AND `+accessCondition("a"),
		doctorID, wardID, nowMS, nowMS); err != nil {
		return err
	}
	if count == 0 {
		return accessDeniedOrMissing(
			ctx, s.db, `SELECT COUNT(*) FROM wards WHERE ward_id=?`, wardID,
		)
	}
	return nil
}

func (s *Store) RequirePatientAccess(ctx context.Context, doctorID, patientID string) error {
	nowMS := s.now().UnixMilli()
	var count int
	if err := s.db.GetContext(ctx, &count, `SELECT COUNT(*) FROM (
 SELECT 1 FROM inpatient_staff_patient_grants g
 WHERE g.staff_id=? AND g.patient_id=? AND `+patientGrantAccessCondition("g")+`
 UNION ALL
 SELECT 1 FROM inpatient_cases c
 WHERE c.patient_id=? AND c.owner_doctor_id=?
 UNION ALL
 SELECT 1 FROM inpatient_cases c
 JOIN inpatient_encounters e ON e.case_no=c.case_no
 JOIN inpatient_staff_ward_assignments a ON a.ward_id=e.ward_id
 WHERE c.patient_id=? AND a.staff_id=? AND `+accessCondition("a")+`
) granted`,
		doctorID, patientID, nowMS,
		patientID, doctorID,
		patientID, doctorID, nowMS, nowMS); err != nil {
		return err
	}
	if count == 0 {
		return accessDeniedOrMissing(
			ctx, s.db, `SELECT COUNT(*) FROM inpatient_cases WHERE patient_id=?`, patientID,
		)
	}
	return nil
}

func (s *Store) RequireCaseAccess(ctx context.Context, doctorID, caseNo string) error {
	nowMS := s.now().UnixMilli()
	var count int
	if err := s.db.GetContext(ctx, &count, `SELECT COUNT(*) FROM (
 SELECT 1 FROM inpatient_cases c WHERE c.case_no=? AND c.owner_doctor_id=?
 UNION ALL
 SELECT 1 FROM inpatient_cases c JOIN inpatient_staff_patient_grants g ON g.patient_id=c.patient_id
 WHERE c.case_no=? AND g.staff_id=? AND `+patientGrantAccessCondition("g")+`
 UNION ALL
 SELECT 1 FROM inpatient_cases c JOIN inpatient_encounters e ON e.case_no=c.case_no
 JOIN inpatient_staff_ward_assignments a ON a.ward_id=e.ward_id
 WHERE c.case_no=? AND a.staff_id=? AND `+accessCondition("a")+`
) granted`,
		caseNo, doctorID,
		caseNo, doctorID, nowMS,
		caseNo, doctorID, nowMS, nowMS); err != nil {
		return err
	}
	if count == 0 {
		return accessDeniedOrMissing(
			ctx, s.db, `SELECT COUNT(*) FROM inpatient_cases WHERE case_no=?`, caseNo,
		)
	}
	return nil
}

func (s *Store) RequireEncounterAccess(ctx context.Context, doctorID, encounterNo string) error {
	nowMS := s.now().UnixMilli()
	return requireEncounterAccess(ctx, s.db, doctorID, encounterNo, nowMS)
}

func requireEncounterAccess(
	ctx context.Context, q sqlx.QueryerContext, doctorID, encounterNo string, nowMS int64,
) error {
	var count int
	if err := sqlx.GetContext(ctx, q, &count, `SELECT COUNT(*) FROM inpatient_encounters e
 JOIN inpatient_cases c ON c.case_no=e.case_no
 LEFT JOIN inpatient_staff_ward_assignments a ON a.ward_id=e.ward_id AND a.staff_id=?
 WHERE e.encounter_no=? AND (
   e.attending_doctor_id=? OR c.owner_doctor_id=? OR (
     a.assignment_id IS NOT NULL AND `+accessCondition("a")+`
   )
	)`, doctorID, encounterNo, doctorID, doctorID, nowMS, nowMS); err != nil {
		return err
	}
	if count == 0 {
		return accessDeniedOrMissing(
			ctx, q, `SELECT COUNT(*) FROM inpatient_encounters WHERE encounter_no=?`, encounterNo,
		)
	}
	return nil
}

func (s *Store) RequireDocumentAccess(ctx context.Context, doctorID, documentID string) error {
	nowMS := s.now().UnixMilli()
	var count int
	if err := s.db.GetContext(ctx, &count, `SELECT COUNT(*) FROM inpatient_documents d
 JOIN inpatient_encounters e ON e.encounter_no=d.encounter_no
 JOIN inpatient_cases c ON c.case_no=e.case_no
 LEFT JOIN inpatient_staff_ward_assignments a ON a.ward_id=e.ward_id AND a.staff_id=?
 WHERE d.document_id=? AND (
   e.attending_doctor_id=? OR c.owner_doctor_id=? OR (
     a.assignment_id IS NOT NULL AND `+accessCondition("a")+`
   )
)`, doctorID, documentID, doctorID, doctorID, nowMS, nowMS); err != nil {
		return err
	}
	if count == 0 {
		return accessDeniedOrMissing(
			ctx, s.db, `SELECT COUNT(*) FROM inpatient_documents WHERE document_id=?`, documentID,
		)
	}
	return nil
}

func (s *Store) requireArchiveAccess(
	ctx context.Context, q sqlx.QueryerContext, doctorID, archiveID string,
) error {
	nowMS := s.now().UnixMilli()
	var count int
	if err := sqlx.GetContext(ctx, q, &count, `SELECT COUNT(*) FROM case_archives ar
 JOIN inpatient_encounters e ON e.encounter_no=ar.encounter_no
 JOIN inpatient_cases c ON c.case_no=e.case_no
 LEFT JOIN inpatient_staff_ward_assignments a ON a.ward_id=e.ward_id AND a.staff_id=?
 WHERE ar.archive_id=? AND (
   e.attending_doctor_id=? OR c.owner_doctor_id=? OR (
     a.assignment_id IS NOT NULL AND `+accessCondition("a")+`
   )
)`, doctorID, archiveID, doctorID, doctorID, nowMS, nowMS); err != nil {
		return err
	}
	if count == 0 {
		return accessDeniedOrMissing(
			ctx, q, `SELECT COUNT(*) FROM case_archives WHERE archive_id=?`, archiveID,
		)
	}
	return nil
}

func accessDeniedOrMissing(
	ctx context.Context, q sqlx.QueryerContext, existenceQuery string, id string,
) error {
	var exists int
	if err := sqlx.GetContext(ctx, q, &exists, existenceQuery, id); err != nil {
		return err
	}
	if exists > 0 {
		return errno.ErrForbidden
	}
	return errno.ErrNotFound
}

func (s *Store) UpsertDoctorWardAssignment(
	ctx context.Context, doctorID, wardID, role string, active bool,
	validFromMS, validUntilMS int64, reason, actorID, requestID string,
) (*mra.DoctorWardAssignmentDTO, error) {
	nowMS := s.now().UnixMilli()
	item := &mra.DoctorWardAssignmentDTO{
		AssignmentId: newID("DWA_"), DoctorId: doctorID, WardId: wardID,
		AssignmentRole: role, Active: active, ValidFromMs: validFromMS, ValidUntilMs: validUntilMS,
		Reason: reason, CreatedBy: actorID,
		CreatedAtMs: nowMS, UpdatedAtMs: nowMS,
	}
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		var existingID string
		err := tx.GetContext(ctx, &existingID, `SELECT assignment_id
 FROM inpatient_staff_ward_assignments
 WHERE source_kind='DOCTOR_WARD' AND staff_id=? AND ward_id=? FOR UPDATE`,
			doctorID, wardID)
		activeSlot := any(nil)
		if active {
			activeSlot = 1
		}
		if err == nil {
			item.AssignmentId = existingID
			if _, err := tx.ExecContext(ctx, `UPDATE inpatient_staff_ward_assignments SET
 assignment_role=?,active=?,valid_from_ms=?,valid_until_ms=?,reason=?,created_by=?,
 request_id=?,updated_at_ms=?,row_version=row_version+1,active_slot=?,status=?
 WHERE assignment_id=?`,
				role, active, validFromMS, validUntilMS, reason, actorID,
				requestID, nowMS, activeSlot,
				map[bool]string{true: "ACTIVE", false: "DISABLED"}[active], existingID,
			); err != nil {
				return err
			}
		} else if errors.Is(err, sql.ErrNoRows) {
			if _, err := tx.ExecContext(ctx, `INSERT INTO inpatient_staff_ward_assignments
 (assignment_id,staff_id,staff_kind,ward_id,nurse_station_id,assignment_role,scopes_json,
 active,valid_from_ms,valid_until_ms,source_kind,status,reason,created_by,request_id,
 created_at_ms,updated_at_ms,row_version,scope_key,active_slot)
 VALUES(?,?,'DOCTOR',?,'',?,JSON_ARRAY(),?,?,?,'DOCTOR_WARD',?,?,?,?,?,?,1,?,?)`,
				item.AssignmentId, doctorID, wardID, role, active, validFromMS, validUntilMS,
				map[bool]string{true: "ACTIVE", false: "DISABLED"}[active],
				reason, actorID, requestID, nowMS, nowMS,
				"DOCTOR:"+doctorID+":"+wardID, activeSlot,
			); err != nil {
				return err
			}
		} else {
			return err
		}
		if applied, err := s.operationApplied(
			ctx, tx, requestID, "DOCTOR_WARD_ASSIGN", item.AssignmentId,
		); err != nil {
			return err
		} else if applied {
			return nil
		}
		return s.audit(ctx, tx, actorID, "DOCTOR_WARD_ASSIGN", "doctor_ward_assignment",
			item.AssignmentId, requestID,
			map[string]any{"doctor_id": doctorID, "ward_id": wardID, "active": active, "reason": reason}, nowMS)
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, errno.ErrNotFound
		}
		return nil, err
	}
	return item, nil
}

func (s *Store) ListDoctorWardAssignments(
	ctx context.Context, staffID, wardID string, includeDisabled bool, limit, offset int32,
) ([]*mra.DoctorWardAssignmentDTO, error) {
	query := `SELECT assignment_id,staff_id AS doctor_id,ward_id,assignment_role,active,
 valid_from_ms,valid_until_ms,reason,created_by,created_at_ms,updated_at_ms
 FROM inpatient_staff_ward_assignments WHERE source_kind='DOCTOR_WARD'`
	args := []any{}
	if staffID != "" {
		query += " AND staff_id=?"
		args = append(args, staffID)
	}
	if wardID != "" {
		query += " AND ward_id=?"
		args = append(args, wardID)
	}
	if !includeDisabled {
		query += " AND active=1"
	}
	query += " ORDER BY staff_id,ward_id LIMIT ? OFFSET ?"
	args = append(args, limit, offset)
	var rows []struct {
		AssignmentId   string `db:"assignment_id"`
		DoctorId       string `db:"doctor_id"`
		WardId         string `db:"ward_id"`
		AssignmentRole string `db:"assignment_role"`
		Active         bool   `db:"active"`
		ValidFromMs    int64  `db:"valid_from_ms"`
		ValidUntilMs   int64  `db:"valid_until_ms"`
		Reason         string `db:"reason"`
		CreatedBy      string `db:"created_by"`
		CreatedAtMs    int64  `db:"created_at_ms"`
		UpdatedAtMs    int64  `db:"updated_at_ms"`
	}
	if err := sqlx.SelectContext(ctx, s.db, &rows, query, args...); err != nil {
		return nil, err
	}
	out := make([]*mra.DoctorWardAssignmentDTO, 0, len(rows))
	for _, row := range rows {
		out = append(out, &mra.DoctorWardAssignmentDTO{
			AssignmentId: row.AssignmentId, DoctorId: row.DoctorId,
			WardId: row.WardId, AssignmentRole: row.AssignmentRole,
			Active: row.Active, ValidFromMs: row.ValidFromMs,
			ValidUntilMs: row.ValidUntilMs, Reason: row.Reason,
			CreatedBy: row.CreatedBy, CreatedAtMs: row.CreatedAtMs,
			UpdatedAtMs: row.UpdatedAtMs,
		})
	}
	return out, nil
}

func (s *Store) UpsertDoctorPatientGrant(
	ctx context.Context, doctorID, patientID string, active bool, validUntilMS int64,
	reason, actorID, requestID string,
) error {
	nowMS := s.now().UnixMilli()
	return dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		grantID := newID("DPG_")
		_, err := tx.ExecContext(ctx, `INSERT INTO inpatient_staff_patient_grants
 (grant_id,staff_id,patient_id,active,valid_until_ms,reason,created_by,request_id,created_at_ms,updated_at_ms)
 VALUES(?,?,?,?,?,?,?,?,?,?)
 ON DUPLICATE KEY UPDATE active=VALUES(active),valid_until_ms=VALUES(valid_until_ms),
 reason=VALUES(reason),created_by=VALUES(created_by),request_id=VALUES(request_id),
 updated_at_ms=VALUES(updated_at_ms)`,
			grantID, doctorID, patientID, active, validUntilMS, reason, actorID, requestID, nowMS, nowMS)
		if err != nil {
			return err
		}
		return s.audit(ctx, tx, actorID, "DOCTOR_PATIENT_GRANT", "doctor_patient_grant",
			doctorID+":"+patientID, requestID,
			map[string]any{"doctor_id": doctorID, "patient_id": patientID, "active": active, "reason": reason}, nowMS)
	})
}

func (s *Store) ListDoctorPatientGrants(
	ctx context.Context, staffID, patientID string, includeDisabled bool, limit, offset int32,
) ([]*mra.InpatientPatientGrantDTO, error) {
	query := `SELECT grant_id,staff_id AS doctor_id,patient_id,active,valid_until_ms,
 reason,created_by,created_at_ms,updated_at_ms
 FROM inpatient_staff_patient_grants WHERE 1=1`
	args := []any{}
	if staffID != "" {
		query += " AND staff_id=?"
		args = append(args, staffID)
	}
	if patientID != "" {
		query += " AND patient_id=?"
		args = append(args, patientID)
	}
	if !includeDisabled {
		query += " AND active=1"
	}
	query += " ORDER BY staff_id,patient_id LIMIT ? OFFSET ?"
	args = append(args, limit, offset)
	var rows []struct {
		GrantId      string `db:"grant_id"`
		DoctorId     string `db:"doctor_id"`
		PatientId    string `db:"patient_id"`
		Active       bool   `db:"active"`
		ValidUntilMs int64  `db:"valid_until_ms"`
		Reason       string `db:"reason"`
		CreatedBy    string `db:"created_by"`
		CreatedAtMs  int64  `db:"created_at_ms"`
		UpdatedAtMs  int64  `db:"updated_at_ms"`
	}
	if err := sqlx.SelectContext(ctx, s.db, &rows, query, args...); err != nil {
		return nil, err
	}
	out := make([]*mra.InpatientPatientGrantDTO, 0, len(rows))
	for _, row := range rows {
		out = append(out, &mra.InpatientPatientGrantDTO{
			GrantId: row.GrantId, DoctorId: row.DoctorId, PatientId: row.PatientId,
			Active: row.Active, ValidUntilMs: row.ValidUntilMs, Reason: row.Reason,
			CreatedBy: row.CreatedBy, CreatedAtMs: row.CreatedAtMs,
			UpdatedAtMs: row.UpdatedAtMs,
		})
	}
	return out, nil
}

func (s *Store) AuditAccess(
	ctx context.Context, actorID, action, resourceType, resourceID, requestID string,
) error {
	nowMS := s.now().UnixMilli()
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		return s.audit(ctx, tx, actorID, action, resourceType, resourceID,
			requestID, map[string]any{"access": "READ"}, nowMS)
	})
	if errno.CodeOf(err) == errno.ErrSessionBusy.Code {
		return nil
	}
	return err
}

func grantWardScopeTx(
	ctx context.Context, tx *sqlx.Tx, doctorID, wardID, actorID, requestID string, nowMS int64,
) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO inpatient_staff_ward_assignments
 (assignment_id,staff_id,staff_kind,ward_id,nurse_station_id,assignment_role,scopes_json,
 active,valid_from_ms,valid_until_ms,source_kind,status,reason,created_by,request_id,
 created_at_ms,updated_at_ms,row_version,scope_key,active_slot)
 VALUES(?,?,'DOCTOR',?,'','ATTENDING',JSON_ARRAY(),1,0,0,'DOCTOR_WARD','ACTIVE',
 'ward creator',?,?,?,?,1,?,1)`,
		newID("DWA_"), doctorID, wardID, actorID, requestID, nowMS, nowMS,
		"DOCTOR:"+doctorID+":"+wardID)
	return err
}
