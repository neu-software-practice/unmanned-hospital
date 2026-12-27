package dal

import (
	"context"
	"database/sql"
	"errors"

	"github.com/jmoiron/sqlx"
	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordagent/biz"
)

func (s *Store) ClaimL3ReviewTask(
	ctx context.Context, worker string, nowMS, leaseUntilMS int64,
) (*biz.Task, error) {
	for attempt := 0; attempt < 5; attempt++ {
		tx, err := s.db.BeginTxx(
			ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted},
		)
		if err != nil {
			return nil, err
		}
		var row taskRow
		err = sqlx.GetContext(ctx, tx, &row, taskSelect+`
 WHERE state IN (?,?) AND stop_requested=0 AND lease_until_ms<=?
   AND error_code<>?
   AND plan_json LIKE '%"risk_level"%'
   AND plan_json LIKE '%L3%'
   AND (SELECT COUNT(*) FROM agent_l3_review_votes v
        WHERE v.task_id=agent_tasks.task_id
          AND v.plan_hash=agent_tasks.plan_hash)<4
 ORDER BY updated_at_ms ASC,task_id ASC LIMIT 1`,
			biz.TaskStateCreated, biz.TaskStateWaitingReview,
			nowMS, "L3_REVIEW_APPROVED_AWAITING_HUMAN_CONFIRMATION")
		if errors.Is(err, sql.ErrNoRows) {
			_ = tx.Rollback()
			return nil, biz.ErrNoWork
		}
		if err != nil {
			_ = tx.Rollback()
			return nil, err
		}
		result, err := tx.ExecContext(ctx, `UPDATE agent_tasks
 SET lease_owner=?,lease_until_ms=?,updated_at_ms=?,row_version=row_version+1
 WHERE task_id=? AND row_version=? AND stop_requested=0`,
			worker, leaseUntilMS, nowMS, row.TaskID, row.RowVersion)
		if err != nil {
			_ = tx.Rollback()
			return nil, err
		}
		affected, err := result.RowsAffected()
		if err != nil {
			_ = tx.Rollback()
			return nil, err
		}
		if affected == 0 {
			_ = tx.Rollback()
			continue
		}
		if err := tx.Commit(); err != nil {
			return nil, err
		}
		row.LeaseOwner, row.LeaseUntilMS = worker, leaseUntilMS
		row.RowVersion++
		row.UpdatedAtMS = nowMS
		return row.dto()
	}
	return nil, biz.ErrNoWork
}
