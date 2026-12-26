package dal

import (
	"context"
	"errors"

	"github.com/jmoiron/sqlx"
	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/dbx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type patientMergeRow struct {
	CandidateId     string `db:"candidate_id"`
	SourcePatientId string `db:"source_patient_id"`
	TargetPatientId string `db:"target_patient_id"`
	Reason          string `db:"reason"`
	EvidenceJSON    []byte `db:"evidence_json"`
	Status          string `db:"status"`
	RowVersion      int64  `db:"row_version"`
	DecisionReason  string `db:"decision_reason"`
	SecondaryActor  string `db:"secondary_actor_id"`
	DecidedBy       string `db:"decided_by"`
	DecidedAtMs     int64  `db:"decided_at_ms"`
	CreatedBy       string `db:"created_by"`
	CreatedAtMs     int64  `db:"created_at_ms"`
}

func (r patientMergeRow) dto() *mra.PatientMergeCandidateDTO {
	return &mra.PatientMergeCandidateDTO{
		CandidateId: r.CandidateId, SourcePatientId: r.SourcePatientId,
		TargetPatientId: r.TargetPatientId, Reason: r.Reason,
		EvidenceJson: string(r.EvidenceJSON), Status: r.Status,
		Version: r.RowVersion, DecisionReason: r.DecisionReason,
		SecondaryActorId: r.SecondaryActor, DecidedBy: r.DecidedBy,
		DecidedAtMs: r.DecidedAtMs, CreatedBy: r.CreatedBy,
		CreatedAtMs: r.CreatedAtMs,
	}
}

const patientMergeSelect = `SELECT candidate_id,source_patient_id,target_patient_id,
 reason,evidence_json,status,row_version,decision_reason,secondary_actor_id,
 decided_by,decided_at_ms,created_by,created_at_ms FROM patient_merge_candidates`

func (s *Store) CreatePatientMergeCandidate(
	ctx context.Context, item *mra.PatientMergeCandidateDTO, requestID string,
) (*mra.PatientMergeCandidateDTO, error) {
	if existing, err := s.patientMergeByRequest(ctx, requestID); err == nil {
		if !samePatientMergeRequest(existing, item) {
			return nil, errno.ErrSessionBusy.WithMsg(
				"patient merge candidate request payload mismatch",
			)
		}
		return existing, nil
	} else if !errors.Is(err, errno.ErrNotFound) {
		return nil, err
	}
	var row patientMergeRow
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		for _, patientID := range []string{
			item.SourcePatientId, item.TargetPatientId,
		} {
			var count int
			if err := tx.GetContext(ctx, &count, `SELECT COUNT(*) FROM inpatient_cases
 WHERE patient_id=?`, patientID); err != nil {
				return err
			}
			if count == 0 {
				return errno.ErrNotFound.WithMsg("merge patient case was not found")
			}
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO patient_merge_candidates
 (candidate_id,source_patient_id,target_patient_id,reason,evidence_json,status,
 row_version,request_id,created_by,created_at_ms)
 VALUES(?,?,?,?,?,'PENDING',1,?,?,?)`,
			item.CandidateId, item.SourcePatientId, item.TargetPatientId,
			item.Reason, []byte(item.EvidenceJson), requestID,
			item.CreatedBy, item.CreatedAtMs); err != nil {
			return duplicateConflict(err, "patient merge candidate already exists")
		}
		if err := tx.GetContext(ctx, &row, patientMergeSelect+
			" WHERE candidate_id=?", item.CandidateId); err != nil {
			return err
		}
		return s.audit(ctx, tx, item.CreatedBy, "PATIENT_MERGE_CREATE",
			"patient_merge_candidate", item.CandidateId, requestID, map[string]any{
				"source_patient_id": item.SourcePatientId,
				"target_patient_id": item.TargetPatientId,
			}, item.CreatedAtMs)
	})
	if err != nil {
		if existing, getErr := s.patientMergeByRequest(ctx, requestID); getErr == nil {
			if !samePatientMergeRequest(existing, item) {
				return nil, errno.ErrSessionBusy.WithMsg(
					"patient merge candidate request payload mismatch",
				)
			}
			return existing, nil
		}
		return nil, err
	}
	return row.dto(), nil
}

func samePatientMergeRequest(
	existing, requested *mra.PatientMergeCandidateDTO,
) bool {
	return existing.SourcePatientId == requested.SourcePatientId &&
		existing.TargetPatientId == requested.TargetPatientId &&
		existing.Reason == requested.Reason &&
		existing.EvidenceJson == requested.EvidenceJson &&
		existing.CreatedBy == requested.CreatedBy
}

func (s *Store) patientMergeByRequest(
	ctx context.Context, requestID string,
) (*mra.PatientMergeCandidateDTO, error) {
	var row patientMergeRow
	if err := sqlx.GetContext(ctx, s.db, &row, patientMergeSelect+
		" WHERE request_id=?", requestID); err != nil {
		return nil, notFound(err)
	}
	return row.dto(), nil
}

func (s *Store) DecidePatientMergeCandidate(
	ctx context.Context, candidateID, action string, expectedVersion int64,
	reason, secondaryActorID, actorID, requestID string,
) (*mra.PatientMergeCandidateDTO, error) {
	now := s.now().UnixMilli()
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		if applied, err := s.operationApplied(ctx, tx, requestID,
			"PATIENT_MERGE_DECISION", candidateID); err != nil {
			return err
		} else if applied {
			return nil
		}
		var row patientMergeRow
		if err := tx.GetContext(ctx, &row, patientMergeSelect+
			" WHERE candidate_id=? FOR UPDATE", candidateID); err != nil {
			return notFound(err)
		}
		if row.RowVersion != expectedVersion {
			return errno.ErrSessionBusy.WithMsg("patient merge candidate version conflict")
		}
		if row.Status != "PENDING" {
			return nil
		}
		status := "REJECTED"
		if action == "APPROVE" {
			status = "APPROVED"
			var active int
			if err := tx.GetContext(ctx, &active, `SELECT COUNT(*) FROM inpatient_encounters
 WHERE patient_id=? AND active_case_slot=1`, row.SourcePatientId); err != nil {
				return err
			}
			if active > 0 {
				return errno.ErrInvalidParam.WithMsg(
					"source patient has an active encounter; resolve it before merge approval",
				)
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO patient_merge_aliases
 (source_patient_id,target_patient_id,candidate_id,approved_by,secondary_actor_id,approved_at_ms)
 VALUES(?,?,?,?,?,?)`, row.SourcePatientId, row.TargetPatientId,
				candidateID, actorID, secondaryActorID, now); err != nil {
				return duplicateConflict(err, "source patient is already merged")
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE patient_merge_candidates SET
 status=?,row_version=row_version+1,decision_reason=?,secondary_actor_id=?,
 decided_by=?,decided_at_ms=? WHERE candidate_id=? AND row_version=?`,
			status, reason, secondaryActorID, actorID, now,
			candidateID, expectedVersion); err != nil {
			return err
		}
		return s.audit(ctx, tx, actorID, "PATIENT_MERGE_DECISION",
			"patient_merge_candidate", candidateID, requestID, map[string]any{
				"status": status, "reason": reason,
				"secondary_actor_id": secondaryActorID,
				"version":            expectedVersion + 1,
			}, now)
	})
	if err != nil {
		return nil, err
	}
	var row patientMergeRow
	if err := sqlx.GetContext(ctx, s.db, &row, patientMergeSelect+
		" WHERE candidate_id=?", candidateID); err != nil {
		return nil, notFound(err)
	}
	return row.dto(), nil
}

func (s *Store) ListPatientMergeCandidates(
	ctx context.Context, status string, limit, offset int32,
) ([]*mra.PatientMergeCandidateDTO, error) {
	query := patientMergeSelect + " WHERE 1=1"
	args := []any{}
	if status != "" {
		query += " AND status=?"
		args = append(args, status)
	}
	query += " ORDER BY created_at_ms DESC,candidate_id DESC LIMIT ? OFFSET ?"
	args = append(args, limit, offset)
	var rows []patientMergeRow
	if err := sqlx.SelectContext(ctx, s.db, &rows, query, args...); err != nil {
		return nil, err
	}
	out := make([]*mra.PatientMergeCandidateDTO, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.dto())
	}
	return out, nil
}
