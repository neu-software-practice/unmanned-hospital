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

type carePlanRow struct {
	CarePlanId        string `db:"care_plan_id"`
	EncounterNo       string `db:"encounter_no"`
	PatientId         string `db:"patient_id"`
	WardId            string `db:"ward_id"`
	NursingDiagnosis  string `db:"nursing_diagnosis"`
	GoalsJSON         []byte `db:"goals_json"`
	InterventionsJSON []byte `db:"interventions_json"`
	Status            string `db:"status"`
	EffectiveFromMs   int64  `db:"effective_from_ms"`
	EffectiveUntilMs  int64  `db:"effective_until_ms"`
	RowVersion        int64  `db:"row_version"`
	CreatedBy         string `db:"created_by"`
	CreatedAtMs       int64  `db:"created_at_ms"`
	UpdatedAtMs       int64  `db:"updated_at_ms"`
}

func (r carePlanRow) dto() *mra.InpatientCarePlanDTO {
	return &mra.InpatientCarePlanDTO{
		CarePlanId: r.CarePlanId, EncounterNo: r.EncounterNo, PatientId: r.PatientId,
		WardId: r.WardId, NursingDiagnosis: r.NursingDiagnosis,
		GoalsJson: string(r.GoalsJSON), InterventionsJson: string(r.InterventionsJSON),
		Status: r.Status, EffectiveFromMs: r.EffectiveFromMs,
		EffectiveUntilMs: r.EffectiveUntilMs, Version: r.RowVersion,
		CreatedBy: r.CreatedBy, CreatedAtMs: r.CreatedAtMs, UpdatedAtMs: r.UpdatedAtMs,
	}
}

const carePlanSelect = `SELECT care_plan_id,encounter_no,patient_id,ward_id,
 nursing_diagnosis,goals_json,interventions_json,status,effective_from_ms,
 effective_until_ms,row_version,created_by,created_at_ms,updated_at_ms FROM inpatient_care_plans`

func (s *Store) CreateInpatientCarePlan(
	ctx context.Context, item *mra.InpatientCarePlanDTO, actorID, requestID string,
) (*mra.InpatientCarePlanDTO, error) {
	if existing, err := s.carePlanByRequest(ctx, requestID); err == nil {
		return existing, nil
	} else if !errors.Is(err, errno.ErrNotFound) {
		return nil, err
	}
	now := s.now().UnixMilli()
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		encounter, err := getEncounterBy(ctx, tx, "encounter_no=?", item.EncounterNo, false)
		if err != nil {
			return notFound(err)
		}
		if encounter.Status != "ADMITTED" && encounter.Status != "IN_HOSPITAL" {
			return errno.ErrInvalidParam.WithMsg("encounter is not active")
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO inpatient_care_plans
 (care_plan_id,encounter_no,patient_id,ward_id,nursing_diagnosis,goals_json,
 interventions_json,status,effective_from_ms,effective_until_ms,row_version,
 request_id,created_by,created_at_ms,updated_at_ms)
 VALUES(?,?,?,?,?,?,?, 'ACTIVE',?,0,1,?,?,?,?)`,
			item.CarePlanId, encounter.EncounterNo, encounter.PatientId, encounter.WardId,
			item.NursingDiagnosis, []byte(item.GoalsJson), []byte(item.InterventionsJson),
			item.EffectiveFromMs, requestID, actorID, now, now); err != nil {
			return duplicateConflict(err, "care plan request already applied")
		}
		return s.audit(ctx, tx, actorID, "CARE_PLAN_CREATE", "care_plan",
			item.CarePlanId, requestID, map[string]any{
				"encounter_no": item.EncounterNo, "nursing_diagnosis": item.NursingDiagnosis,
			}, now)
	})
	if err != nil {
		return nil, err
	}
	return s.GetInpatientCarePlan(ctx, item.CarePlanId)
}

func (s *Store) carePlanByRequest(
	ctx context.Context, requestID string,
) (*mra.InpatientCarePlanDTO, error) {
	var row carePlanRow
	if err := sqlx.GetContext(ctx, s.db, &row, carePlanSelect+" WHERE request_id=?",
		requestID); err != nil {
		return nil, notFound(err)
	}
	return row.dto(), nil
}

func (s *Store) GetInpatientCarePlan(
	ctx context.Context, carePlanID string,
) (*mra.InpatientCarePlanDTO, error) {
	var row carePlanRow
	if err := sqlx.GetContext(ctx, s.db, &row, carePlanSelect+" WHERE care_plan_id=?",
		carePlanID); err != nil {
		return nil, notFound(err)
	}
	return row.dto(), nil
}

func (s *Store) CompleteInpatientCarePlan(
	ctx context.Context, carePlanID, status string, expectedVersion int64,
	reason, actorID, requestID string,
) (*mra.InpatientCarePlanDTO, error) {
	now := s.now().UnixMilli()
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		if applied, err := s.operationApplied(ctx, tx, requestID,
			"CARE_PLAN_COMPLETE", carePlanID); err != nil {
			return err
		} else if applied {
			return nil
		}
		var row carePlanRow
		if err := sqlx.GetContext(ctx, tx, &row, carePlanSelect+
			" WHERE care_plan_id=? FOR UPDATE", carePlanID); err != nil {
			return notFound(err)
		}
		if row.Status != "ACTIVE" {
			return nil
		}
		if row.RowVersion != expectedVersion {
			return errno.ErrSessionBusy.WithMsg("care plan version conflict")
		}
		if _, err := tx.ExecContext(ctx, `UPDATE inpatient_care_plans SET status=?,
 effective_until_ms=?,row_version=row_version+1,updated_at_ms=? WHERE care_plan_id=?`,
			status, now, now, carePlanID); err != nil {
			return err
		}
		if err := s.lifecycleEvent(ctx, tx, "CARE_PLAN", carePlanID, status,
			map[string]any{"reason": reason}, now, now, actorID, requestID); err != nil {
			return err
		}
		return s.audit(ctx, tx, actorID, "CARE_PLAN_COMPLETE", "care_plan",
			carePlanID, requestID, map[string]any{
				"status": status, "reason": reason, "version": expectedVersion + 1,
			}, now)
	})
	if err != nil {
		return nil, err
	}
	return s.GetInpatientCarePlan(ctx, carePlanID)
}

func (s *Store) ListInpatientCarePlans(
	ctx context.Context, encounterNo string, includeEnded bool, limit, offset int32,
) ([]*mra.InpatientCarePlanDTO, error) {
	query := carePlanSelect + " WHERE encounter_no=?"
	if !includeEnded {
		query += " AND status='ACTIVE'"
	}
	query += " ORDER BY effective_from_ms DESC,care_plan_id DESC LIMIT ? OFFSET ?"
	var rows []carePlanRow
	if err := sqlx.SelectContext(ctx, s.db, &rows, query, encounterNo, limit, offset); err != nil {
		return nil, err
	}
	out := make([]*mra.InpatientCarePlanDTO, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.dto())
	}
	return out, nil
}

type educationRow struct {
	EducationId         string `db:"education_id"`
	EncounterNo         string `db:"encounter_no"`
	PatientId           string `db:"patient_id"`
	WardId              string `db:"ward_id"`
	Topic               string `db:"topic"`
	ContentJSON         []byte `db:"content_json"`
	DeliveredBy         string `db:"delivered_by"`
	DeliveredAtMs       int64  `db:"delivered_at_ms"`
	UnderstandingLevel  string `db:"understanding_level"`
	PatientResponseJSON []byte `db:"patient_response_json"`
	NextReviewAtMs      int64  `db:"next_review_at_ms"`
	CreatedAtMs         int64  `db:"created_at_ms"`
}

func (r educationRow) dto() *mra.InpatientEducationDTO {
	return &mra.InpatientEducationDTO{
		EducationId: r.EducationId, EncounterNo: r.EncounterNo, PatientId: r.PatientId,
		WardId: r.WardId, Topic: r.Topic, ContentJson: string(r.ContentJSON),
		DeliveredBy: r.DeliveredBy, DeliveredAtMs: r.DeliveredAtMs,
		UnderstandingLevel:  r.UnderstandingLevel,
		PatientResponseJson: string(r.PatientResponseJSON),
		NextReviewAtMs:      r.NextReviewAtMs, CreatedAtMs: r.CreatedAtMs,
	}
}

const educationSelect = `SELECT education_id,encounter_no,patient_id,ward_id,topic,
 content_json,delivered_by,delivered_at_ms,understanding_level,patient_response_json,
 next_review_at_ms,created_at_ms FROM inpatient_patient_education`

func (s *Store) RecordInpatientEducation(
	ctx context.Context, item *mra.InpatientEducationDTO, actorID, requestID string,
) (*mra.InpatientEducationDTO, error) {
	var existingID string
	if err := s.db.GetContext(ctx, &existingID,
		"SELECT education_id FROM inpatient_patient_education WHERE request_id=?", requestID); err == nil {
		var row educationRow
		if err := sqlx.GetContext(ctx, s.db, &row, educationSelect+
			" WHERE education_id=?", existingID); err != nil {
			return nil, err
		}
		return row.dto(), nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	now := s.now().UnixMilli()
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		encounter, err := getEncounterBy(ctx, tx, "encounter_no=?", item.EncounterNo, false)
		if err != nil {
			return notFound(err)
		}
		if encounter.Status != "ADMITTED" && encounter.Status != "IN_HOSPITAL" {
			return errno.ErrInvalidParam.WithMsg("encounter is not active")
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO inpatient_patient_education
 (education_id,encounter_no,patient_id,ward_id,topic,content_json,delivered_by,
 delivered_at_ms,understanding_level,patient_response_json,next_review_at_ms,
 request_id,created_at_ms)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			item.EducationId, encounter.EncounterNo, encounter.PatientId, encounter.WardId,
			item.Topic, []byte(item.ContentJson), actorID, item.DeliveredAtMs,
			item.UnderstandingLevel, []byte(item.PatientResponseJson),
			item.NextReviewAtMs, requestID, now); err != nil {
			return duplicateConflict(err, "education request already applied")
		}
		if item.UnderstandingLevel == "NOT_UNDERSTOOD" ||
			item.UnderstandingLevel == "PARTIAL" {
			taskID := "NTASK_EDU_" + shortHash(requestID)
			_, err := tx.ExecContext(ctx, `INSERT INTO nursing_tasks
 (task_id,encounter_no,patient_id,ward_id,nurse_station_id,task_type,title,requirements,
 priority,planned_at_ms,due_at_ms,assigned_staff_id,status,result_json,abnormal,
 double_check_required,primary_staff_id,checker_staff_id,started_at_ms,completed_at_ms,
 row_version,demo,request_id,created_by,created_at_ms,updated_at_ms)
 SELECT ?,e.encounter_no,e.patient_id,e.ward_id,COALESCE(b.nurse_station_id,''),
 'HEALTH_EDUCATION_REPEAT',?,?, 'NORMAL',?,?, '', 'PENDING',JSON_OBJECT(),0,0,'','',
 0,0,1,0,?,?,?,?
 FROM inpatient_encounters e LEFT JOIN beds b ON b.bed_id=e.bed_id WHERE e.encounter_no=?`,
				taskID, "重复健康教育: "+item.Topic, item.Topic, now,
				item.NextReviewAtMs, "EDUCATION_REPEAT:"+shortHash(requestID),
				actorID, now, now, encounter.EncounterNo)
			if err != nil && !dbx.IsDuplicate(err) {
				return err
			}
		}
		return s.audit(ctx, tx, actorID, "PATIENT_EDUCATION_RECORD", "education",
			item.EducationId, requestID, map[string]any{
				"encounter_no": item.EncounterNo, "topic": item.Topic,
				"understanding_level": item.UnderstandingLevel,
			}, now)
	})
	if err != nil {
		return nil, err
	}
	var row educationRow
	if err := sqlx.GetContext(ctx, s.db, &row, educationSelect+" WHERE education_id=?",
		item.EducationId); err != nil {
		return nil, notFound(err)
	}
	return row.dto(), nil
}

func (s *Store) ListInpatientEducation(
	ctx context.Context, encounterNo string, limit, offset int32,
) ([]*mra.InpatientEducationDTO, error) {
	var rows []educationRow
	if err := sqlx.SelectContext(ctx, s.db, &rows, educationSelect+
		" WHERE encounter_no=? ORDER BY delivered_at_ms DESC,education_id DESC LIMIT ? OFFSET ?",
		encounterNo, limit, offset); err != nil {
		return nil, err
	}
	out := make([]*mra.InpatientEducationDTO, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.dto())
	}
	return out, nil
}
