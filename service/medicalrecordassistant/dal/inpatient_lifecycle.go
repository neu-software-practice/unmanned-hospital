package dal

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jmoiron/sqlx"
	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/dbx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

const (
	preAdmissionPending   = "PENDING"
	preAdmissionWaiting   = "WAITING"
	preAdmissionReserved  = "RESERVED"
	preAdmissionAdmitted  = "ADMITTED"
	preAdmissionCancelled = "CANCELLED"

	reservationActive = "ACTIVE"
)

type preAdmissionRow struct {
	PreAdmissionNo         string `db:"pre_admission_no"`
	CaseNo                 string `db:"case_no"`
	PatientId              string `db:"patient_id"`
	Source                 string `db:"source"`
	SourceEncounterId      string `db:"source_encounter_id"`
	Department             string `db:"department"`
	PreferredWardId        string `db:"preferred_ward_id"`
	PreferredBedId         string `db:"preferred_bed_id"`
	ReservationNo          string `db:"reservation_no"`
	ReservedBedId          string `db:"reserved_bed_id"`
	ReservationExpiresAtMs int64  `db:"reservation_expires_at_ms"`
	AdmissionReason        string `db:"admission_reason"`
	PreliminaryDiagnosis   string `db:"preliminary_diagnosis"`
	ExpectedAdmittedAtMs   int64  `db:"expected_admitted_at_ms"`
	Priority               string `db:"priority"`
	Attention              string `db:"attention"`
	Status                 string `db:"status"`
	EncounterNo            string `db:"encounter_no"`
	CancellationReason     string `db:"cancellation_reason"`
	CancelledAtMs          int64  `db:"cancelled_at_ms"`
	Version                int64  `db:"version"`
	Demo                   bool   `db:"demo"`
	CreatedAtMs            int64  `db:"created_at_ms"`
	UpdatedAtMs            int64  `db:"updated_at_ms"`
}

func (r preAdmissionRow) dto() *mra.PreAdmissionDTO {
	return &mra.PreAdmissionDTO{
		PreAdmissionNo:         r.PreAdmissionNo,
		CaseNo:                 r.CaseNo,
		PatientId:              r.PatientId,
		Source:                 r.Source,
		SourceEncounterId:      r.SourceEncounterId,
		Department:             r.Department,
		PreferredWardId:        r.PreferredWardId,
		PreferredBedId:         r.PreferredBedId,
		ReservationNo:          r.ReservationNo,
		ReservedBedId:          r.ReservedBedId,
		ReservationExpiresAtMs: r.ReservationExpiresAtMs,
		AdmissionReason:        r.AdmissionReason,
		PreliminaryDiagnosis:   r.PreliminaryDiagnosis,
		ExpectedAdmittedAtMs:   r.ExpectedAdmittedAtMs,
		Priority:               r.Priority,
		Attention:              r.Attention,
		Status:                 r.Status,
		EncounterNo:            r.EncounterNo,
		CancellationReason:     r.CancellationReason,
		CancelledAtMs:          r.CancelledAtMs,
		Version:                r.Version,
		Demo:                   r.Demo,
		CreatedAtMs:            r.CreatedAtMs,
		UpdatedAtMs:            r.UpdatedAtMs,
	}
}

const preAdmissionSelect = `SELECT p.pre_admission_no,p.case_no,p.patient_id,p.source,
 COALESCE(p.source_encounter_id,'') AS source_encounter_id,p.department,
 COALESCE(NULLIF(p.preferred_ward_id,''),p.ward_id) AS preferred_ward_id,
 COALESCE(NULLIF(p.preferred_bed_id,''),p.bed_id) AS preferred_bed_id,
 COALESCE(r.reservation_no,'') AS reservation_no,
 COALESCE(r.bed_id,'') AS reserved_bed_id,COALESCE(r.expires_at_ms,0) AS reservation_expires_at_ms,
 p.admission_reason,p.preliminary_diagnosis,p.expected_admitted_at_ms,p.priority,p.attention,
 p.pre_status AS status,
 CASE WHEN p.pre_status='ADMITTED' THEN p.encounter_no ELSE '' END AS encounter_no,
 p.cancellation_reason,p.cancelled_at_ms,p.version,p.demo,p.created_at_ms,p.updated_at_ms
 FROM inpatient_encounters p
 LEFT JOIN bed_reservations r ON r.pre_admission_no=p.pre_admission_no
 AND r.active_pre_admission_slot=1
 WHERE p.pre_admission_no IS NOT NULL`

func getPreAdmissionBy(
	ctx context.Context, q sqlx.QueryerContext, where string, arg any, lock bool,
) (*preAdmissionRow, error) {
	query := preAdmissionSelect + " AND " + where
	if lock {
		// Lock only the authoritative pre-admission row; the active reservation is locked separately.
		if err := sqlx.GetContext(ctx, q, &struct {
			PreAdmissionNo string `db:"pre_admission_no"`
		}{}, "SELECT p.pre_admission_no FROM inpatient_encounters p WHERE "+where+" FOR UPDATE", arg); err != nil {
			return nil, err
		}
	}
	var row preAdmissionRow
	if err := sqlx.GetContext(ctx, q, &row, query, arg); err != nil {
		return nil, err
	}
	return &row, nil
}

func (s *Store) lifecycleEvent(
	ctx context.Context,
	q sqlExecer,
	aggregateType, aggregateID, eventType string,
	payload any,
	effectiveAtMS, recordedAtMS int64,
	actorID, requestID string,
) error {
	return s.audit(ctx, q, actorID, eventType, aggregateType, aggregateID, requestID,
		map[string]any{"_lifecycle": map[string]any{
			"effective_at_ms": effectiveAtMS,
			"payload":         payload,
		}}, recordedAtMS)
}

func (s *Store) preAdmissionByRequest(
	ctx context.Context, requestID string,
) (*mra.PreAdmissionDTO, error) {
	var preAdmissionNo string
	if err := s.db.GetContext(ctx, &preAdmissionNo,
		`SELECT pre_admission_no FROM inpatient_encounters
 WHERE request_id=? AND pre_admission_no IS NOT NULL`, requestID); err != nil {
		return nil, notFound(err)
	}
	return s.GetPreAdmission(ctx, preAdmissionNo)
}

func (s *Store) CreatePreAdmission(
	ctx context.Context,
	item *mra.PreAdmissionDTO,
	bedID string,
	reservationExpiresAtMS int64,
	actorID, reason, requestID string,
) (*mra.PreAdmissionDTO, error) {
	if existing, err := s.preAdmissionByRequest(ctx, requestID); err == nil {
		return existing, nil
	} else if !errors.Is(err, errno.ErrNotFound) {
		return nil, err
	}
	now := s.now().UnixMilli()
	status := preAdmissionPending
	if bedID == "" {
		status = preAdmissionWaiting
	}
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		caseItem, err := getCaseBy(ctx, tx, "case_no=?", item.CaseNo, true)
		if err != nil {
			return notFound(err)
		}
		var active int
		if err := sqlx.GetContext(ctx, tx, &active, `SELECT COUNT(*) FROM inpatient_encounters
 WHERE patient_id=? AND status IN ('ADMITTED','IN_HOSPITAL')`, caseItem.PatientId); err != nil {
			return err
		}
		if active > 0 {
			return errno.ErrSessionBusy.WithMsg("patient already has an active admission")
		}
		var existingActive int
		if err := sqlx.GetContext(ctx, tx, &existingActive, `SELECT COUNT(*)
 FROM inpatient_encounters WHERE patient_id=? AND pre_status IN ('PENDING','WAITING','RESERVED')`,
			caseItem.PatientId); err != nil {
			return err
		}
		if existingActive > 0 {
			return errno.ErrSessionBusy.WithMsg("patient already has an active pre-admission")
		}
		if item.Source == "OUTPATIENT" && item.SourceEncounterId != "" {
			var duplicateSource int
			if err := sqlx.GetContext(ctx, tx, &duplicateSource, `SELECT COUNT(*)
 FROM inpatient_encounters
 WHERE source_encounter_id=? AND source_encounter_id<>''
 AND status<>'CANCELLED'
 AND (status IN ('ADMITTED','IN_HOSPITAL') OR pre_status IN ('PENDING','WAITING','RESERVED','ADMITTED'))`,
				item.SourceEncounterId); err != nil {
				return err
			}
			if duplicateSource > 0 {
				return errno.ErrSessionBusy.WithMsg(
					"outpatient encounter already has an inpatient registration")
			}
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO inpatient_encounters
 (encounter_no,case_no,patient_id,department,ward_id,bed_id,attending_doctor_id,
 responsible_nursing_resource,nursing_level,condition_level,chief_complaint,admission_diagnosis,
 status,admitted_at_ms,recorded_at_ms,demo,request_id,created_at_ms,updated_at_ms,
 pre_status,pre_admission_no,source,source_encounter_id,preferred_ward_id,preferred_bed_id,
 admission_reason,preliminary_diagnosis,expected_admitted_at_ms,priority,attention)
 VALUES(?,?,?,?,?,?,'','','','',?,?,'PRE_ADMISSION',0,?,?,?,?,?,?,?,?,
 NULLIF(?,''),?,?,?,?,?,?,?)`,
			item.PreAdmissionNo, item.CaseNo, caseItem.PatientId, item.Department,
			item.PreferredWardId, item.PreferredBedId,
			item.AdmissionReason, item.PreliminaryDiagnosis, now,
			item.Demo, requestID, now, now, status, item.PreAdmissionNo, item.Source,
			item.SourceEncounterId, item.PreferredWardId, item.PreferredBedId,
			item.AdmissionReason, item.PreliminaryDiagnosis,
			item.ExpectedAdmittedAtMs, item.Priority, item.Attention)
		if err != nil {
			return duplicateConflict(err, "active pre-admission already exists")
		}
		if bedID == "" {
			if err := insertWaitlistTx(ctx, tx, item.PreAdmissionNo, caseItem.PatientId,
				item.PreferredWardId, item.Priority, now, actorID, requestID, newID); err != nil {
				return err
			}
		} else {
			locked, err := getPreAdmissionBy(ctx, tx, "p.pre_admission_no=?", item.PreAdmissionNo, false)
			if err != nil {
				return err
			}
			if err := s.reservePreAdmissionBedTx(ctx, tx, locked, bedID, reservationExpiresAtMS,
				item.Version, reason, actorID, requestID, now, false,
				bedReservationConstraint{}); err != nil {
				return err
			}
		}
		if err := s.lifecycleEvent(ctx, tx, "PRE_ADMISSION", item.PreAdmissionNo, "CREATED",
			map[string]any{
				"source": item.Source, "source_encounter_id": item.SourceEncounterId,
				"ward_id": item.PreferredWardId, "reason": reason,
			},
			now, now, actorID, requestID); err != nil {
			return err
		}
		if err := s.audit(ctx, tx, actorID, "PRE_ADMISSION_CREATE", "pre_admission",
			item.PreAdmissionNo, requestID, map[string]any{"case_no": item.CaseNo}, now); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		if existing, getErr := s.preAdmissionByRequest(ctx, requestID); getErr == nil {
			return existing, nil
		}
		return nil, err
	}
	return s.GetPreAdmission(ctx, item.PreAdmissionNo)
}

func insertWaitlistTx(
	ctx context.Context,
	tx *sqlx.Tx,
	preAdmissionNo, patientID, wardID, priority string,
	now int64,
	actorID, requestID string,
	id func(string) string,
) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO bed_waitlist_entries
 (waitlist_id,pre_admission_no,patient_id,ward_id,priority,status,enqueued_at_ms,expires_at_ms,
 ended_at_ms,request_id,active_pre_admission_slot)
 SELECT ?, ?, ?, ?, ?, 'WAITING', ?, 0, 0, ?, 1
 WHERE NOT EXISTS (SELECT 1 FROM bed_waitlist_entries WHERE pre_admission_no=? AND active_pre_admission_slot=1)`,
		id("WAIT_"), preAdmissionNo, patientID, wardID, priority, now, requestID, preAdmissionNo)
	return duplicateConflict(err, "pre-admission is already in the bed waitlist")
}

func (s *Store) GetPreAdmission(
	ctx context.Context, preAdmissionNo string,
) (*mra.PreAdmissionDTO, error) {
	row, err := getPreAdmissionBy(ctx, s.db, "p.pre_admission_no=?", preAdmissionNo, false)
	if err != nil {
		return nil, notFound(err)
	}
	return row.dto(), nil
}

func (s *Store) ListPreAdmissions(
	ctx context.Context, patientID, wardID, status string, limit, offset int32,
) ([]*mra.PreAdmissionDTO, error) {
	query := preAdmissionSelect + " AND 1=1"
	args := []any{}
	if patientID != "" {
		query += " AND p.patient_id=?"
		args = append(args, patientID)
	}
	if wardID != "" {
		query += " AND p.preferred_ward_id=?"
		args = append(args, wardID)
	}
	if status != "" {
		query += " AND p.pre_status=?"
		args = append(args, status)
	}
	query += " ORDER BY p.created_at_ms DESC,p.encounter_no DESC LIMIT ? OFFSET ?"
	args = append(args, limit, offset)
	var rows []preAdmissionRow
	if err := sqlx.SelectContext(ctx, s.db, &rows, query, args...); err != nil {
		return nil, err
	}
	out := make([]*mra.PreAdmissionDTO, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.dto())
	}
	return out, nil
}

func (s *Store) ReservePreAdmissionBed(
	ctx context.Context,
	preAdmissionNo, bedID string,
	expiresAtMS, expectedVersion int64,
	reason, actorID, requestID string,
) (*mra.PreAdmissionDTO, error) {
	now := s.now().UnixMilli()
	var reservedFor string
	err := s.db.GetContext(ctx, &reservedFor,
		"SELECT pre_admission_no FROM bed_reservations WHERE request_id=?", requestID)
	if err == nil {
		return s.GetPreAdmission(ctx, reservedFor)
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	err = dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		locked, err := getPreAdmissionBy(ctx, tx, "p.pre_admission_no=?", preAdmissionNo, true)
		if err != nil {
			return notFound(err)
		}
		return s.reservePreAdmissionBedTx(ctx, tx, locked, bedID, expiresAtMS,
			expectedVersion, reason, actorID, requestID, now, true,
			bedReservationConstraint{})
	})
	if err != nil {
		var reservedFor string
		if getErr := s.db.GetContext(ctx, &reservedFor,
			"SELECT pre_admission_no FROM bed_reservations WHERE request_id=?", requestID); getErr == nil {
			return s.GetPreAdmission(ctx, reservedFor)
		}
		return nil, err
	}
	return s.GetPreAdmission(ctx, preAdmissionNo)
}

type bedReservationConstraint struct {
	ExpectedBedVersion int64
	WardID             string
	NurseStationID     string
	BedClass           string
	IsolationKind      string
}

func (s *Store) ReserveAgentBed(
	ctx context.Context,
	preAdmissionNo, bedID string,
	expiresAtMS, expectedVersion, expectedBedVersion int64,
	wardID, nurseStationID, bedClass, isolationKind string,
	reason, actorID, requestID string,
) (*mra.PreAdmissionDTO, error) {
	now := s.now().UnixMilli()
	var reservedFor string
	err := s.db.GetContext(ctx, &reservedFor,
		"SELECT pre_admission_no FROM bed_reservations WHERE request_id=?",
		requestID)
	if err == nil {
		return s.GetPreAdmission(ctx, reservedFor)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	err = dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		locked, getErr := getPreAdmissionBy(
			ctx, tx, "p.pre_admission_no=?", preAdmissionNo, true,
		)
		if getErr != nil {
			return notFound(getErr)
		}
		return s.reservePreAdmissionBedTx(
			ctx, tx, locked, bedID, expiresAtMS, expectedVersion,
			reason, actorID, requestID, now, true,
			bedReservationConstraint{
				ExpectedBedVersion: expectedBedVersion,
				WardID:             wardID, NurseStationID: nurseStationID,
				BedClass: bedClass, IsolationKind: isolationKind,
			},
		)
	})
	if err != nil {
		var existingFor string
		if getErr := s.db.GetContext(
			ctx, &existingFor,
			"SELECT pre_admission_no FROM bed_reservations WHERE request_id=?",
			requestID,
		); getErr == nil {
			return s.GetPreAdmission(ctx, existingFor)
		}
		return nil, err
	}
	return s.GetPreAdmission(ctx, preAdmissionNo)
}

func (s *Store) reservePreAdmissionBedTx(
	ctx context.Context,
	tx *sqlx.Tx,
	locked *preAdmissionRow,
	bedID string,
	expiresAtMS, expectedVersion int64,
	reason, actorID, requestID string,
	now int64,
	checkVersion bool,
	constraint bedReservationConstraint,
) error {
	if checkVersion && locked.Version != expectedVersion {
		return errno.ErrSessionBusy.WithMsg("pre-admission version conflict")
	}
	if locked.Status != preAdmissionPending && locked.Status != preAdmissionWaiting {
		return errno.ErrInvalidParam.WithMsg("pre-admission cannot reserve a bed")
	}
	var bed struct {
		WardID        string `db:"ward_id"`
		Department    string `db:"department"`
		Status        string `db:"status"`
		AllowedGender string `db:"allowed_gender"`
		WardEnabled   bool   `db:"ward_enabled"`
		NurseStation  string `db:"nurse_station_id"`
		BedClass      string `db:"bed_class"`
		IsolationKind string `db:"isolation_kind"`
		Version       int64  `db:"version"`
	}
	if err := tx.GetContext(ctx, &bed, `SELECT b.ward_id,w.department,b.status,b.allowed_gender,
 w.enabled AS ward_enabled,b.nurse_station_id,b.bed_class,b.isolation_kind,b.version
 FROM beds b JOIN wards w ON w.ward_id=b.ward_id
 WHERE b.bed_id=? FOR UPDATE`, bedID); err != nil {
		return notFound(err)
	}
	if constraint.ExpectedBedVersion > 0 &&
		bed.Version != constraint.ExpectedBedVersion {
		return errno.ErrSessionBusy.WithMsg("bed version conflict")
	}
	if constraint.WardID != "" && bed.WardID != constraint.WardID ||
		constraint.NurseStationID != "" &&
			bed.NurseStation != constraint.NurseStationID {
		return errno.ErrInvalidParam.WithMsg(
			"bed is outside the authorized ward or nurse station",
		)
	}
	if constraint.BedClass != "" && bed.BedClass != constraint.BedClass {
		return errno.ErrInvalidParam.WithMsg("bed class does not match the plan")
	}
	if constraint.IsolationKind != "" &&
		bed.IsolationKind != constraint.IsolationKind {
		return errno.ErrInvalidParam.WithMsg(
			"bed isolation does not match the plan",
		)
	}
	if !bed.WardEnabled || bed.Status != "AVAILABLE" {
		return errno.ErrSessionBusy.WithMsg("bed is unavailable")
	}
	if locked.PreferredWardId != "" && locked.PreferredWardId != bed.WardID {
		return errno.ErrInvalidParam.WithMsg("bed does not belong to the preferred ward")
	}
	var profileRaw []byte
	if err := tx.GetContext(ctx, &profileRaw,
		"SELECT profile_json FROM inpatient_cases WHERE case_no=?", locked.CaseNo); err != nil {
		return notFound(err)
	}
	profile, err := decodeJSON[*mra.CaseProfile](profileRaw)
	if err != nil {
		return err
	}
	if !genderAllowed(bed.AllowedGender, profile) {
		return errno.ErrInvalidParam.WithMsg("bed is not allowed for this patient")
	}
	if _, err := tx.ExecContext(ctx, `UPDATE beds SET status='RESERVED',version=version+1,updated_at_ms=?
 WHERE bed_id=? AND status='AVAILABLE'`, now, bedID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE bed_waitlist_entries
 SET status='ALLOCATED',ended_at_ms=?,active_pre_admission_slot=NULL
 WHERE pre_admission_no=? AND active_pre_admission_slot=1`, now, locked.PreAdmissionNo); err != nil {
		return err
	}
	reservationNo := newID("RES_")
	if _, err := tx.ExecContext(ctx, `INSERT INTO bed_reservations
 (reservation_no,pre_admission_no,patient_id,ward_id,bed_id,status,reserved_at_ms,expires_at_ms,
 ended_at_ms,reason,actor_id,request_id,active_bed_slot,active_pre_admission_slot)
 VALUES(?,?,?,?,?,?,?,?,0,?,?,?,1,1)`,
		reservationNo, locked.PreAdmissionNo, locked.PatientId, bed.WardID, bedID,
		reservationActive, now, expiresAtMS, reason, actorID, requestID); err != nil {
		return duplicateConflict(err, "bed or pre-admission already has an active reservation")
	}
	if _, err := tx.ExecContext(ctx, `UPDATE inpatient_encounters
 SET preferred_ward_id=?,preferred_bed_id=?,department=?,pre_status=?,
 version=version+1,updated_at_ms=?
 WHERE pre_admission_no=?`, bed.WardID, bedID, bed.Department,
		preAdmissionReserved, now, locked.PreAdmissionNo); err != nil {
		return err
	}
	if err := s.lifecycleEvent(ctx, tx, "BED_RESERVATION", reservationNo, "RESERVED",
		map[string]any{"pre_admission_no": locked.PreAdmissionNo, "ward_id": bed.WardID,
			"bed_id": bedID, "expires_at_ms": expiresAtMS, "reason": reason},
		now, now, actorID, requestID); err != nil {
		return err
	}
	return s.audit(ctx, tx, actorID, "BED_RESERVE", "pre_admission", locked.PreAdmissionNo,
		requestID, map[string]any{"bed_id": bedID, "expires_at_ms": expiresAtMS}, now)
}

func (s *Store) CancelPreAdmission(
	ctx context.Context,
	preAdmissionNo string,
	expectedVersion int64,
	reason, actorID, requestID string,
) (*mra.PreAdmissionDTO, error) {
	now := s.now().UnixMilli()
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		if applied, err := s.operationApplied(ctx, tx, requestID, "PRE_ADMISSION_CANCEL", preAdmissionNo); err != nil {
			return err
		} else if applied {
			return nil
		}
		row, err := getPreAdmissionBy(ctx, tx, "p.pre_admission_no=?", preAdmissionNo, true)
		if err != nil {
			return notFound(err)
		}
		if row.Status == preAdmissionCancelled {
			return nil
		}
		if row.Status == preAdmissionAdmitted {
			return errno.ErrInvalidParam.WithMsg("admitted encounter must use correction workflow")
		}
		if row.Version != expectedVersion {
			return errno.ErrSessionBusy.WithMsg("pre-admission version conflict")
		}
		var activeReservation struct {
			ReservationNo string `db:"reservation_no"`
			BedID         string `db:"bed_id"`
		}
		err = tx.GetContext(ctx, &activeReservation, `SELECT reservation_no,bed_id
 FROM bed_reservations WHERE pre_admission_no=? AND active_pre_admission_slot=1 FOR UPDATE`,
			preAdmissionNo)
		if err == nil {
			if _, err := tx.ExecContext(ctx, `UPDATE beds SET status='AVAILABLE',version=version+1,updated_at_ms=?
 WHERE bed_id=? AND status='RESERVED'`, now, activeReservation.BedID); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE bed_reservations
 SET status='CANCELLED',ended_at_ms=?,active_bed_slot=NULL,active_pre_admission_slot=NULL
 WHERE reservation_no=? AND status='ACTIVE'`, now, activeReservation.ReservationNo); err != nil {
				return err
			}
			if err := s.lifecycleEvent(ctx, tx, "BED_RESERVATION", activeReservation.ReservationNo, "RELEASED",
				map[string]any{"reason": reason, "bed_id": activeReservation.BedID},
				now, now, actorID, requestID); err != nil {
				return err
			}
		} else if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE bed_waitlist_entries
 SET status='CANCELLED',ended_at_ms=?,active_pre_admission_slot=NULL
 WHERE pre_admission_no=? AND active_pre_admission_slot=1`, now, preAdmissionNo); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE inpatient_encounters
 SET status='CANCELLED_ADMISSION',pre_status=?,cancellation_reason=?,
 cancelled_at_ms=?,version=version+1,updated_at_ms=?
 WHERE pre_admission_no=? AND version=?`, preAdmissionCancelled, reason, now, now,
			preAdmissionNo, expectedVersion); err != nil {
			return err
		}
		if err := s.lifecycleEvent(ctx, tx, "PRE_ADMISSION", preAdmissionNo, "CANCELLED",
			map[string]any{"reason": reason}, now, now, actorID, requestID); err != nil {
			return err
		}
		return s.audit(ctx, tx, actorID, "PRE_ADMISSION_CANCEL", "pre_admission", preAdmissionNo,
			requestID, map[string]any{"reason": reason, "version": expectedVersion + 1}, now)
	})
	if err != nil {
		return nil, err
	}
	return s.GetPreAdmission(ctx, preAdmissionNo)
}

func (s *Store) AdmitPreAdmission(
	ctx context.Context,
	item *mra.EncounterDTO,
	preAdmissionNo string,
	expectedVersion int64,
	reason, actorID, requestID string,
) (*mra.EncounterDTO, *mra.PreAdmissionDTO, error) {
	now := s.now().UnixMilli()
	var encounterNo string
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		row, err := getPreAdmissionBy(ctx, tx, "p.pre_admission_no=?", preAdmissionNo, true)
		if err != nil {
			return notFound(err)
		}
		if row.Status == preAdmissionAdmitted {
			encounterNo = row.EncounterNo
			return nil
		}
		if row.Version != expectedVersion {
			return errno.ErrSessionBusy.WithMsg("pre-admission version conflict")
		}
		if row.Status != preAdmissionReserved {
			return errno.ErrInvalidParam.WithMsg("pre-admission has no active bed reservation")
		}
		var reservation struct {
			ReservationNo string `db:"reservation_no"`
			BedID         string `db:"bed_id"`
			WardID        string `db:"ward_id"`
			ExpiresAtMs   int64  `db:"expires_at_ms"`
		}
		if err := tx.GetContext(ctx, &reservation, `SELECT reservation_no,bed_id,ward_id,expires_at_ms
 FROM bed_reservations WHERE pre_admission_no=? AND active_pre_admission_slot=1 FOR UPDATE`,
			preAdmissionNo); err != nil {
			return notFound(err)
		}
		if reservation.ExpiresAtMs <= now {
			return errno.ErrSessionBusy.WithMsg("bed reservation has expired")
		}
		if item.BedId == "" {
			item.BedId = reservation.BedID
		}
		if item.BedId != reservation.BedID || item.WardId != reservation.WardID {
			return errno.ErrInvalidParam.WithMsg("admission must use the reserved bed")
		}
		var profileRaw []byte
		if err := tx.GetContext(ctx, &profileRaw,
			"SELECT profile_json FROM inpatient_cases WHERE case_no=? FOR UPDATE", row.CaseNo); err != nil {
			return notFound(err)
		}
		profile, err := decodeJSON[*mra.CaseProfile](profileRaw)
		if err != nil {
			return err
		}
		var bed struct {
			WardID        string `db:"ward_id"`
			Department    string `db:"department"`
			Status        string `db:"status"`
			AllowedGender string `db:"allowed_gender"`
			Demo          bool   `db:"bed_demo"`
			WardEnabled   bool   `db:"ward_enabled"`
		}
		if err := tx.GetContext(ctx, &bed, `SELECT b.ward_id,w.department,b.status,b.allowed_gender,
 b.demo AS bed_demo,w.enabled AS ward_enabled FROM beds b JOIN wards w ON w.ward_id=b.ward_id
 WHERE b.bed_id=? FOR UPDATE`, item.BedId); err != nil {
			return notFound(err)
		}
		if !bed.WardEnabled || bed.Status != "RESERVED" || bed.WardID != item.WardId {
			return errno.ErrSessionBusy.WithMsg("reserved bed is no longer available")
		}
		if !genderAllowed(bed.AllowedGender, profile) {
			return errno.ErrInvalidParam.WithMsg("bed is not allowed for this patient")
		}
		standard, err := currentWardStandardTx(ctx, tx, reservation.WardID, now)
		if err != nil {
			return errno.ErrInvalidParam.WithMsg("ward has no effective service standard")
		}
		supportedLevels, err := decodeJSON[[]string](standard.SupportedCareLevelsRaw)
		if err != nil {
			return err
		}
		if !slices.Contains(supportedLevels, item.NursingLevel) {
			return errno.ErrInvalidParam.WithMsg("ward standard does not support this nursing level")
		}
		var active int
		if err := sqlx.GetContext(ctx, tx, &active, `SELECT COUNT(*) FROM inpatient_encounters
 WHERE patient_id=? AND status IN ('ADMITTED','IN_HOSPITAL')`, row.PatientId); err != nil {
			return err
		}
		if active > 0 {
			return errno.ErrSessionBusy.WithMsg("patient already has an active admission")
		}
		if _, err := tx.ExecContext(ctx, `UPDATE beds SET status='OCCUPIED',version=version+1,updated_at_ms=?
 WHERE bed_id=? AND status='RESERVED'`, now, reservation.BedID); err != nil {
			return err
		}
		admittedAt := item.AdmittedAtMs
		if admittedAt <= 0 {
			admittedAt = now
		}
		var standardID string
		if err := tx.GetContext(ctx, &standardID, `SELECT COALESCE((
 SELECT standard_id FROM ward_standards WHERE ward_id=? AND status='PUBLISHED'
 AND effective_from_ms<=? AND (effective_until_ms=0 OR effective_until_ms>?)
 ORDER BY standard_version DESC LIMIT 1
),'')`, reservation.WardID, now, now); err != nil {
			return err
		}
		encounterNo = item.EncounterNo
		if encounterNo == "" {
			encounterNo = row.PreAdmissionNo
		}
		item.EncounterNo = encounterNo
		_, err = tx.ExecContext(ctx, `UPDATE inpatient_encounters SET
 encounter_no=?,department=?,ward_id=?,bed_id=?,attending_doctor_id=?,responsible_nursing_resource=?,
 nursing_level=?,condition_level=?,chief_complaint=?,admission_diagnosis=?,
 status='IN_HOSPITAL',admitted_at_ms=?,discharged_at_ms=0,recorded_at_ms=?,
 version=version+1,standard_id=?,demo=?,active_bed_slot=1,
 active_case_slot=1,pre_status='ADMITTED',updated_at_ms=?
 WHERE pre_admission_no=? AND version=?`,
			encounterNo, bed.Department, reservation.WardID, reservation.BedID, item.AttendingDoctorId,
			item.ResponsibleNursingResource, item.NursingLevel, item.ConditionLevel,
			item.ChiefComplaint, item.AdmissionDiagnosis, admittedAt, item.RecordedAtMs,
			standardID, item.Demo, now, preAdmissionNo, expectedVersion)
		if err != nil {
			return duplicateConflict(err, "bed or active encounter conflict")
		}
		if err := insertDeadlinesForEncounter(
			ctx, tx, item.EncounterNo, admittedAt, item.RecordedAtMs, now,
		); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO bed_occupancy_history
 (occupancy_id,encounter_no,bed_id,started_at_ms,ended_at_ms,reason,actor_id,request_id)
 VALUES(?,?,?,?,0,?,?,?)`, newID("OCC_"), item.EncounterNo, reservation.BedID,
			admittedAt, reason, actorID, requestID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE bed_reservations
 SET status='CONSUMED',ended_at_ms=?,active_bed_slot=NULL,active_pre_admission_slot=NULL
 WHERE reservation_no=? AND status='ACTIVE'`, now, reservation.ReservationNo); err != nil {
			return err
		}
		if err := s.event(ctx, tx, item.EncounterNo, "ADMISSION",
			map[string]any{"case_no": row.CaseNo, "pre_admission_no": preAdmissionNo,
				"ward_id": reservation.WardID, "bed_id": reservation.BedID, "reason": reason},
			admittedAt, now, actorID, requestID); err != nil {
			return err
		}
		if err := s.lifecycleEvent(ctx, tx, "PRE_ADMISSION", preAdmissionNo, "ADMITTED",
			map[string]any{"encounter_no": item.EncounterNo, "bed_id": reservation.BedID},
			admittedAt, now, actorID, requestID); err != nil {
			return err
		}
		return s.audit(ctx, tx, actorID, "ADMISSION_FROM_PRE_ADMISSION", "pre_admission",
			preAdmissionNo, requestID, map[string]any{"encounter_no": item.EncounterNo}, now)
	})
	if err != nil {
		return nil, nil, err
	}
	if encounterNo != "" {
		encounter, err := s.GetEncounter(ctx, encounterNo)
		if err != nil {
			return nil, nil, err
		}
		preAdmission, err := s.GetPreAdmission(ctx, preAdmissionNo)
		return encounter, preAdmission, err
	}
	encounter, err := s.GetEncounter(ctx, item.EncounterNo)
	if err != nil {
		return nil, nil, err
	}
	preAdmission, err := s.GetPreAdmission(ctx, preAdmissionNo)
	return encounter, preAdmission, err
}

func (s *Store) ListBedWaitlist(
	ctx context.Context, wardID, status string, limit, offset int32,
) ([]*mra.BedWaitlistDTO, error) {
	query := `SELECT waitlist_id,pre_admission_no,patient_id,ward_id,priority,status,
 enqueued_at_ms,expires_at_ms,ended_at_ms FROM bed_waitlist_entries WHERE 1=1`
	args := []any{}
	if wardID != "" {
		query += " AND ward_id=?"
		args = append(args, wardID)
	}
	if status != "" {
		query += " AND status=?"
		args = append(args, status)
	}
	query += ` ORDER BY FIELD(priority,'RESCUE','EMERGENT','URGENT','NORMAL'),enqueued_at_ms,waitlist_id
 LIMIT ? OFFSET ?`
	args = append(args, limit, offset)
	rows := []struct {
		WaitlistId     string `db:"waitlist_id"`
		PreAdmissionNo string `db:"pre_admission_no"`
		PatientId      string `db:"patient_id"`
		WardId         string `db:"ward_id"`
		Priority       string `db:"priority"`
		Status         string `db:"status"`
		EnqueuedAtMs   int64  `db:"enqueued_at_ms"`
		ExpiresAtMs    int64  `db:"expires_at_ms"`
		EndedAtMs      int64  `db:"ended_at_ms"`
	}{}
	if err := sqlx.SelectContext(ctx, s.db, &rows, query, args...); err != nil {
		return nil, err
	}
	out := make([]*mra.BedWaitlistDTO, 0, len(rows))
	for _, row := range rows {
		out = append(out, &mra.BedWaitlistDTO{
			WaitlistId: row.WaitlistId, PreAdmissionNo: row.PreAdmissionNo, PatientId: row.PatientId,
			WardId: row.WardId, Priority: row.Priority, Status: row.Status,
			EnqueuedAtMs: row.EnqueuedAtMs, ExpiresAtMs: row.ExpiresAtMs, EndedAtMs: row.EndedAtMs,
		})
	}
	return out, nil
}

type bedCleaningTaskRow struct {
	TaskId        string `db:"task_id"`
	BedId         string `db:"bed_id"`
	WardId        string `db:"ward_id"`
	EncounterNo   string `db:"encounter_no"`
	Status        string `db:"status"`
	Priority      string `db:"priority"`
	Reason        string `db:"reason"`
	RequestedAtMs int64  `db:"requested_at_ms"`
	DueAtMs       int64  `db:"due_at_ms"`
	StartedBy     string `db:"started_by"`
	StartedAtMs   int64  `db:"started_at_ms"`
	CompletedBy   string `db:"completed_by"`
	CompletedAtMs int64  `db:"completed_at_ms"`
	Version       int64  `db:"version"`
}

func (r bedCleaningTaskRow) dto() *mra.BedCleaningTaskDTO {
	return &mra.BedCleaningTaskDTO{
		TaskId: r.TaskId, BedId: r.BedId, WardId: r.WardId, EncounterNo: r.EncounterNo,
		Status: r.Status, Priority: r.Priority, Reason: r.Reason, RequestedAtMs: r.RequestedAtMs,
		DueAtMs: r.DueAtMs, StartedBy: r.StartedBy, StartedAtMs: r.StartedAtMs,
		CompletedBy: r.CompletedBy, CompletedAtMs: r.CompletedAtMs, Version: r.Version,
	}
}

const cleaningTaskSelect = `SELECT task_id,bed_id,ward_id,encounter_no,status,priority,reason,
 requested_at_ms,due_at_ms,started_by,started_at_ms,completed_by,completed_at_ms,version
 FROM bed_cleaning_tasks`

func createBedCleaningTaskTx(
	ctx context.Context,
	tx *sqlx.Tx,
	bedID, wardID, encounterNo, reason, actorID, requestID string,
	now int64,
	id func(string) string,
) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO bed_cleaning_tasks
 (task_id,bed_id,ward_id,encounter_no,status,priority,reason,requested_at_ms,due_at_ms,
 started_by,started_at_ms,completed_by,completed_at_ms,version,actor_id,request_id,active_bed_slot)
 VALUES(?,?,?,?,?, 'NORMAL',?,?,?, '',0,'',0,1,?,?,1)`,
		id("CLEAN_"), bedID, wardID, encounterNo, "PENDING", reason, now, now+int64(30*time.Minute/time.Millisecond),
		actorID, requestID)
	return duplicateConflict(err, "bed already has an active cleaning task")
}

func (s *Store) ListBedCleaningTasks(
	ctx context.Context, wardID, status string, limit, offset int32,
) ([]*mra.BedCleaningTaskDTO, error) {
	query := cleaningTaskSelect + " WHERE 1=1"
	args := []any{}
	if wardID != "" {
		query += " AND ward_id=?"
		args = append(args, wardID)
	}
	if status != "" {
		query += " AND status=?"
		args = append(args, status)
	}
	query += " ORDER BY due_at_ms,task_id LIMIT ? OFFSET ?"
	args = append(args, limit, offset)
	var rows []bedCleaningTaskRow
	if err := sqlx.SelectContext(ctx, s.db, &rows, query, args...); err != nil {
		return nil, err
	}
	out := make([]*mra.BedCleaningTaskDTO, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.dto())
	}
	return out, nil
}

func (s *Store) GetBedCleaningTask(
	ctx context.Context, taskID string,
) (*mra.BedCleaningTaskDTO, error) {
	var task bedCleaningTaskRow
	if err := sqlx.GetContext(ctx, s.db, &task, cleaningTaskSelect+" WHERE task_id=?", taskID); err != nil {
		return nil, notFound(err)
	}
	return task.dto(), nil
}

func (s *Store) CompleteBedCleaning(
	ctx context.Context,
	taskID string,
	expectedVersion int64,
	reason, actorID, requestID string,
) (*mra.BedCleaningTaskDTO, *mra.BedDTO, error) {
	now := s.now().UnixMilli()
	var bedID string
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		if applied, err := s.operationApplied(ctx, tx, requestID, "BED_CLEANING_COMPLETE", taskID); err != nil {
			return err
		} else if applied {
			return nil
		}
		var task bedCleaningTaskRow
		if err := sqlx.GetContext(ctx, tx, &task, cleaningTaskSelect+" WHERE task_id=? FOR UPDATE", taskID); err != nil {
			return notFound(err)
		}
		bedID = task.BedId
		if task.Status == "COMPLETED" {
			return nil
		}
		if task.Status != "PENDING" && task.Status != "IN_PROGRESS" {
			return errno.ErrInvalidParam.WithMsg("cleaning task is not executable")
		}
		if task.Version != expectedVersion {
			return errno.ErrSessionBusy.WithMsg("cleaning task version conflict")
		}
		var status string
		if err := tx.GetContext(ctx, &status, "SELECT status FROM beds WHERE bed_id=? FOR UPDATE", task.BedId); err != nil {
			return notFound(err)
		}
		if status != "CLEANING" {
			return errno.ErrSessionBusy.WithMsg("bed is not in cleaning status")
		}
		if _, err := tx.ExecContext(ctx, `UPDATE bed_cleaning_tasks
 SET status='COMPLETED',completed_by=?,completed_at_ms=?,version=version+1,active_bed_slot=NULL
 WHERE task_id=? AND version=?`, actorID, now, taskID, expectedVersion); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE beds SET status='AVAILABLE',version=version+1,updated_at_ms=?
 WHERE bed_id=? AND status='CLEANING'`, now, task.BedId); err != nil {
			return err
		}
		if err := s.lifecycleEvent(ctx, tx, "BED_CLEANING", taskID, "COMPLETED",
			map[string]any{"bed_id": task.BedId, "reason": reason}, now, now, actorID, requestID); err != nil {
			return err
		}
		return s.audit(ctx, tx, actorID, "BED_CLEANING_COMPLETE", "bed_cleaning_task", taskID,
			requestID, map[string]any{"bed_id": task.BedId, "reason": reason}, now)
	})
	if err != nil {
		return nil, nil, err
	}
	var task bedCleaningTaskRow
	if err := sqlx.GetContext(ctx, s.db, &task, cleaningTaskSelect+" WHERE task_id=?", taskID); err != nil {
		return nil, nil, notFound(err)
	}
	bedID = task.BedId
	bed, err := s.GetBed(ctx, bedID)
	if err != nil {
		return nil, nil, err
	}
	return task.dto(), bed, nil
}

func (s *Store) ListBedOccupancyHistory(
	ctx context.Context, bedID, encounterNo string, limit, offset int32,
) ([]*mra.BedOccupancyDTO, error) {
	query := `SELECT occupancy_id,encounter_no,bed_id,started_at_ms,ended_at_ms,reason,actor_id,request_id
 FROM bed_occupancy_history WHERE 1=1`
	args := []any{}
	if bedID != "" {
		query += " AND bed_id=?"
		args = append(args, bedID)
	}
	if encounterNo != "" {
		query += " AND encounter_no=?"
		args = append(args, encounterNo)
	}
	query += " ORDER BY started_at_ms DESC,occupancy_id DESC LIMIT ? OFFSET ?"
	args = append(args, limit, offset)
	var rows []struct {
		OccupancyId string `db:"occupancy_id"`
		EncounterNo string `db:"encounter_no"`
		BedId       string `db:"bed_id"`
		StartedAtMs int64  `db:"started_at_ms"`
		EndedAtMs   int64  `db:"ended_at_ms"`
		Reason      string `db:"reason"`
		ActorId     string `db:"actor_id"`
		RequestId   string `db:"request_id"`
	}
	if err := sqlx.SelectContext(ctx, s.db, &rows, query, args...); err != nil {
		return nil, err
	}
	out := make([]*mra.BedOccupancyDTO, 0, len(rows))
	for _, row := range rows {
		out = append(out, &mra.BedOccupancyDTO{
			OccupancyId: row.OccupancyId, EncounterNo: row.EncounterNo, BedId: row.BedId,
			StartedAtMs: row.StartedAtMs, EndedAtMs: row.EndedAtMs, Reason: row.Reason,
			ActorId: row.ActorId, RequestId: row.RequestId,
		})
	}
	return out, nil
}

func (s *Store) ExpireBedReservationsOnce(ctx context.Context) (bool, error) {
	var ids []string
	now := s.now().UnixMilli()
	if err := sqlx.SelectContext(ctx, s.db, &ids, `SELECT reservation_no
 FROM bed_reservations WHERE status='ACTIVE' AND expires_at_ms<=?
 ORDER BY expires_at_ms LIMIT 100`, now); err != nil {
		return false, err
	}
	processed := false
	var firstErr error
	for _, reservationNo := range ids {
		changed, err := s.expireReservation(ctx, reservationNo, now)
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

func (s *Store) expireReservation(ctx context.Context, reservationNo string, now int64) (bool, error) {
	changed := false
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		var preAdmissionNo string
		if err := tx.GetContext(ctx, &preAdmissionNo,
			"SELECT pre_admission_no FROM bed_reservations WHERE reservation_no=?", reservationNo); err != nil {
			return err
		}
		// All reservation state changes lock the pre-admission before its reservation and bed.
		// This avoids lock-order inversion between expiry, admission, cancellation and re-reservation.
		preAdmission, err := getPreAdmissionBy(ctx, tx, "p.pre_admission_no=?", preAdmissionNo, true)
		if err != nil {
			return notFound(err)
		}
		var reservation struct {
			ReservationNo string `db:"reservation_no"`
			PatientId     string `db:"patient_id"`
			WardId        string `db:"ward_id"`
			BedId         string `db:"bed_id"`
			ExpiresAtMs   int64  `db:"expires_at_ms"`
			Status        string `db:"status"`
		}
		if err := tx.GetContext(ctx, &reservation, `SELECT reservation_no,patient_id,ward_id,
 bed_id,expires_at_ms,status FROM bed_reservations WHERE reservation_no=? FOR UPDATE`, reservationNo); err != nil {
			return err
		}
		if reservation.Status != reservationActive || reservation.ExpiresAtMs > now {
			return nil
		}
		if _, err := tx.ExecContext(ctx, `UPDATE beds SET status='AVAILABLE',version=version+1,updated_at_ms=?
 WHERE bed_id=? AND status='RESERVED'`, now, reservation.BedId); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE bed_reservations SET status='EXPIRED',ended_at_ms=?,
 active_bed_slot=NULL,active_pre_admission_slot=NULL WHERE reservation_no=?`, now, reservationNo); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE inpatient_encounters
 SET pre_status=?,preferred_bed_id='',version=version+1,updated_at_ms=?
 WHERE pre_admission_no=? AND pre_status=?`,
			preAdmissionWaiting, now, preAdmissionNo, preAdmissionReserved); err != nil {
			return err
		}
		requestID := "RESERVATION_EXPIRY:" + reservationNo
		if err := insertWaitlistTx(ctx, tx, preAdmissionNo, reservation.PatientId,
			reservation.WardId, preAdmission.Priority, now, "SYSTEM_INPATIENT_EXPIRY", requestID, newID); err != nil {
			return err
		}
		if err := s.lifecycleEvent(ctx, tx, "BED_RESERVATION", reservationNo, "EXPIRED",
			map[string]any{"bed_id": reservation.BedId}, now, now,
			"SYSTEM_INPATIENT_EXPIRY", requestID); err != nil {
			return err
		}
		if err := s.lifecycleEvent(ctx, tx, "PRE_ADMISSION", preAdmissionNo, "RETURNED_TO_WAITLIST",
			map[string]any{"expired_reservation_no": reservationNo}, now, now,
			"SYSTEM_INPATIENT_EXPIRY", requestID); err != nil {
			return err
		}
		changed = true
		return s.audit(ctx, tx, "SYSTEM_INPATIENT_EXPIRY", "BED_RESERVATION_EXPIRE",
			"bed_reservation", reservationNo, requestID, map[string]any{"bed_id": reservation.BedId}, now)
	})
	if duplicate := dbx.IsDuplicate(err); duplicate {
		// A concurrent expiry already released the reservation and enqueued the pre-admission.
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("expire reservation %s: %w", reservationNo, err)
	}
	return changed, nil
}
