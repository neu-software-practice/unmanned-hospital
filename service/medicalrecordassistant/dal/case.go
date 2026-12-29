package dal

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"

	"github.com/jmoiron/sqlx"
	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/dbx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/pkg/idgen"
)

type caseRow struct {
	CaseNo          string `db:"case_no"`
	PatientId       string `db:"patient_id"`
	ProfileJSON     []byte `db:"profile_json"`
	FieldStatesJSON []byte `db:"field_states_json"`
	Version         int64  `db:"version"`
	Demo            bool   `db:"demo"`
	CreatedAtMs     int64  `db:"created_at_ms"`
	UpdatedAtMs     int64  `db:"updated_at_ms"`
	RevisionsJSON   []byte `db:"revisions_json"`
}

func (r caseRow) dto() (*mra.InpatientCaseDTO, error) {
	profile, err := decodeJSON[*mra.CaseProfile](r.ProfileJSON)
	if err != nil {
		return nil, err
	}
	states, err := decodeJSON[map[string]string](r.FieldStatesJSON)
	if err != nil {
		return nil, err
	}
	if profile == nil {
		profile = &mra.CaseProfile{PatientId: r.PatientId}
	}
	if states == nil {
		states = map[string]string{}
	}
	return &mra.InpatientCaseDTO{
		CaseNo:      r.CaseNo,
		PatientId:   r.PatientId,
		Profile:     profile,
		FieldStates: states,
		Version:     r.Version,
		Demo:        r.Demo,
		CreatedAtMs: r.CreatedAtMs,
		UpdatedAtMs: r.UpdatedAtMs,
	}, nil
}

const caseSelect = `SELECT case_no,patient_id,profile_json,field_states_json,version,demo,created_at_ms,updated_at_ms,
 revisions_json
 FROM inpatient_cases`

func getCaseBy(ctx context.Context, q sqlx.QueryerContext, where string, arg any, lock bool) (*caseRow, error) {
	var row caseRow
	query := caseSelect + " WHERE " + where
	if lock {
		query += " FOR UPDATE"
	}
	if err := sqlx.GetContext(ctx, q, &row, query, arg); err != nil {
		return nil, err
	}
	return &row, nil
}

func insertRevision(
	ctx context.Context,
	tx *sqlx.Tx,
	caseNo string,
	version int64,
	sourceType, actorID, reason string,
	changedFields []string,
	before, after *mra.CaseProfile,
	requestID string,
	atMS int64,
) error {
	newJSON, err := jsonValue(after)
	if err != nil {
		return err
	}
	oldJSON, err := jsonValue(before)
	if err != nil {
		return err
	}
	var raw []byte
	if err := tx.GetContext(ctx, &raw, `SELECT revisions_json FROM inpatient_cases
 WHERE case_no=? FOR UPDATE`, caseNo); err != nil {
		return err
	}
	revisions, err := decodeCaseRevisionRecords(raw)
	if err != nil {
		return err
	}
	changedFieldsJSON, err := jsonValue(changedFields)
	if err != nil {
		return err
	}
	revisions = append(revisions, caseRevisionRecord{
		RevisionId:       "REV_" + strings.TrimPrefix(idgen.NewAuditID(), "AUD_"),
		Version:          version,
		SourceType:       sourceType,
		ActorId:          actorID,
		Reason:           reason,
		ChangedFieldsRaw: string(changedFieldsJSON),
		BeforeJSON:       string(oldJSON),
		AfterJSON:        string(newJSON),
		RequestId:        requestID,
		CreatedAtMs:      atMS,
	})
	raw, err = jsonValue(revisions)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE inpatient_cases SET revisions_json=?
 WHERE case_no=?`, raw, caseNo)
	return err
}

func (s *Store) CreateCase(
	ctx context.Context,
	item *mra.InpatientCaseDTO,
	actorID, reason, requestID string,
) (*mra.InpatientCaseDTO, error) {
	if existing, err := s.GetCaseByPatient(ctx, item.PatientId); err == nil {
		return existing, nil
	} else if !errors.Is(err, errno.ErrNotFound) {
		return nil, err
	}
	profileJSON, err := jsonValue(item.Profile)
	if err != nil {
		return nil, err
	}
	statesJSON, err := jsonValue(item.FieldStates)
	if err != nil {
		return nil, err
	}
	fields := make([]string, 0, len(item.FieldStates))
	for field := range item.FieldStates {
		fields = append(fields, field)
	}
	slices.Sort(fields)
	err = dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO inpatient_cases
 (case_no,patient_id,owner_doctor_id,profile_json,field_states_json,version,demo,created_at_ms,updated_at_ms)
 VALUES(?,?,?,?,?,?,?,?,?)`,
			item.CaseNo, item.PatientId, actorID, profileJSON, statesJSON, item.Version, item.Demo,
			item.CreatedAtMs, item.UpdatedAtMs)
		if err != nil {
			return err
		}
		if err := insertRevision(
			ctx, tx, item.CaseNo, item.Version, "MANUAL", actorID, reason, fields,
			&mra.CaseProfile{PatientId: item.PatientId}, item.Profile, requestID, item.CreatedAtMs,
		); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO inpatient_staff_patient_grants
 (grant_id,staff_id,patient_id,active,valid_until_ms,reason,created_by,request_id,created_at_ms,updated_at_ms)
 VALUES(?,?,?,1,0,'case owner',?,?,?,?)
 ON DUPLICATE KEY UPDATE active=1,valid_until_ms=0,reason=VALUES(reason),
 updated_at_ms=VALUES(updated_at_ms)`,
			newID("DPG_"), actorID, item.PatientId, actorID, "OWNER:"+requestID,
			item.CreatedAtMs, item.UpdatedAtMs); err != nil {
			return err
		}
		return s.audit(
			ctx, tx, actorID, "CASE_CREATE", "inpatient_case", item.CaseNo, requestID,
			map[string]any{"version": item.Version, "patient_id": item.PatientId},
			item.CreatedAtMs,
		)
	})
	if dbx.IsDuplicate(err) {
		return s.GetCaseByPatient(ctx, item.PatientId)
	}
	if err != nil {
		return nil, err
	}
	return s.GetCase(ctx, item.CaseNo)
}

func (s *Store) GetCase(ctx context.Context, caseNo string) (*mra.InpatientCaseDTO, error) {
	row, err := getCaseBy(ctx, s.db, "case_no=?", caseNo, false)
	if err != nil {
		return nil, notFound(err)
	}
	item, err := row.dto()
	if err != nil {
		return nil, err
	}
	item.PastVisits, err = listPastVisits(ctx, s.db, caseNo)
	return item, err
}

func (s *Store) GetCaseByPatient(ctx context.Context, patientID string) (*mra.InpatientCaseDTO, error) {
	canonical := patientID
	if err := s.db.GetContext(ctx, &canonical, `SELECT COALESCE((
 SELECT target_patient_id FROM patient_merge_aliases WHERE source_patient_id=?
),?)`, patientID, patientID); err != nil {
		return nil, err
	}
	row, err := getCaseBy(ctx, s.db, "patient_id=?", canonical, false)
	if err != nil {
		return nil, notFound(err)
	}
	return row.dto()
}

func listPastVisits(
	ctx context.Context, q sqlx.QueryerContext, caseNo string,
) ([]*mra.CasePastVisitDTO, error) {
	var rows []struct {
		PastVisitId      string `db:"past_visit_id"`
		SessionId        string `db:"session_id"`
		ConsultMode      string `db:"consult_mode"`
		DoctorName       string `db:"doctor_name"`
		ChiefComplaint   string `db:"chief_complaint"`
		Diagnosis        string `db:"diagnosis"`
		Advice           string `db:"advice"`
		CreatedAtMs      int64  `db:"created_at_ms"`
		SourceSnapshotId string `db:"source_snapshot_id"`
		SourceVersion    string `db:"source_version"`
	}
	if err := sqlx.SelectContext(ctx, q, &rows, `SELECT past_visit_id,session_id,consult_mode,
 doctor_name,chief_complaint,diagnosis,advice,created_at_ms,source_snapshot_id,source_version
 FROM case_past_visits WHERE case_no=? ORDER BY created_at_ms DESC,past_visit_id`, caseNo); err != nil {
		return nil, err
	}
	result := make([]*mra.CasePastVisitDTO, 0, len(rows))
	for _, row := range rows {
		result = append(result, &mra.CasePastVisitDTO{
			PastVisitId: row.PastVisitId, SessionId: row.SessionId,
			ConsultMode: row.ConsultMode, DoctorName: row.DoctorName,
			ChiefComplaint: row.ChiefComplaint, Diagnosis: row.Diagnosis,
			Advice: row.Advice, CreatedAtMs: row.CreatedAtMs,
			SourceSnapshotId: row.SourceSnapshotId, SourceVersion: row.SourceVersion,
		})
	}
	return result, nil
}

func insertPastVisitsTx(
	ctx context.Context, tx *sqlx.Tx,
	caseNo, patientID, sourceSnapshotID, sourceVersion, requestID string,
	visits []*mra.CasePastVisitDTO, nowMS int64,
) error {
	for _, visit := range visits {
		if visit == nil || strings.TrimSpace(visit.SessionId) == "" {
			continue
		}
		visitID := visit.PastVisitId
		if visitID == "" {
			visitID = "PV_" + strings.TrimPrefix(idgen.NewAuditID(), "AUD_")
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO case_past_visits
 (past_visit_id,case_no,patient_id,session_id,consult_mode,doctor_name,chief_complaint,
 diagnosis,advice,created_at_ms,source_snapshot_id,source_version,request_id,indexed_at_ms)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)
 ON DUPLICATE KEY UPDATE
 consult_mode=VALUES(consult_mode),doctor_name=VALUES(doctor_name),
 chief_complaint=VALUES(chief_complaint),diagnosis=VALUES(diagnosis),advice=VALUES(advice),
 created_at_ms=VALUES(created_at_ms),source_snapshot_id=VALUES(source_snapshot_id),
 source_version=VALUES(source_version),indexed_at_ms=VALUES(indexed_at_ms)`,
			visitID, caseNo, patientID, strings.TrimSpace(visit.SessionId),
			strings.TrimSpace(visit.ConsultMode), strings.TrimSpace(visit.DoctorName),
			strings.TrimSpace(visit.ChiefComplaint), strings.TrimSpace(visit.Diagnosis),
			strings.TrimSpace(visit.Advice), visit.CreatedAtMs,
			firstNonEmpty(visit.SourceSnapshotId, sourceSnapshotID),
			firstNonEmpty(visit.SourceVersion, sourceVersion), requestID, nowMS); err != nil {
			return err
		}
	}
	return nil
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func (s *Store) ListCases(
	ctx context.Context, patientID string, limit, offset int32,
) ([]*mra.InpatientCaseDTO, error) {
	query := caseSelect
	args := []any{}
	if patientID != "" {
		query += " WHERE patient_id=?"
		args = append(args, patientID)
	}
	query += " ORDER BY updated_at_ms DESC,case_no DESC LIMIT ? OFFSET ?"
	args = append(args, limit, offset)
	var rows []caseRow
	if err := sqlx.SelectContext(ctx, s.db, &rows, query, args...); err != nil {
		return nil, err
	}
	out := make([]*mra.InpatientCaseDTO, 0, len(rows))
	for _, row := range rows {
		item, err := row.dto()
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, nil
}

func (s *Store) UpdateCase(
	ctx context.Context,
	caseNo string,
	expectedVersion int64,
	profile *mra.CaseProfile,
	states map[string]string,
	changed []string,
	actorID, reason, requestID string,
) (*mra.InpatientCaseDTO, error) {
	profileJSON, err := jsonValue(profile)
	if err != nil {
		return nil, err
	}
	statesJSON, err := jsonValue(states)
	if err != nil {
		return nil, err
	}
	now := s.now().UnixMilli()
	err = dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		row, err := getCaseBy(ctx, tx, "case_no=?", caseNo, true)
		if err != nil {
			return notFound(err)
		}
		if row.Version != expectedVersion {
			return errno.ErrSessionBusy.WithMsg("case version conflict")
		}
		before, err := row.dto()
		if err != nil {
			return err
		}
		result, err := tx.ExecContext(ctx, `UPDATE inpatient_cases
 SET profile_json=?,field_states_json=?,version=?,updated_at_ms=?
 WHERE case_no=? AND version=?`,
			profileJSON, statesJSON, expectedVersion+1, now, caseNo, expectedVersion)
		if err != nil {
			return err
		}
		if err := dbx.MustAffectOne(result); err != nil {
			return errno.ErrSessionBusy.WithMsg("case version conflict")
		}
		if err := insertRevision(
			ctx, tx, caseNo, expectedVersion+1, "MANUAL", actorID, reason, changed,
			before.Profile, profile, requestID, now,
		); err != nil {
			return err
		}
		return s.audit(
			ctx, tx, actorID, "CASE_UPDATE", "inpatient_case", caseNo, requestID,
			map[string]any{"version": expectedVersion + 1, "changed_fields": changed}, now,
		)
	})
	if err != nil {
		return nil, err
	}
	return s.GetCase(ctx, caseNo)
}

type candidateRow struct {
	CandidateId       string `db:"candidate_id"`
	PatientId         string `db:"patient_id"`
	CaseNo            string `db:"case_no"`
	SourceSnapshotId  string `db:"source_snapshot_id"`
	SourceVersion     string `db:"source_version"`
	FetchedAtMs       int64  `db:"fetched_at_ms"`
	ProfileJSON       []byte `db:"profile_json"`
	PastVisitsJSON    []byte `db:"past_visits_json"`
	FieldStatesJSON   []byte `db:"field_states_json"`
	CurrentValuesJSON []byte `db:"current_values_json"`
	DiffFieldsJSON    []byte `db:"diff_fields_json"`
	Status            string `db:"status"`
	CreatedAtMs       int64  `db:"created_at_ms"`
	AcceptedAtMs      int64  `db:"accepted_at_ms"`
}

const candidateSelect = `SELECT candidate_id,patient_id,case_no,source_snapshot_id,source_version,fetched_at_ms,
 profile_json,past_visits_json,field_states_json,current_values_json,diff_fields_json,status,created_at_ms,accepted_at_ms
 FROM case_import_candidates`

func (r candidateRow) dto() (*mra.ImportCandidateDTO, error) {
	profile, err := decodeJSON[*mra.CaseProfile](r.ProfileJSON)
	if err != nil {
		return nil, err
	}
	states, err := decodeJSON[map[string]string](r.FieldStatesJSON)
	if err != nil {
		return nil, err
	}
	current, err := decodeJSON[map[string]string](r.CurrentValuesJSON)
	if err != nil {
		return nil, err
	}
	diff, err := decodeJSON[map[string]string](r.DiffFieldsJSON)
	if err != nil {
		return nil, err
	}
	if states == nil {
		states = map[string]string{}
	}
	if current == nil {
		current = map[string]string{}
	}
	if diff == nil {
		diff = map[string]string{}
	}
	pastVisits, err := decodeJSON[[]*mra.CasePastVisitDTO](r.PastVisitsJSON)
	if err != nil {
		return nil, err
	}
	if pastVisits == nil {
		pastVisits = []*mra.CasePastVisitDTO{}
	}
	return &mra.ImportCandidateDTO{
		CandidateId:      r.CandidateId,
		PatientId:        r.PatientId,
		CaseNo:           r.CaseNo,
		SourceSnapshotId: r.SourceSnapshotId,
		SourceVersion:    r.SourceVersion,
		FetchedAtMs:      r.FetchedAtMs,
		Profile:          profile,
		FieldStates:      states,
		CurrentValues:    current,
		DiffFields:       diff,
		Status:           r.Status,
		CreatedAtMs:      r.CreatedAtMs,
		AcceptedAtMs:     r.AcceptedAtMs,
		PastVisits:       pastVisits,
	}, nil
}

func getCandidateBy(
	ctx context.Context, q sqlx.QueryerContext, where string, arg any, lock bool,
) (*candidateRow, error) {
	query := candidateSelect + " WHERE " + where
	if lock {
		query += " FOR UPDATE"
	}
	var row candidateRow
	if err := sqlx.GetContext(ctx, q, &row, query, arg); err != nil {
		return nil, err
	}
	return &row, nil
}

func (s *Store) SaveImportCandidate(
	ctx context.Context,
	item *mra.ImportCandidateDTO,
	actorID, requestID string,
) (*mra.ImportCandidateDTO, error) {
	if existing, err := s.candidateByRequest(ctx, requestID); err == nil {
		return existing, nil
	} else if !errors.Is(err, errno.ErrNotFound) {
		return nil, err
	}
	profileJSON, err := jsonValue(item.Profile)
	if err != nil {
		return nil, err
	}
	statesJSON, err := jsonValue(item.FieldStates)
	if err != nil {
		return nil, err
	}
	pastVisitsJSON, err := jsonValue(item.PastVisits)
	if err != nil {
		return nil, err
	}
	currentJSON, err := jsonValue(item.CurrentValues)
	if err != nil {
		return nil, err
	}
	diffJSON, err := jsonValue(item.DiffFields)
	if err != nil {
		return nil, err
	}
	err = dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO case_import_candidates
 (candidate_id,patient_id,case_no,source_snapshot_id,source_version,fetched_at_ms,profile_json,past_visits_json,
 field_states_json,current_values_json,diff_fields_json,status,request_id,created_at_ms,accepted_at_ms)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			item.CandidateId, item.PatientId, item.CaseNo, item.SourceSnapshotId, item.SourceVersion,
			item.FetchedAtMs, profileJSON, pastVisitsJSON, statesJSON, currentJSON, diffJSON, item.Status,
			requestID, item.CreatedAtMs, item.AcceptedAtMs)
		if err != nil {
			return err
		}
		return s.audit(
			ctx, tx, actorID, "CASE_IMPORT", "import_candidate", item.CandidateId, requestID,
			map[string]any{"patient_id": item.PatientId, "status": item.Status},
			item.CreatedAtMs,
		)
	})
	if err != nil {
		if dbx.IsDuplicate(err) {
			if existing, getErr := s.candidateByRequest(ctx, requestID); getErr == nil {
				return existing, nil
			}
		}
		if errno.CodeOf(err) == errno.ErrSessionBusy.Code {
			if existing, getErr := s.candidateByRequest(ctx, requestID); getErr == nil {
				return existing, nil
			}
		}
		return nil, err
	}
	return s.GetImportCandidate(ctx, item.CandidateId)
}

func (s *Store) candidateByRequest(
	ctx context.Context, requestID string,
) (*mra.ImportCandidateDTO, error) {
	var row candidateRow
	err := s.db.GetContext(ctx, &row,
		candidateSelect+" WHERE request_id=?", requestID)
	if err != nil {
		return nil, notFound(err)
	}
	return row.dto()
}

func (s *Store) GetImportCandidate(
	ctx context.Context, candidateID string,
) (*mra.ImportCandidateDTO, error) {
	row, err := getCandidateBy(ctx, s.db, "candidate_id=?", candidateID, false)
	if err != nil {
		return nil, notFound(err)
	}
	return row.dto()
}

func (s *Store) DiscardImportCandidate(
	ctx context.Context,
	candidateID, actorID, reason, requestID string,
) error {
	now := s.now().UnixMilli()
	return dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		row, err := getCandidateBy(ctx, tx, "candidate_id=?", candidateID, true)
		if err != nil {
			return notFound(err)
		}
		if row.Status == "ACCEPTED" {
			return errno.ErrInvalidParam.WithMsg("candidate already accepted")
		}
		if row.Status == "DISCARDED" {
			return nil
		}
		if _, err := tx.ExecContext(ctx,
			"UPDATE case_import_candidates SET status='DISCARDED' WHERE candidate_id=?",
			candidateID); err != nil {
			return err
		}
		return s.audit(
			ctx, tx, actorID, "CASE_IMPORT_DISCARD", "import_candidate", candidateID, requestID,
			map[string]any{"reason": reason}, now,
		)
	})
}

func (s *Store) AcceptImportCandidate(
	ctx context.Context,
	candidateID, caseNo string,
	expectedVersion int64,
	profile *mra.CaseProfile,
	states map[string]string,
	changed []string,
	actorID, reason, requestID string,
) (*mra.InpatientCaseDTO, error) {
	profileJSON, err := jsonValue(profile)
	if err != nil {
		return nil, err
	}
	statesJSON, err := jsonValue(states)
	if err != nil {
		return nil, err
	}
	now := s.now().UnixMilli()
	err = dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		candidate, err := getCandidateBy(ctx, tx, "candidate_id=?", candidateID, true)
		if err != nil {
			return notFound(err)
		}
		if candidate.Status == "ACCEPTED" {
			return nil
		}
		if candidate.Status != "PENDING" {
			return errno.ErrInvalidParam.WithMsg("candidate is not pending")
		}
		version := int64(1)
		var beforeProfile *mra.CaseProfile
		if expectedVersion == 0 {
			existing, getErr := getCaseBy(ctx, tx, "patient_id=?", candidate.PatientId, true)
			if getErr == nil {
				_ = existing
				return errno.ErrSessionBusy.WithMsg("case was created concurrently")
			}
			if !errors.Is(getErr, sql.ErrNoRows) {
				return getErr
			}
			_, err = tx.ExecContext(ctx, `INSERT INTO inpatient_cases
 (case_no,patient_id,owner_doctor_id,profile_json,field_states_json,version,demo,created_at_ms,updated_at_ms)
 VALUES(?,?,?,?,?,1,0,?,?)`,
				caseNo, candidate.PatientId, actorID, profileJSON, statesJSON, now, now)
			if err != nil {
				return duplicateConflict(err, "case already exists")
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO inpatient_staff_patient_grants
 (grant_id,staff_id,patient_id,active,valid_until_ms,reason,created_by,request_id,created_at_ms,updated_at_ms)
 VALUES(?,?,?,1,0,'case owner',?,?,?,?)
 ON DUPLICATE KEY UPDATE active=1,valid_until_ms=0,updated_at_ms=VALUES(updated_at_ms)`,
				newID("DPG_"), actorID, candidate.PatientId, actorID, "OWNER:"+requestID, now, now); err != nil {
				return err
			}
			beforeProfile = &mra.CaseProfile{PatientId: candidate.PatientId}
		} else {
			row, getErr := getCaseBy(ctx, tx, "case_no=?", caseNo, true)
			if getErr != nil {
				return notFound(getErr)
			}
			if row.Version != expectedVersion {
				return errno.ErrSessionBusy.WithMsg("case version conflict")
			}
			before, decodeErr := row.dto()
			if decodeErr != nil {
				return decodeErr
			}
			beforeProfile = before.Profile
			version = expectedVersion + 1
			result, updateErr := tx.ExecContext(ctx, `UPDATE inpatient_cases
 SET profile_json=?,field_states_json=?,version=?,updated_at_ms=?
 WHERE case_no=? AND version=?`,
				profileJSON, statesJSON, version, now, caseNo, expectedVersion)
			if updateErr != nil {
				return updateErr
			}
			if affectErr := dbx.MustAffectOne(result); affectErr != nil {
				return errno.ErrSessionBusy.WithMsg("case version conflict")
			}
		}
		if err := insertRevision(
			ctx, tx, caseNo, version, "IMPORT", actorID, reason, changed,
			beforeProfile, profile, requestID, now,
		); err != nil {
			return err
		}
		pastVisits, decodeErr := decodeJSON[[]*mra.CasePastVisitDTO](candidate.PastVisitsJSON)
		if decodeErr != nil {
			return decodeErr
		}
		if err := insertPastVisitsTx(
			ctx, tx, caseNo, candidate.PatientId, candidate.SourceSnapshotId,
			candidate.SourceVersion, requestID, pastVisits, now,
		); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE case_import_candidates
 SET status='ACCEPTED',case_no=?,accepted_at_ms=? WHERE candidate_id=?`,
			caseNo, now, candidateID); err != nil {
			return err
		}
		return s.audit(
			ctx, tx, actorID, "CASE_IMPORT_ACCEPT", "inpatient_case", caseNo, requestID,
			map[string]any{"candidate_id": candidateID, "version": version, "changed_fields": changed},
			now,
		)
	})
	if err != nil {
		return nil, err
	}
	return s.GetCase(ctx, caseNo)
}
