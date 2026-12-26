package dal

import (
	"context"

	"github.com/jmoiron/sqlx"
	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordassistant/biz"
)

func (s *Store) ListAgentNursingTaskLoad(
	ctx context.Context, wardID, nurseStationID, assignedStaffID string,
	atMS int64, limit int32,
) ([]*biz.AgentNursingTaskLoad, error) {
	query := `SELECT ward_id,nurse_station_id,assigned_staff_id,status,
 COUNT(*) AS task_count,
 COALESCE(SUM(CASE WHEN due_at_ms<? THEN 1 ELSE 0 END),0) AS overdue_count,
 COALESCE(SUM(CASE WHEN due_at_ms>=? AND due_at_ms<=? THEN 1 ELSE 0 END),0)
   AS due_within_15_min,
 COALESCE(SUM(CASE WHEN due_at_ms>? AND due_at_ms<=? THEN 1 ELSE 0 END),0)
   AS due_within_60_min,
 COALESCE(SUM(CASE WHEN due_at_ms>? THEN 1 ELSE 0 END),0) AS due_later_count,
 COALESCE(MAX(row_version),0) AS max_version,
 COALESCE(MAX(updated_at_ms),0) AS last_updated_at_ms
 FROM nursing_tasks
 WHERE ward_id=? AND nurse_station_id=?
   AND status IN ('PENDING','IN_PROGRESS')`
	due15 := atMS + 15*60*1000
	due60 := atMS + 60*60*1000
	args := []any{atMS, atMS, due15, due15, due60, due60, wardID, nurseStationID}
	if assignedStaffID != "" {
		query += " AND assigned_staff_id=?"
		args = append(args, assignedStaffID)
	}
	query += ` GROUP BY ward_id,nurse_station_id,assigned_staff_id,status
 ORDER BY nurse_station_id,assigned_staff_id,status LIMIT ?`
	args = append(args, limit)
	rows := []struct {
		WardID          string `db:"ward_id"`
		NurseStationID  string `db:"nurse_station_id"`
		AssignedStaffID string `db:"assigned_staff_id"`
		Status          string `db:"status"`
		TaskCount       int64  `db:"task_count"`
		OverdueCount    int64  `db:"overdue_count"`
		DueWithin15Min  int64  `db:"due_within_15_min"`
		DueWithin60Min  int64  `db:"due_within_60_min"`
		DueLaterCount   int64  `db:"due_later_count"`
		MaxVersion      int64  `db:"max_version"`
		LastUpdatedAtMS int64  `db:"last_updated_at_ms"`
	}{}
	if err := sqlx.SelectContext(ctx, s.db, &rows, query, args...); err != nil {
		return nil, err
	}
	out := make([]*biz.AgentNursingTaskLoad, 0, len(rows))
	for _, row := range rows {
		out = append(out, &biz.AgentNursingTaskLoad{
			WardID: row.WardID, NurseStationID: row.NurseStationID,
			AssignedStaffID: row.AssignedStaffID, Status: row.Status,
			Count: row.TaskCount, OverdueCount: row.OverdueCount,
			DueWithin15Min: row.DueWithin15Min,
			DueWithin60Min: row.DueWithin60Min,
			DueLaterCount:  row.DueLaterCount, Version: row.MaxVersion,
			LastUpdatedAtMS: row.LastUpdatedAtMS,
		})
	}
	return out, nil
}
