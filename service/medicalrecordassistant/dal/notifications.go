package dal

import (
	"context"

	"github.com/jmoiron/sqlx"
	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/dbx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type notificationRow struct {
	NotificationId   string `db:"notification_id"`
	RecipientId      string `db:"recipient_id"`
	RecipientRole    string `db:"recipient_role"`
	WardId           string `db:"ward_id"`
	EncounterNo      string `db:"encounter_no"`
	PatientId        string `db:"patient_id"`
	SourceType       string `db:"source_type"`
	SourceId         string `db:"source_id"`
	Title            string `db:"title"`
	Severity         string `db:"severity"`
	Status           string `db:"status"`
	DueAtMs          int64  `db:"due_at_ms"`
	DataJSON         []byte `db:"data_json"`
	RowVersion       int64  `db:"row_version"`
	CreatedAtMs      int64  `db:"created_at_ms"`
	AcknowledgedAtMs int64  `db:"acknowledged_at_ms"`
}

func (r notificationRow) dto() *mra.InpatientNotificationDTO {
	return &mra.InpatientNotificationDTO{
		NotificationId: r.NotificationId, RecipientId: r.RecipientId,
		RecipientRole: r.RecipientRole, WardId: r.WardId,
		EncounterNo: r.EncounterNo, PatientId: r.PatientId,
		SourceType: r.SourceType, SourceId: r.SourceId, Title: r.Title,
		Severity: r.Severity, Status: r.Status, DueAtMs: r.DueAtMs,
		DataJson: string(r.DataJSON), Version: r.RowVersion,
		CreatedAtMs: r.CreatedAtMs, AcknowledgedAtMs: r.AcknowledgedAtMs,
	}
}

const notificationSelect = `SELECT notification_id,recipient_id,recipient_role,ward_id,
 encounter_no,patient_id,source_type,source_id,title,severity,status,due_at_ms,data_json,
 row_version,created_at_ms,acknowledged_at_ms FROM inpatient_notifications`

func createNotificationTx(
	ctx context.Context, tx *sqlx.Tx, recipientID, recipientRole, wardID,
	encounterNo, patientID, sourceType, sourceID, title, severity string,
	dueAtMS int64, data any, requestID string, now int64,
) error {
	raw, err := jsonValue(data)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO inpatient_notifications
 (notification_id,recipient_id,recipient_role,ward_id,encounter_no,patient_id,
 source_type,source_id,title,severity,status,due_at_ms,data_json,row_version,
 request_id,created_at_ms,acknowledged_at_ms,acknowledged_by,acknowledged_reason)
 VALUES(?,?,?,?,?,?,?,?,?,?, 'OPEN',?,?,1,?,?,0,'','')
 ON DUPLICATE KEY UPDATE data_json=VALUES(data_json),due_at_ms=VALUES(due_at_ms)`,
		newID("NOTICE_"), recipientID, recipientRole, wardID, encounterNo, patientID,
		sourceType, sourceID, title, severity, dueAtMS, raw, requestID, now)
	return err
}

func (s *Store) ListInpatientNotifications(
	ctx context.Context, recipientID, wardID, status string, limit, offset int32,
) ([]*mra.InpatientNotificationDTO, error) {
	query := notificationSelect + ` WHERE recipient_id=?
 AND (ward_id='' OR ward_id IN (SELECT ward_id FROM doctor_ward_assignments
 WHERE doctor_id=? AND active=1) OR ward_id IN (SELECT ward_id FROM temporary_coverage_assignments
 WHERE staff_id=? AND status='ACTIVE' AND valid_from_ms<=? AND valid_until_ms>?))`
	now := s.now().UnixMilli()
	args := []any{recipientID, recipientID, recipientID, now, now}
	if wardID != "" {
		query += " AND ward_id=?"
		args = append(args, wardID)
	}
	if status != "" {
		query += " AND status=?"
		args = append(args, status)
	}
	query += ` ORDER BY FIELD(severity,'CRITICAL','HIGH','WARNING','INFO'),
 due_at_ms,created_at_ms DESC LIMIT ? OFFSET ?`
	args = append(args, limit, offset)
	var rows []notificationRow
	if err := sqlx.SelectContext(ctx, s.db, &rows, query, args...); err != nil {
		return nil, err
	}
	out := make([]*mra.InpatientNotificationDTO, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.dto())
	}
	return out, nil
}

func (s *Store) AcknowledgeInpatientNotification(
	ctx context.Context, notificationID string, expectedVersion int64,
	reason, actorID, requestID string,
) (*mra.InpatientNotificationDTO, error) {
	now := s.now().UnixMilli()
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		if applied, err := s.operationApplied(ctx, tx, requestID,
			"INPATIENT_NOTIFICATION_ACK", notificationID); err != nil {
			return err
		} else if applied {
			return nil
		}
		var row notificationRow
		if err := sqlx.GetContext(ctx, tx, &row, notificationSelect+
			" WHERE notification_id=? FOR UPDATE", notificationID); err != nil {
			return notFound(err)
		}
		if row.RecipientId != actorID {
			return errno.ErrNotFound
		}
		if row.Status == "ACKNOWLEDGED" || row.Status == "CLOSED" {
			return nil
		}
		if row.RowVersion != expectedVersion {
			return errno.ErrSessionBusy.WithMsg("notification version conflict")
		}
		if _, err := tx.ExecContext(ctx, `UPDATE inpatient_notifications
 SET status='ACKNOWLEDGED',row_version=row_version+1,acknowledged_at_ms=?,
 acknowledged_by=?,acknowledged_reason=? WHERE notification_id=? AND row_version=?`,
			now, actorID, reason, notificationID, expectedVersion); err != nil {
			return err
		}
		return s.audit(ctx, tx, actorID, "INPATIENT_NOTIFICATION_ACK", "notification",
			notificationID, requestID, map[string]any{
				"reason": reason, "version": expectedVersion + 1,
			}, now)
	})
	if err != nil {
		return nil, err
	}
	var row notificationRow
	if err := sqlx.GetContext(ctx, s.db, &row, notificationSelect+
		" WHERE notification_id=?", notificationID); err != nil {
		return nil, notFound(err)
	}
	return row.dto(), nil
}
