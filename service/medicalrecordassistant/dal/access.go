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
	if err := s.db.GetContext(ctx, &count, `SELECT COUNT(*) FROM doctor_ward_assignments a
 WHERE a.doctor_id=? AND a.ward_id=? AND `+accessCondition("a"),
		doctorID, wardID, nowMS, nowMS); err != nil {
		return err
	}
	if count == 0 {
		return errno.ErrNotFound
	}
	return nil
}

func (s *Store) RequirePatientAccess(ctx context.Context, doctorID, patientID string) error {
	nowMS := s.now().UnixMilli()
	var count int
	if err := s.db.GetContext(ctx, &count, `SELECT COUNT(*) FROM (
 SELECT 1 FROM doctor_patient_grants g
 WHERE g.doctor_id=? AND g.patient_id=? AND `+patientGrantAccessCondition("g")+`
 UNION ALL
 SELECT 1 FROM inpatient_cases c
 WHERE c.patient_id=? AND c.owner_doctor_id=?
 UNION ALL
 SELECT 1 FROM inpatient_cases c
 JOIN inpatient_encounters e ON e.case_no=c.case_no
 JOIN doctor_ward_assignments a ON a.ward_id=e.ward_id
 WHERE c.patient_id=? AND a.doctor_id=? AND `+accessCondition("a")+`
) granted`,
		doctorID, patientID, nowMS,
		patientID, doctorID,
		patientID, doctorID, nowMS, nowMS); err != nil {
		return err
	}
	if count == 0 {
		return errno.ErrNotFound
	}
	return nil
}

func (s *Store) RequireCaseAccess(ctx context.Context, doctorID, caseNo string) error {
	nowMS := s.now().UnixMilli()
	var count int
	if err := s.db.GetContext(ctx, &count, `SELECT COUNT(*) FROM (
 SELECT 1 FROM inpatient_cases c WHERE c.case_no=? AND c.owner_doctor_id=?
 UNION ALL
 SELECT 1 FROM inpatient_cases c JOIN doctor_patient_grants g ON g.patient_id=c.patient_id
 WHERE c.case_no=? AND g.doctor_id=? AND `+patientGrantAccessCondition("g")+`
 UNION ALL
 SELECT 1 FROM inpatient_cases c JOIN inpatient_encounters e ON e.case_no=c.case_no
 JOIN doctor_ward_assignments a ON a.ward_id=e.ward_id
 WHERE c.case_no=? AND a.doctor_id=? AND `+accessCondition("a")+`
) granted`,
		caseNo, doctorID,
		caseNo, doctorID, nowMS,
		caseNo, doctorID, nowMS, nowMS); err != nil {
		return err
	}
	if count == 0 {
		return errno.ErrNotFound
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
 LEFT JOIN doctor_ward_assignments a ON a.ward_id=e.ward_id AND a.doctor_id=?
 WHERE e.encounter_no=? AND (
   e.attending_doctor_id=? OR c.owner_doctor_id=? OR (
     a.assignment_id IS NOT NULL AND `+accessCondition("a")+`
   )
	)`, doctorID, encounterNo, doctorID, doctorID, nowMS, nowMS); err != nil {
		return err
	}
	if count == 0 {
		return errno.ErrNotFound
	}
	return nil
}

func (s *Store) RequireDocumentAccess(ctx context.Context, doctorID, documentID string) error {
	nowMS := s.now().UnixMilli()
	var count int
	if err := s.db.GetContext(ctx, &count, `SELECT COUNT(*) FROM inpatient_documents d
 JOIN inpatient_encounters e ON e.encounter_no=d.encounter_no
 JOIN inpatient_cases c ON c.case_no=e.case_no
 LEFT JOIN doctor_ward_assignments a ON a.ward_id=e.ward_id AND a.doctor_id=?
 WHERE d.document_id=? AND (
   e.attending_doctor_id=? OR c.owner_doctor_id=? OR (
     a.assignment_id IS NOT NULL AND `+accessCondition("a")+`
   )
)`, doctorID, documentID, doctorID, doctorID, nowMS, nowMS); err != nil {
		return err
	}
	if count == 0 {
		return errno.ErrNotFound
	}
	return nil
}

func (s *Store) RequireCareTaskAccess(ctx context.Context, doctorID, taskID string) error {
	nowMS := s.now().UnixMilli()
	var count int
	if err := s.db.GetContext(ctx, &count, `SELECT COUNT(*) FROM care_tasks t
 JOIN inpatient_encounters e ON e.encounter_no=t.encounter_no
 JOIN inpatient_cases c ON c.case_no=e.case_no
 LEFT JOIN doctor_ward_assignments a ON a.ward_id=e.ward_id AND a.doctor_id=?
 WHERE t.task_id=? AND (
   e.attending_doctor_id=? OR c.owner_doctor_id=? OR (
     a.assignment_id IS NOT NULL AND `+accessCondition("a")+`
   )
)`, doctorID, taskID, doctorID, doctorID, nowMS, nowMS); err != nil {
		return err
	}
	if count == 0 {
		return errno.ErrNotFound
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
 LEFT JOIN doctor_ward_assignments a ON a.ward_id=e.ward_id AND a.doctor_id=?
 WHERE ar.archive_id=? AND (
   e.attending_doctor_id=? OR c.owner_doctor_id=? OR (
     a.assignment_id IS NOT NULL AND `+accessCondition("a")+`
   )
)`, doctorID, archiveID, doctorID, doctorID, nowMS, nowMS); err != nil {
		return err
	}
	if count == 0 {
		return errno.ErrNotFound
	}
	return nil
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
		result, err := tx.ExecContext(ctx, `INSERT INTO doctor_ward_assignments
 (assignment_id,doctor_id,ward_id,assignment_role,active,valid_from_ms,valid_until_ms,
 reason,created_by,request_id,created_at_ms,updated_at_ms)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?)
 ON DUPLICATE KEY UPDATE
 assignment_role=VALUES(assignment_role),active=VALUES(active),
 valid_from_ms=VALUES(valid_from_ms),valid_until_ms=VALUES(valid_until_ms),
 reason=VALUES(reason),created_by=VALUES(created_by),request_id=VALUES(request_id),
 updated_at_ms=VALUES(updated_at_ms)`,
			item.AssignmentId, doctorID, wardID, role, active, validFromMS, validUntilMS,
			reason, actorID, requestID, nowMS, nowMS)
		if err != nil {
			return err
		}
		if _, err := result.RowsAffected(); err != nil {
			return err
		}
		if err := tx.GetContext(ctx, &item.AssignmentId, `SELECT assignment_id
 FROM doctor_ward_assignments WHERE doctor_id=? AND ward_id=?`, doctorID, wardID); err != nil {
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

func (s *Store) UpsertDoctorPatientGrant(
	ctx context.Context, doctorID, patientID string, active bool, validUntilMS int64,
	reason, actorID, requestID string,
) error {
	nowMS := s.now().UnixMilli()
	return dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		grantID := newID("DPG_")
		_, err := tx.ExecContext(ctx, `INSERT INTO doctor_patient_grants
 (grant_id,doctor_id,patient_id,active,valid_until_ms,reason,created_by,request_id,created_at_ms,updated_at_ms)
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
	_, err := tx.ExecContext(ctx, `INSERT IGNORE INTO doctor_ward_assignments
 (assignment_id,doctor_id,ward_id,assignment_role,active,valid_from_ms,valid_until_ms,
 reason,created_by,request_id,created_at_ms,updated_at_ms)
 VALUES(?,?,?,'ATTENDING',1,0,0,'ward creator',?,?,?,?)`,
		newID("DWA_"), doctorID, wardID, actorID, requestID, nowMS, nowMS)
	return err
}
