package dal

import (
	"context"
	"database/sql"
	"errors"

	"github.com/jmoiron/sqlx"
	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordagent/biz"
)

func (s *Store) ClaimAgentReconciliation(
	ctx context.Context, record *biz.AgentReconciliation,
) (bool, error) {
	var state string
	err := sqlx.GetContext(ctx, s.db, &state, `SELECT state
 FROM agent_reconciliations WHERE request_id=?`, record.RequestID)
	if err == nil {
		return state == biz.ReconciliationRunning, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO agent_reconciliations
 (reconciliation_id,task_id,action_id,capability_id,expected_fact_hash,
 observed_fact_hash,state,drift_code,evidence_json,started_at_ms,completed_at_ms,
 request_id) VALUES(?,?,?,?,?,'',?,'',?,?,0,?)`,
		record.ReconciliationID, record.TaskID, record.ActionID,
		record.CapabilityID, record.ExpectedFactHash,
		biz.ReconciliationRunning, defaultJSON(record.EvidenceJSON),
		record.StartedAtMS, record.RequestID)
	if err != nil {
		var existing string
		if getErr := sqlx.GetContext(ctx, s.db, &existing, `SELECT state
 FROM agent_reconciliations WHERE request_id=?`, record.RequestID); getErr == nil {
			return existing == biz.ReconciliationRunning, nil
		}
		return false, err
	}
	return true, nil
}

func (s *Store) CompleteAgentReconciliation(
	ctx context.Context, requestID, state, observedHash, driftCode,
	evidenceJSON string, completedAtMS int64,
) error {
	result, err := s.db.ExecContext(ctx, `UPDATE agent_reconciliations
 SET state=?,observed_fact_hash=?,drift_code=?,evidence_json=?,completed_at_ms=?
 WHERE request_id=?`,
		state, observedHash, driftCode, defaultJSON(evidenceJSON),
		completedAtMS, requestID)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected != 1 {
		return biz.ErrNotFound
	}
	return nil
}

func (s *Store) GetAgentReconciliation(
	ctx context.Context, requestID string,
) (*biz.AgentReconciliation, error) {
	var row struct {
		ReconciliationID string `db:"reconciliation_id"`
		TaskID           string `db:"task_id"`
		ActionID         string `db:"action_id"`
		CapabilityID     string `db:"capability_id"`
		ExpectedFactHash string `db:"expected_fact_hash"`
		ObservedFactHash string `db:"observed_fact_hash"`
		State            string `db:"state"`
		DriftCode        string `db:"drift_code"`
		EvidenceJSON     []byte `db:"evidence_json"`
		StartedAtMS      int64  `db:"started_at_ms"`
		CompletedAtMS    int64  `db:"completed_at_ms"`
		RequestID        string `db:"request_id"`
	}
	if err := sqlx.GetContext(ctx, s.db, &row, `SELECT reconciliation_id,
 task_id,action_id,capability_id,expected_fact_hash,observed_fact_hash,state,
 drift_code,evidence_json,started_at_ms,completed_at_ms,request_id
 FROM agent_reconciliations WHERE request_id=?`, requestID); err != nil {
		return nil, mapNotFound(err)
	}
	return &biz.AgentReconciliation{
		ReconciliationID: row.ReconciliationID,
		TaskID:           row.TaskID, ActionID: row.ActionID,
		CapabilityID:     row.CapabilityID,
		ExpectedFactHash: row.ExpectedFactHash,
		ObservedFactHash: row.ObservedFactHash,
		State:            row.State, DriftCode: row.DriftCode,
		EvidenceJSON: string(row.EvidenceJSON),
		StartedAtMS:  row.StartedAtMS, CompletedAtMS: row.CompletedAtMS,
		RequestID: row.RequestID,
	}, nil
}
