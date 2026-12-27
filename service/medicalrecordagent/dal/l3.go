package dal

import (
	"context"
	"database/sql"
	"errors"

	"github.com/jmoiron/sqlx"
	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordagent/biz"
)

func (s *Store) SaveL3ReviewVotes(
	ctx context.Context, votes []*biz.L3ReviewVote,
) ([]*biz.L3ReviewVote, error) {
	err := s.withTx(ctx, func(tx *sqlx.Tx) error {
		for _, vote := range votes {
			if vote == nil {
				continue
			}
			var existing string
			err := tx.GetContext(ctx, &existing, `SELECT dimension
 FROM agent_l3_review_votes
 WHERE task_id=? AND plan_hash=? AND dimension=?`,
				vote.TaskID, vote.PlanHash, vote.Dimension)
			if errors.Is(err, sql.ErrNoRows) {
				if _, err := tx.ExecContext(ctx, `INSERT INTO agent_l3_review_votes
 (task_id,plan_hash,dimension,reviewer_kind,reviewer_id,session_id,model_name,
 prompt_version,decision,reason,checks_json,created_at_ms)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
					vote.TaskID, vote.PlanHash, vote.Dimension,
					vote.ReviewerKind, vote.ReviewerID, vote.SessionID,
					vote.ModelName, vote.PromptVersion, vote.Decision,
					vote.Reason, defaultJSON(vote.ChecksJSON),
					vote.CreatedAtMS); err != nil {
					return err
				}
				continue
			}
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE agent_l3_review_votes
 SET reviewer_kind=?,reviewer_id=?,session_id=?,model_name=?,prompt_version=?,
 decision=?,reason=?,checks_json=?,created_at_ms=?
 WHERE task_id=? AND plan_hash=? AND dimension=?`,
				vote.ReviewerKind, vote.ReviewerID, vote.SessionID,
				vote.ModelName, vote.PromptVersion, vote.Decision,
				vote.Reason, defaultJSON(vote.ChecksJSON), vote.CreatedAtMS,
				vote.TaskID, vote.PlanHash, vote.Dimension); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(votes) == 0 {
		return nil, nil
	}
	return s.ListL3ReviewVotes(
		ctx, votes[0].TaskID, votes[0].PlanHash,
	)
}

func (s *Store) ListL3ReviewVotes(
	ctx context.Context, taskID, planHash string,
) ([]*biz.L3ReviewVote, error) {
	rows := []struct {
		TaskID        string `db:"task_id"`
		PlanHash      string `db:"plan_hash"`
		Dimension     string `db:"dimension"`
		ReviewerKind  string `db:"reviewer_kind"`
		ReviewerID    string `db:"reviewer_id"`
		SessionID     string `db:"session_id"`
		ModelName     string `db:"model_name"`
		PromptVersion string `db:"prompt_version"`
		Decision      string `db:"decision"`
		Reason        string `db:"reason"`
		ChecksJSON    []byte `db:"checks_json"`
		CreatedAtMS   int64  `db:"created_at_ms"`
	}{}
	if err := sqlx.SelectContext(ctx, s.db, &rows, `SELECT task_id,plan_hash,
 dimension,reviewer_kind,reviewer_id,session_id,model_name,prompt_version,
 decision,reason,checks_json,created_at_ms
 FROM agent_l3_review_votes WHERE task_id=? AND plan_hash=?
 ORDER BY dimension`, taskID, planHash); err != nil {
		return nil, err
	}
	out := make([]*biz.L3ReviewVote, 0, len(rows))
	for _, row := range rows {
		out = append(out, &biz.L3ReviewVote{
			TaskID: row.TaskID, PlanHash: row.PlanHash,
			Dimension: row.Dimension, ReviewerKind: row.ReviewerKind,
			ReviewerID: row.ReviewerID, SessionID: row.SessionID,
			ModelName: row.ModelName, PromptVersion: row.PromptVersion,
			Decision: row.Decision, Reason: row.Reason,
			ChecksJSON: string(row.ChecksJSON), CreatedAtMS: row.CreatedAtMS,
		})
	}
	return out, nil
}

func (s *Store) SaveHumanConfirmation(
	ctx context.Context, confirmation *biz.HumanConfirmation,
) error {
	var existing string
	err := s.db.GetContext(ctx, &existing, `SELECT request_id
 FROM agent_human_confirmations WHERE request_id=?`, confirmation.RequestID)
	if err == nil {
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO agent_human_confirmations
 (request_id,task_id,plan_hash,confirmer_id,confirmer_role,hospital_id,
 department_id,decision,reason,evidence_hash,authority_version,
 authority_checked_at_ms,confirmed_at_ms)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		confirmation.RequestID, confirmation.TaskID,
		confirmation.PlanHash, confirmation.ConfirmerID,
		confirmation.ConfirmerRole, confirmation.HospitalID,
		confirmation.DepartmentID, confirmation.Decision,
		confirmation.Reason, confirmation.EvidenceHash,
		confirmation.AuthorityVersion,
		confirmation.AuthorityCheckedAtMS, confirmation.ConfirmedAtMS)
	return err
}

func (s *Store) GetHumanConfirmation(
	ctx context.Context, taskID, planHash string,
) (*biz.HumanConfirmation, error) {
	var row struct {
		RequestID            string `db:"request_id"`
		TaskID               string `db:"task_id"`
		PlanHash             string `db:"plan_hash"`
		ConfirmerID          string `db:"confirmer_id"`
		ConfirmerRole        string `db:"confirmer_role"`
		HospitalID           string `db:"hospital_id"`
		DepartmentID         string `db:"department_id"`
		Decision             string `db:"decision"`
		Reason               string `db:"reason"`
		EvidenceHash         string `db:"evidence_hash"`
		AuthorityVersion     string `db:"authority_version"`
		AuthorityCheckedAtMS int64  `db:"authority_checked_at_ms"`
		ConfirmedAtMS        int64  `db:"confirmed_at_ms"`
	}
	if err := sqlx.GetContext(ctx, s.db, &row, `SELECT request_id,task_id,
 plan_hash,confirmer_id,confirmer_role,hospital_id,department_id,decision,
 reason,evidence_hash,authority_version,authority_checked_at_ms,confirmed_at_ms
 FROM agent_human_confirmations WHERE task_id=? AND plan_hash=?
 ORDER BY confirmed_at_ms DESC,request_id DESC LIMIT 1`,
		taskID, planHash); err != nil {
		return nil, mapNotFound(err)
	}
	return &biz.HumanConfirmation{
		RequestID: row.RequestID, TaskID: row.TaskID,
		PlanHash: row.PlanHash, ConfirmerID: row.ConfirmerID,
		ConfirmerRole: row.ConfirmerRole, HospitalID: row.HospitalID,
		DepartmentID: row.DepartmentID, Decision: row.Decision,
		Reason: row.Reason, EvidenceHash: row.EvidenceHash,
		AuthorityVersion:     row.AuthorityVersion,
		AuthorityCheckedAtMS: row.AuthorityCheckedAtMS,
		ConfirmedAtMS:        row.ConfirmedAtMS,
	}, nil
}
