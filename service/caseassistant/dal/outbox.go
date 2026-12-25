package dal

import (
	"context"
	"database/sql"
	"errors"
	"time"
	"unicode/utf8"

	"github.com/jmoiron/sqlx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/contract"
	"github.com/neu-software-practice/unmanned-hospital/pkg/dbx"
)

func (s *Store) ClaimInpatientOutboxEvents(
	ctx context.Context, owner string, limit int, lease time.Duration,
) ([]contract.InpatientOutboxEvent, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	now := s.now().UnixMilli()
	leaseUntil := now + lease.Milliseconds()
	out := make([]contract.InpatientOutboxEvent, 0, limit)
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		var rows []struct {
			OutboxID      string `db:"outbox_id"`
			AggregateType string `db:"aggregate_type"`
			AggregateID   string `db:"aggregate_id"`
			EventType     string `db:"event_type"`
			PayloadJSON   []byte `db:"payload_json"`
			Attempts      int    `db:"attempts"`
			MaxAttempts   int    `db:"max_attempts"`
			CreatedAtMs   int64  `db:"created_at_ms"`
		}
		if err := sqlx.SelectContext(ctx, tx, &rows, `SELECT outbox_id,aggregate_type,
 aggregate_id,event_type,payload_json,attempts,max_attempts,created_at_ms
 FROM inpatient_outbox_events
 WHERE status='PENDING' AND available_at_ms<=?
 AND (lease_expires_at_ms=0 OR lease_expires_at_ms<=?)
 ORDER BY available_at_ms,outbox_id LIMIT ? FOR UPDATE SKIP LOCKED`,
			now, now, limit); err != nil {
			return err
		}
		for _, row := range rows {
			if _, err := tx.ExecContext(ctx, `UPDATE inpatient_outbox_events
 SET lease_owner=?,lease_expires_at_ms=? WHERE outbox_id=?`,
				owner, leaseUntil, row.OutboxID); err != nil {
				return err
			}
			out = append(out, contract.InpatientOutboxEvent{
				OutboxID: row.OutboxID, AggregateType: row.AggregateType,
				AggregateID: row.AggregateID, EventType: row.EventType,
				PayloadJSON: row.PayloadJSON, Attempts: row.Attempts,
				MaxAttempts: row.MaxAttempts, CreatedAtMs: row.CreatedAtMs,
			})
		}
		return nil
	})
	return out, err
}

func (s *Store) MarkInpatientOutboxPublished(
	ctx context.Context, outboxID, owner string,
) error {
	now := s.now().UnixMilli()
	_, err := s.db.ExecContext(ctx, `UPDATE inpatient_outbox_events
 SET status='PUBLISHED',published_at_ms=?,lease_owner='',lease_expires_at_ms=0,
 last_error='' WHERE outbox_id=? AND status='PENDING' AND lease_owner=?`,
		now, outboxID, owner)
	return err
}

func (s *Store) MarkInpatientOutboxFailed(
	ctx context.Context, event contract.InpatientOutboxEvent, owner, message string,
) (bool, error) {
	message = truncateUTF8(message, 900)
	now := s.now().UnixMilli()
	dead := false
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		var row struct {
			Attempts    int    `db:"attempts"`
			MaxAttempts int    `db:"max_attempts"`
			PayloadJSON []byte `db:"payload_json"`
			AggregateID string `db:"aggregate_id"`
		}
		if err := tx.GetContext(ctx, &row, `SELECT attempts,max_attempts,payload_json,aggregate_id
 FROM inpatient_outbox_events WHERE outbox_id=? AND lease_owner=? FOR UPDATE`,
			event.OutboxID, owner); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			return err
		}
		nextAttempts := row.Attempts + 1
		if nextAttempts >= row.MaxAttempts {
			dead = true
			if _, err := tx.ExecContext(ctx, `UPDATE inpatient_outbox_events
 SET status='DEAD',attempts=?,last_error=?,lease_owner='',lease_expires_at_ms=0
 WHERE outbox_id=?`, nextAttempts, message, event.OutboxID); err != nil {
				return err
			}
			return s.deadLetter(ctx, tx, "INPATIENT_OUTBOX", event.OutboxID, "DELIVERY_FAILED",
				message, map[string]any{
					"aggregate_id": row.AggregateID, "payload": string(row.PayloadJSON),
				}, now)
		}
		backoff := time.Duration(1<<min(nextAttempts, 6)) * time.Second
		_, err := tx.ExecContext(ctx, `UPDATE inpatient_outbox_events
 SET attempts=?,available_at_ms=?,last_error=?,lease_owner='',lease_expires_at_ms=0
 WHERE outbox_id=?`, nextAttempts, now+backoff.Milliseconds(), message, event.OutboxID)
		return err
	})
	return dead, err
}

func truncateUTF8(value string, maxBytes int) string {
	if len(value) <= maxBytes {
		return value
	}
	value = value[:maxBytes]
	for len(value) > 0 && !utf8.ValidString(value) {
		value = value[:len(value)-1]
	}
	return value
}

func (s *Store) InpatientOutboxCounts(ctx context.Context) (map[string]int, error) {
	rows := []struct {
		Status string `db:"status"`
		Count  int    `db:"count"`
	}{}
	if err := sqlx.SelectContext(ctx, s.db, &rows, `SELECT status,COUNT(*) AS count
 FROM inpatient_outbox_events GROUP BY status`); err != nil {
		return nil, err
	}
	out := map[string]int{"PENDING": 0, "PUBLISHED": 0, "DEAD": 0}
	for _, row := range rows {
		out[row.Status] = row.Count
	}
	return out, nil
}
