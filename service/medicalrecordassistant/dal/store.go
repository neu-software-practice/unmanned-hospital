package dal

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/dbx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/pkg/idgen"
)

type Store struct {
	db  *sqlx.DB
	now func() time.Time
	id  func() string
}

func New(db *sqlx.DB) *Store {
	return &Store{
		db:  db,
		now: time.Now,
		id:  idgen.NewAuditID,
	}
}

func newID(prefix string) string {
	return prefix + strings.TrimPrefix(idgen.NewAuditID(), "AUD_")
}

type sqlExecer interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func jsonValue(value any) ([]byte, error) {
	if value == nil {
		return []byte("null"), nil
	}
	return json.Marshal(value)
}

func decodeJSON[T any](raw []byte) (T, error) {
	var value T
	if len(raw) == 0 {
		return value, nil
	}
	if err := json.Unmarshal(raw, &value); err != nil {
		return value, fmt.Errorf("decode medicalrecordassistant json: %w", err)
	}
	return value, nil
}

func (s *Store) audit(
	ctx context.Context,
	q sqlExecer,
	actorID, action, resourceType, resourceID, requestID string,
	details map[string]any,
	atMS int64,
) error {
	raw, err := jsonValue(details)
	if err != nil {
		return err
	}
	_, err = q.ExecContext(ctx, `INSERT INTO audit_events
 (audit_id,actor_id,action,resource_type,resource_id,request_id,details_json,created_at_ms)
 VALUES(?,?,?,?,?,?,?,?)`,
		idgen.NewAuditID(), actorID, action, resourceType, resourceID, requestID, raw, atMS)
	if dbx.IsDuplicate(err) {
		return errno.ErrSessionBusy.WithMsg("operation already applied")
	}
	return err
}

func (s *Store) event(
	ctx context.Context,
	q sqlExecer,
	encounterNo, eventType string,
	payload any,
	effectiveAtMS, recordedAtMS int64,
	actorID, requestID string,
) error {
	raw, err := jsonValue(payload)
	if err != nil {
		return err
	}
	_, err = q.ExecContext(ctx, `INSERT INTO encounter_events
 (event_id,encounter_no,event_type,payload_json,effective_at_ms,recorded_at_ms,actor_id,request_id,idempotency_key)
 VALUES(?,?,?,?,?,?,?,?,?)`,
		idgen.NewEncounterEventID(), encounterNo, eventType, raw,
		effectiveAtMS, recordedAtMS, actorID, requestID,
		requestID+":"+eventType+":"+encounterNo)
	return err
}

func (s *Store) operationApplied(
	ctx context.Context, q sqlx.QueryerContext,
	requestID, action, resourceID string,
) (bool, error) {
	var count int
	err := sqlx.GetContext(ctx, q, &count,
		`SELECT COUNT(*) FROM audit_events WHERE request_id=? AND action=? AND resource_id=?`,
		requestID, action, resourceID)
	return count > 0, err
}

func notFound(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return errno.ErrNotFound
	}
	return err
}

func duplicateConflict(err error, message string) error {
	if dbx.IsDuplicate(err) {
		if err != nil && strings.Contains(err.Error(), "uk_inpatient_active_source_encounter") {
			return errno.ErrSessionBusy.WithMsg(
				"outpatient encounter already has an inpatient registration")
		}
		return errno.ErrSessionBusy.WithMsg(message)
	}
	return err
}

func (s *Store) deadLetter(
	ctx context.Context, tx *sqlx.Tx, kind, taskID, code, message string,
	payload any, atMS int64,
) error {
	raw, err := jsonValue(payload)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO work_dead_letters
 (dead_letter_id,task_kind,task_id,error_code,error_message,payload_json,created_at_ms)
 VALUES(?,?,?,?,?,?,?)
 ON DUPLICATE KEY UPDATE error_code=VALUES(error_code),error_message=VALUES(error_message),
 payload_json=VALUES(payload_json),created_at_ms=VALUES(created_at_ms)`,
		newID("DLT_"), kind, taskID, code, message, raw, atMS)
	if err == nil {
		log.Printf("ALERT [MEDICALRECORDASSISTANT_DLQ] kind=%s task_id=%s error_code=%s", kind, taskID, code)
	}
	return err
}
