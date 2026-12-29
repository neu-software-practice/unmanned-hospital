package dal

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"

	"github.com/jmoiron/sqlx"
	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/dbx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type encounterRow struct {
	EncounterNo                string `db:"encounter_no"`
	CaseNo                     string `db:"case_no"`
	PatientId                  string `db:"patient_id"`
	Department                 string `db:"department"`
	WardId                     string `db:"ward_id"`
	BedId                      string `db:"bed_id"`
	AttendingDoctorId          string `db:"attending_doctor_id"`
	ResponsibleNursingResource string `db:"responsible_nursing_resource"`
	NursingLevel               string `db:"nursing_level"`
	ConditionLevel             string `db:"condition_level"`
	ChiefComplaint             string `db:"chief_complaint"`
	AdmissionDiagnosis         string `db:"admission_diagnosis"`
	Status                     string `db:"status"`
	AdmittedAtMs               int64  `db:"admitted_at_ms"`
	DischargedAtMs             int64  `db:"discharged_at_ms"`
	RecordedAtMs               int64  `db:"recorded_at_ms"`
	Version                    int64  `db:"version"`
	StandardId                 string `db:"standard_id"`
	Demo                       bool   `db:"demo"`
	UpdatedAtMs                int64  `db:"updated_at_ms"`
}

func (r encounterRow) dto() *mra.EncounterDTO {
	return &mra.EncounterDTO{
		EncounterNo:                r.EncounterNo,
		CaseNo:                     r.CaseNo,
		PatientId:                  r.PatientId,
		Department:                 r.Department,
		WardId:                     r.WardId,
		BedId:                      r.BedId,
		AttendingDoctorId:          r.AttendingDoctorId,
		ResponsibleNursingResource: r.ResponsibleNursingResource,
		NursingLevel:               r.NursingLevel,
		ConditionLevel:             r.ConditionLevel,
		ChiefComplaint:             r.ChiefComplaint,
		AdmissionDiagnosis:         r.AdmissionDiagnosis,
		Status:                     r.Status,
		AdmittedAtMs:               r.AdmittedAtMs,
		DischargedAtMs:             r.DischargedAtMs,
		RecordedAtMs:               r.RecordedAtMs,
		Version:                    r.Version,
		StandardId:                 r.StandardId,
		Demo:                       r.Demo,
		UpdatedAtMs:                r.UpdatedAtMs,
	}
}

const encounterSelect = `SELECT encounter_no,case_no,patient_id,department,ward_id,bed_id,
 attending_doctor_id,responsible_nursing_resource,nursing_level,condition_level,chief_complaint,
 admission_diagnosis,status,admitted_at_ms,discharged_at_ms,recorded_at_ms,version,standard_id,demo,updated_at_ms
 FROM inpatient_encounters`

func getEncounterBy(
	ctx context.Context, q sqlx.QueryerContext, where string, arg any, lock bool,
) (*encounterRow, error) {
	query := encounterSelect + " WHERE " + where
	if lock {
		query += " FOR UPDATE"
	}
	var row encounterRow
	if err := sqlx.GetContext(ctx, q, &row, query, arg); err != nil {
		return nil, err
	}
	return &row, nil
}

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

func (s *Store) AdmitPatient(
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

func genderAllowed(allowed string, profile *mra.CaseProfile) bool {
	if allowed == "" || allowed == "ANY" || profile == nil {
		return true
	}
	return strings.EqualFold(allowed, profile.Gender)
}

func (s *Store) GetEncounter(
	ctx context.Context, encounterNo string,
) (*mra.EncounterDTO, error) {
	row, err := getEncounterBy(ctx, s.db, "encounter_no=?", encounterNo, false)
	if err != nil {
		preAdmission, preErr := getPreAdmissionBy(
			ctx, s.db, "p.pre_admission_no=?", encounterNo, false,
		)
		if preErr == nil {
			if encounter, ok := preAdmissionEncounterDTO(preAdmission); ok {
				return encounter, nil
			}
		}
		return nil, notFound(err)
	}
	return row.dto(), nil
}

func (s *Store) ListEncounters(
	ctx context.Context, caseNo, wardID, status string, limit, offset int32,
) ([]*mra.EncounterDTO, error) {
	includePreAdmissions := status == "" || status == "PRE_ADMISSION"
	fetchLimit := limit + offset
	if fetchLimit <= 0 {
		fetchLimit = 20
	}
	query := encounterSelect + " WHERE 1=1"
	args := []any{}
	if caseNo != "" {
		query += " AND case_no=?"
		args = append(args, caseNo)
	}
	if wardID != "" {
		query += " AND ward_id=?"
		args = append(args, wardID)
	}
	if status != "" && status != "PRE_ADMISSION" {
		query += " AND status=?"
		args = append(args, status)
	}
	out := make([]*mra.EncounterDTO, 0, fetchLimit)
	if status != "PRE_ADMISSION" {
		query += " ORDER BY admitted_at_ms DESC,encounter_no DESC"
		if includePreAdmissions {
			query += " LIMIT ?"
			args = append(args, fetchLimit)
		} else {
			query += " LIMIT ? OFFSET ?"
			args = append(args, limit, offset)
		}
		var rows []encounterRow
		if err := sqlx.SelectContext(ctx, s.db, &rows, query, args...); err != nil {
			return nil, err
		}
		for _, row := range rows {
			out = append(out, row.dto())
		}
	}
	if includePreAdmissions {
		preAdmissions, err := s.listPreAdmissionEncounterDTOs(
			ctx, caseNo, wardID, fetchLimit,
		)
		if err != nil {
			return nil, err
		}
		out = append(out, preAdmissions...)
		if len(preAdmissions) > 0 {
			sort.SliceStable(out, func(i, j int) bool {
				if out[i].UpdatedAtMs == out[j].UpdatedAtMs {
					return out[i].EncounterNo > out[j].EncounterNo
				}
				return out[i].UpdatedAtMs > out[j].UpdatedAtMs
			})
		}
		start := int(offset)
		if start >= len(out) {
			return []*mra.EncounterDTO{}, nil
		}
		end := start + int(limit)
		if end > len(out) {
			end = len(out)
		}
		out = out[start:end]
	}
	return out, nil
}

func (s *Store) listPreAdmissionEncounterDTOs(
	ctx context.Context, caseNo, wardID string, limit int32,
) ([]*mra.EncounterDTO, error) {
	query := preAdmissionSelect + ` WHERE p.encounter_no=''
 AND p.status IN (?,?,?)`
	args := []any{
		preAdmissionPending, preAdmissionWaiting, preAdmissionReserved,
	}
	if caseNo != "" {
		query += " AND p.case_no=?"
		args = append(args, caseNo)
	}
	if wardID != "" {
		query += " AND p.preferred_ward_id=?"
		args = append(args, wardID)
	}
	query += " ORDER BY p.updated_at_ms DESC,p.pre_admission_no DESC LIMIT ?"
	args = append(args, limit)
	var rows []preAdmissionRow
	if err := sqlx.SelectContext(ctx, s.db, &rows, query, args...); err != nil {
		return nil, err
	}
	out := make([]*mra.EncounterDTO, 0, len(rows))
	for index := range rows {
		if encounter, ok := preAdmissionEncounterDTO(&rows[index]); ok {
			out = append(out, encounter)
		}
	}
	return out, nil
}

func preAdmissionEncounterDTO(row *preAdmissionRow) (*mra.EncounterDTO, bool) {
	if row == nil || row.EncounterNo != "" {
		return nil, false
	}
	switch row.Status {
	case preAdmissionPending, preAdmissionWaiting, preAdmissionReserved:
	default:
		return nil, false
	}
	bedID := row.ReservedBedId
	if bedID == "" {
		bedID = row.PreferredBedId
	}
	return &mra.EncounterDTO{
		EncounterNo:                row.PreAdmissionNo,
		CaseNo:                     row.CaseNo,
		PatientId:                  row.PatientId,
		Department:                 row.Department,
		WardId:                     row.PreferredWardId,
		BedId:                      bedID,
		ResponsibleNursingResource: row.Attention,
		ChiefComplaint:             row.AdmissionReason,
		AdmissionDiagnosis:         row.PreliminaryDiagnosis,
		Status:                     "PRE_ADMISSION",
		Version:                    row.Version,
		Demo:                       row.Demo,
		RecordedAtMs:               row.CreatedAtMs,
		UpdatedAtMs:                row.UpdatedAtMs,
	}, true
}

func (s *Store) UpdateEncounter(
	ctx context.Context,
	encounterNo string,
	expectedVersion int64,
	responsibleNursingResource, nursingLevel, conditionLevel, chiefComplaint, admissionDiagnosis,
	actorID, reason, requestID string,
) (*mra.EncounterDTO, error) {
	now := s.now().UnixMilli()
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		if applied, err := s.operationApplied(ctx, tx, requestID, "ENCOUNTER_UPDATE", encounterNo); err != nil {
			return err
		} else if applied {
			return nil
		}
		row, err := getEncounterBy(ctx, tx, "encounter_no=?", encounterNo, true)
		if err != nil {
			return notFound(err)
		}
		if row.Version != expectedVersion {
			return errno.ErrSessionBusy.WithMsg("encounter version conflict")
		}
		if row.Status == "DISCHARGED" || row.Status == "ARCHIVED" {
			return errno.ErrInvalidParam.WithMsg("encounter is closed")
		}
		if nursingLevel != "" && nursingLevel != row.NursingLevel {
			return errno.ErrInvalidParam.WithMsg("nursing level must use the versioned nursing-level workflow")
		}
		if _, err := tx.ExecContext(ctx, `UPDATE inpatient_encounters SET
 responsible_nursing_resource=?,nursing_level=?,condition_level=?,chief_complaint=?,admission_diagnosis=?,
 version=?,updated_at_ms=? WHERE encounter_no=? AND version=?`,
			responsibleNursingResource, nursingLevel, conditionLevel, chiefComplaint, admissionDiagnosis,
			expectedVersion+1, now, encounterNo, expectedVersion); err != nil {
			return err
		}
		if err := s.event(
			ctx, tx, encounterNo, "ENCOUNTER_UPDATE",
			map[string]any{"reason": reason, "version": expectedVersion + 1},
			now, now, actorID, requestID,
		); err != nil {
			return err
		}
		return s.audit(
			ctx, tx, actorID, "ENCOUNTER_UPDATE", "encounter", encounterNo, requestID,
			map[string]any{"version": expectedVersion + 1}, now,
		)
	})
	if err != nil {
		return nil, err
	}
	return s.GetEncounter(ctx, encounterNo)
}

type bedTransferConstraint struct {
	ExpectedBedVersion int64
	WardID             string
	NurseStationID     string
	BedClass           string
	IsolationKind      string
}

func (s *Store) TransferBed(
	ctx context.Context,
	encounterNo, bedID, reason string,
	expectedVersion int64,
	actorID, requestID string,
) (*mra.EncounterDTO, error) {
	return s.transferBedWithConstraint(
		ctx, encounterNo, bedID, reason, expectedVersion,
		actorID, requestID, bedTransferConstraint{},
	)
}

func (s *Store) TransferAgentBed(
	ctx context.Context,
	encounterNo, bedID, reason string,
	expectedVersion, expectedBedVersion int64,
	wardID, nurseStationID, bedClass, isolationKind,
	actorID, requestID string,
) (*mra.EncounterDTO, error) {
	return s.transferBedWithConstraint(
		ctx, encounterNo, bedID, reason, expectedVersion,
		actorID, requestID, bedTransferConstraint{
			ExpectedBedVersion: expectedBedVersion,
			WardID:             wardID, NurseStationID: nurseStationID,
			BedClass: bedClass, IsolationKind: isolationKind,
		},
	)
}

func (s *Store) transferBedWithConstraint(
	ctx context.Context,
	encounterNo, bedID, reason string,
	expectedVersion int64,
	actorID, requestID string,
	constraint bedTransferConstraint,
) (*mra.EncounterDTO, error) {
	now := s.now().UnixMilli()
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		if applied, err := s.operationApplied(ctx, tx, requestID, "BED_TRANSFER", encounterNo); err != nil {
			return err
		} else if applied {
			return nil
		}
		row, err := getEncounterBy(ctx, tx, "encounter_no=?", encounterNo, true)
		if err != nil {
			return notFound(err)
		}
		if row.Version != expectedVersion {
			return errno.ErrSessionBusy.WithMsg("encounter version conflict")
		}
		if row.Status != "ADMITTED" && row.Status != "IN_HOSPITAL" {
			return errno.ErrInvalidParam.WithMsg("encounter is not active")
		}
		if row.BedId == bedID {
			return errno.ErrInvalidParam.WithMsg("patient already occupies this bed")
		}
		var profileRaw []byte
		if err := tx.GetContext(ctx, &profileRaw,
			"SELECT profile_json FROM inpatient_cases WHERE case_no=?", row.CaseNo); err != nil {
			return notFound(err)
		}
		profile, err := decodeJSON[*mra.CaseProfile](profileRaw)
		if err != nil {
			return err
		}
		var bed struct {
			WardId        string `db:"ward_id"`
			Department    string `db:"department"`
			Status        string `db:"status"`
			AllowedGender string `db:"allowed_gender"`
			IsolationKind string `db:"isolation_kind"`
			NurseStation  string `db:"nurse_station_id"`
			BedClass      string `db:"bed_class"`
			Version       int64  `db:"version"`
			WardEnabled   bool   `db:"ward_enabled"`
		}
		if err := tx.GetContext(ctx, &bed, `SELECT b.ward_id,w.department,b.status,b.allowed_gender,
 b.isolation_kind,b.nurse_station_id,b.bed_class,b.version,
 w.enabled AS ward_enabled FROM beds b JOIN wards w ON w.ward_id=b.ward_id
 WHERE b.bed_id=? FOR UPDATE`, bedID); err != nil {
			return notFound(err)
		}
		if constraint.ExpectedBedVersion > 0 &&
			bed.Version != constraint.ExpectedBedVersion {
			return errno.ErrSessionBusy.WithMsg("bed version conflict")
		}
		if constraint.WardID != "" && bed.WardId != constraint.WardID ||
			constraint.NurseStationID != "" &&
				bed.NurseStation != constraint.NurseStationID {
			return errno.ErrInvalidParam.WithMsg(
				"target bed is outside the authorized ward or nurse station",
			)
		}
		if constraint.BedClass != "" && bed.BedClass != constraint.BedClass {
			return errno.ErrInvalidParam.WithMsg("target bed class does not match")
		}
		if constraint.IsolationKind != "" &&
			bed.IsolationKind != constraint.IsolationKind {
			return errno.ErrInvalidParam.WithMsg(
				"target bed isolation does not match",
			)
		}
		if !bed.WardEnabled || bed.Status != "AVAILABLE" {
			return errno.ErrSessionBusy.WithMsg("bed is unavailable")
		}
		if !genderAllowed(bed.AllowedGender, profile) {
			return errno.ErrInvalidParam.WithMsg("bed is not allowed for this patient")
		}
		if err := isolationBedCompatibleTx(ctx, tx, encounterNo, bed.IsolationKind); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE beds SET status='CLEANING',version=version+1,updated_at_ms=?
 WHERE bed_id=?`, now, row.BedId); err != nil {
			return err
		}
		if err := createBedCleaningTaskTx(ctx, tx, row.BedId, row.WardId, encounterNo,
			reason, actorID, requestID, now, newID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE bed_occupancy_history SET ended_at_ms=?
 WHERE encounter_no=? AND bed_id=? AND ended_at_ms=0`, now, encounterNo, row.BedId); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE beds SET status='OCCUPIED',version=version+1,updated_at_ms=?
 WHERE bed_id=? AND status='AVAILABLE'`, now, bedID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO bed_occupancy_history
 (occupancy_id,encounter_no,bed_id,started_at_ms,ended_at_ms,reason,actor_id,request_id)
 VALUES(?,?,?,?,0,?,?,?)`, newID("OCC_"), encounterNo, bedID, now, reason, actorID, requestID); err != nil {
			return err
		}
		var standardID string
		if err := tx.GetContext(ctx, &standardID, `SELECT COALESCE((
 SELECT standard_id FROM ward_standards WHERE ward_id=? AND status='PUBLISHED'
 AND effective_from_ms<=? AND (effective_until_ms=0 OR effective_until_ms>?)
 ORDER BY standard_version DESC LIMIT 1
),'')`, bed.WardId, now, now); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE inpatient_encounters SET
 ward_id=?,bed_id=?,department=?,standard_id=?,version=?,updated_at_ms=?
 WHERE encounter_no=? AND version=?`,
			bed.WardId, bedID, bed.Department, standardID, expectedVersion+1,
			now, encounterNo, expectedVersion); err != nil {
			return err
		}
		if err := s.event(
			ctx, tx, encounterNo, "BED_TRANSFER",
			map[string]any{"from_bed_id": row.BedId, "to_bed_id": bedID, "reason": reason},
			now, now, actorID, requestID,
		); err != nil {
			return duplicateConflict(err, "transfer request already applied")
		}
		return s.audit(
			ctx, tx, actorID, "BED_TRANSFER", "encounter", encounterNo, requestID,
			map[string]any{"from_bed_id": row.BedId, "to_bed_id": bedID}, now,
		)
	})
	if err != nil {
		return nil, err
	}
	return s.GetEncounter(ctx, encounterNo)
}

func isolationBedCompatibleTx(
	ctx context.Context, tx *sqlx.Tx, encounterNo, bedIsolationKind string,
) error {
	var rows []struct {
		DataJSON []byte `db:"data_json"`
	}
	if err := sqlx.SelectContext(ctx, tx, &rows, `SELECT data_json FROM inpatient_records
 WHERE encounter_no=? AND resource_type='ISOLATION'
 AND status NOT IN ('CLOSED','CANCELLED') FOR UPDATE`, encounterNo); err != nil {
		return err
	}
	for _, row := range rows {
		data := map[string]any{}
		if err := json.Unmarshal(row.DataJSON, &data); err != nil {
			return err
		}
		required := strings.ToUpper(strings.TrimSpace(stringValue(data["bed_isolation_kind"])))
		if required == "" {
			required = strings.ToUpper(strings.TrimSpace(stringValue(data["isolation_type"])))
		}
		if required == "" {
			required = "ISOLATION"
		}
		target := strings.ToUpper(strings.TrimSpace(bedIsolationKind))
		if target == "" || target != required && required != "ISOLATION" {
			return errno.ErrInvalidParam.WithMsg(
				"target bed does not support active isolation requirement",
			)
		}
	}
	return nil
}

func stringValue(value any) string {
	text, _ := value.(string)
	return text
}

func (s *Store) DischargeEncounter(
	ctx context.Context,
	encounterNo, reason string,
	effectiveDischargedAtMS, expectedVersion int64,
	actorID, requestID string,
) (*mra.EncounterDTO, error) {
	now := s.now().UnixMilli()
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		if applied, err := s.operationApplied(ctx, tx, requestID, "DISCHARGE", encounterNo); err != nil {
			return err
		} else if applied {
			return nil
		}
		row, err := getEncounterBy(ctx, tx, "encounter_no=?", encounterNo, true)
		if err != nil {
			return notFound(err)
		}
		if row.Status == "DISCHARGED" {
			return nil
		}
		if row.Version != expectedVersion {
			return errno.ErrSessionBusy.WithMsg("encounter version conflict")
		}
		if row.Status != "ADMITTED" && row.Status != "IN_HOSPITAL" {
			return errno.ErrInvalidParam.WithMsg("encounter cannot be discharged")
		}
		if _, err := tx.ExecContext(ctx, `UPDATE inpatient_encounters SET
 status='DISCHARGED',discharged_at_ms=?,version=?,active_bed_slot=NULL,active_case_slot=NULL,updated_at_ms=?
 WHERE encounter_no=? AND version=?`,
			effectiveDischargedAtMS, expectedVersion+1, now, encounterNo, expectedVersion); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx,
			"UPDATE beds SET status='CLEANING',version=version+1,updated_at_ms=? WHERE bed_id=?",
			now, row.BedId); err != nil {
			return err
		}
		if err := createBedCleaningTaskTx(ctx, tx, row.BedId, row.WardId, encounterNo,
			reason, actorID, requestID, now, newID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE bed_occupancy_history SET ended_at_ms=?
 WHERE encounter_no=? AND bed_id=? AND ended_at_ms=0`, now, encounterNo, row.BedId); err != nil {
			return err
		}
		if err := s.event(
			ctx, tx, encounterNo, "DISCHARGE",
			map[string]any{"reason": reason, "effective_discharged_at_ms": effectiveDischargedAtMS},
			effectiveDischargedAtMS, now, actorID, requestID,
		); err != nil {
			return err
		}
		return s.audit(
			ctx, tx, actorID, "DISCHARGE", "encounter", encounterNo, requestID,
			map[string]any{"reason": reason, "version": expectedVersion + 1}, now,
		)
	})
	if err != nil {
		return nil, err
	}
	return s.GetEncounter(ctx, encounterNo)
}

type eventRow struct {
	EventId       string `db:"event_id"`
	EncounterNo   string `db:"encounter_no"`
	EventType     string `db:"event_type"`
	PayloadJSON   []byte `db:"payload_json"`
	EffectiveAtMs int64  `db:"effective_at_ms"`
	RecordedAtMs  int64  `db:"recorded_at_ms"`
	ActorId       string `db:"actor_id"`
	RequestId     string `db:"request_id"`
}

func (r eventRow) dto() *mra.EncounterEventDTO {
	return &mra.EncounterEventDTO{
		EventId:       r.EventId,
		EncounterNo:   r.EncounterNo,
		EventType:     r.EventType,
		PayloadJson:   string(r.PayloadJSON),
		EffectiveAtMs: r.EffectiveAtMs,
		RecordedAtMs:  r.RecordedAtMs,
		ActorId:       r.ActorId,
		RequestId:     r.RequestId,
	}
}

func (s *Store) ListEncounterEvents(
	ctx context.Context, encounterNo, eventType string, limit, offset int32,
) ([]*mra.EncounterEventDTO, error) {
	query := `SELECT event_id,encounter_no,event_type,payload_json,effective_at_ms,recorded_at_ms,actor_id,request_id
 FROM encounter_events WHERE encounter_no=?`
	args := []any{encounterNo}
	if eventType != "" {
		query += " AND event_type=?"
		args = append(args, eventType)
	}
	query += " ORDER BY effective_at_ms DESC,recorded_at_ms DESC,event_id DESC LIMIT ? OFFSET ?"
	args = append(args, limit, offset)
	var rows []eventRow
	if err := sqlx.SelectContext(ctx, s.db, &rows, query, args...); err != nil {
		return nil, err
	}
	out := make([]*mra.EncounterEventDTO, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.dto())
	}
	return out, nil
}
