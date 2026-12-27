package dal

import (
	"context"
	"database/sql"
	"errors"

	"github.com/jmoiron/sqlx"
	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordagent/biz"
)

func (s *Store) ClaimAgentEvent(
	ctx context.Context, receipt *biz.AgentEventReceipt,
) (bool, error) {
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()
	var existing struct {
		State    string `db:"state"`
		Attempts int    `db:"attempts"`
	}
	err = tx.GetContext(ctx, &existing, `SELECT state,attempts
 FROM agent_event_receipts WHERE event_id=?`, receipt.EventID)
	if errors.Is(err, sql.ErrNoRows) {
		attempts := max(receipt.Attempts, 1)
		if _, err := tx.ExecContext(ctx, `INSERT INTO agent_event_receipts
 (event_id,topic,aggregate_type,aggregate_id,event_type,state,attempts,
 authorization_count,last_error,received_at_ms,processed_at_ms,updated_at_ms)
 VALUES(?,?,?,?,?,?,?,0,?,?,0,?)`,
			receipt.EventID, receipt.Topic, receipt.AggregateType,
			receipt.AggregateID, receipt.EventType, biz.AgentEventProcessing,
			attempts, receipt.LastError, receipt.ReceivedAtMS,
			receipt.ReceivedAtMS); err != nil {
			return false, err
		}
		receipt.Attempts = attempts
		receipt.State = biz.AgentEventProcessing
		if err := tx.Commit(); err != nil {
			return false, err
		}
		return true, nil
	}
	if err != nil {
		return false, err
	}
	if existing.State == biz.AgentEventProcessed {
		if err := tx.Commit(); err != nil {
			return false, err
		}
		receipt.State = biz.AgentEventProcessed
		receipt.Attempts = existing.Attempts
		return false, nil
	}
	attempts := existing.Attempts + 1
	if _, err := tx.ExecContext(ctx, `UPDATE agent_event_receipts
 SET state=?,attempts=?,updated_at_ms=? WHERE event_id=?`,
		biz.AgentEventProcessing, attempts, receipt.ReceivedAtMS,
		receipt.EventID); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	receipt.State = biz.AgentEventProcessing
	receipt.Attempts = attempts
	return true, nil
}

func (s *Store) CompleteAgentEvent(
	ctx context.Context, eventID string, authorizationCount int, processedAtMS int64,
) error {
	_, err := s.db.ExecContext(ctx, `UPDATE agent_event_receipts
 SET state=?,authorization_count=?,last_error='',processed_at_ms=?,updated_at_ms=?
 WHERE event_id=?`,
		biz.AgentEventProcessed, authorizationCount, processedAtMS, processedAtMS,
		eventID)
	return err
}

func (s *Store) GetAgentEventReceipt(
	ctx context.Context, eventID string,
) (*biz.AgentEventReceipt, error) {
	var row struct {
		EventID            string `db:"event_id"`
		Topic              string `db:"topic"`
		AggregateType      string `db:"aggregate_type"`
		AggregateID        string `db:"aggregate_id"`
		EventType          string `db:"event_type"`
		State              string `db:"state"`
		Attempts           int    `db:"attempts"`
		AuthorizationCount int    `db:"authorization_count"`
		LastError          string `db:"last_error"`
		ReceivedAtMS       int64  `db:"received_at_ms"`
		ProcessedAtMS      int64  `db:"processed_at_ms"`
	}
	if err := sqlx.GetContext(ctx, s.db, &row, `SELECT event_id,topic,
 aggregate_type,aggregate_id,event_type,state,attempts,authorization_count,last_error,
 received_at_ms,processed_at_ms FROM agent_event_receipts WHERE event_id=?`,
		eventID); err != nil {
		return nil, mapNotFound(err)
	}
	return &biz.AgentEventReceipt{
		EventID: row.EventID, Topic: row.Topic,
		AggregateType: row.AggregateType, AggregateID: row.AggregateID,
		EventType: row.EventType, State: row.State, Attempts: row.Attempts,
		AuthorizationCount: row.AuthorizationCount, LastError: row.LastError,
		ReceivedAtMS: row.ReceivedAtMS, ProcessedAtMS: row.ProcessedAtMS,
	}, nil
}
