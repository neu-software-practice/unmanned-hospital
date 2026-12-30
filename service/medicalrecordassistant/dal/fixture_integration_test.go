//go:build integration

package dal

import (
	"context"
	"errors"

	"github.com/jmoiron/sqlx"
	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/dbx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

func (s *Store) encounterByRequest(
	ctx context.Context, requestID string,
) (*mra.EncounterDTO, error) {
	var row encounterRow
	if err := s.db.GetContext(ctx, &row,
		encounterSelect+" WHERE request_id=?", requestID); err != nil {
		return nil, notFound(err)
	}
	return row.dto(), nil
}

func (s *Store) admitPatientForFixture(
	ctx context.Context,
	item *mra.EncounterDTO,
	actorID, reason, requestID string,
) (*mra.EncounterDTO, error) {
	if existing, err := s.encounterByRequest(ctx, requestID); err == nil {
		return existing, nil
	} else if !errors.Is(err, errno.ErrNotFound) {
		return nil, err
	}
	now := s.now().UnixMilli()
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		caseRow, err := getCaseBy(ctx, tx, "case_no=?", item.CaseNo, true)
		if err != nil {
			return notFound(err)
		}
		caseItem, err := caseRow.dto()
		if err != nil {
			return err
		}
		var bed struct {
			WardId        string `db:"ward_id"`
			Department    string `db:"department"`
			Status        string `db:"status"`
			AllowedGender string `db:"allowed_gender"`
			Demo          bool   `db:"bed_demo"`
			WardEnabled   bool   `db:"ward_enabled"`
		}
		if err := tx.GetContext(ctx, &bed, `SELECT b.ward_id,w.department,b.status,b.allowed_gender,
 b.demo AS bed_demo,w.enabled AS ward_enabled
 FROM beds b JOIN wards w ON w.ward_id=b.ward_id WHERE b.bed_id=? FOR UPDATE`, item.BedId); err != nil {
			return notFound(err)
		}
		if !bed.WardEnabled || bed.WardId != item.WardId {
			return errno.ErrInvalidParam.WithMsg("bed does not belong to an enabled ward")
		}
		if bed.Status != "AVAILABLE" {
			return errno.ErrSessionBusy.WithMsg("bed is unavailable")
		}
		if !genderAllowed(bed.AllowedGender, caseItem.Profile) {
			return errno.ErrInvalidParam.WithMsg("bed is not allowed for this patient")
		}
		if result, err := tx.ExecContext(ctx, `UPDATE beds
 SET status='OCCUPIED',version=version+1,updated_at_ms=? WHERE bed_id=? AND status='AVAILABLE'`,
			now, item.BedId); err != nil {
			return err
		} else if dbx.MustAffectOne(result) != nil {
			return errno.ErrSessionBusy.WithMsg("bed is unavailable")
		}
		var standardID string
		if err := tx.GetContext(ctx, &standardID, `SELECT COALESCE((
 SELECT standard_id FROM ward_standards WHERE ward_id=? AND status='PUBLISHED'
 AND effective_from_ms<=? AND (effective_until_ms=0 OR effective_until_ms>?)
 ORDER BY standard_version DESC LIMIT 1
 ),'')`, item.WardId, now, now); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO inpatient_encounters
 (encounter_no,case_no,patient_id,department,ward_id,bed_id,attending_doctor_id,responsible_nursing_resource,
 nursing_level,condition_level,chief_complaint,admission_diagnosis,status,admitted_at_ms,discharged_at_ms,
 recorded_at_ms,version,standard_id,demo,request_id,active_bed_slot,active_case_slot,created_at_ms,updated_at_ms)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,1,1,?,?)`,
			item.EncounterNo, item.CaseNo, caseItem.PatientId, bed.Department, item.WardId, item.BedId,
			item.AttendingDoctorId, item.ResponsibleNursingResource, item.NursingLevel, item.ConditionLevel,
			item.ChiefComplaint, item.AdmissionDiagnosis, item.Status, item.AdmittedAtMs, item.DischargedAtMs,
			item.RecordedAtMs, 1, standardID, bed.Demo, requestID, now, now)
		if err != nil {
			return duplicateConflict(err, "bed or active encounter conflict")
		}
		if err := insertDeadlinesForEncounter(
			ctx, tx, item.EncounterNo, item.AdmittedAtMs, item.RecordedAtMs, now,
		); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO bed_occupancy_history
 (occupancy_id,encounter_no,bed_id,started_at_ms,ended_at_ms,reason,actor_id,request_id)
 VALUES(?,?,?,?,0,?,?,?)`,
			newID("OCC_"), item.EncounterNo, item.BedId, item.AdmittedAtMs,
			reason, actorID, requestID); err != nil {
			return err
		}
		if err := s.event(
			ctx, tx, item.EncounterNo, "ADMISSION",
			map[string]any{"case_no": item.CaseNo, "ward_id": item.WardId, "bed_id": item.BedId, "reason": reason},
			item.AdmittedAtMs, now, actorID, requestID,
		); err != nil {
			return err
		}
		return s.audit(
			ctx, tx, actorID, "ADMISSION", "encounter", item.EncounterNo, requestID,
			map[string]any{"case_no": item.CaseNo, "bed_id": item.BedId}, now,
		)
	})
	if err != nil {
		if errno.CodeOf(err) == errno.ErrSessionBusy.Code {
			if existing, getErr := s.encounterByRequest(ctx, requestID); getErr == nil {
				return existing, nil
			}
		}
		return nil, err
	}
	return s.GetEncounter(ctx, item.EncounterNo)
}
