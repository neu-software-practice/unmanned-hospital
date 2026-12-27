package dal

import (
	"context"
	"database/sql"
	"errors"

	"github.com/jmoiron/sqlx"
	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordagent/biz"
)

func (s *Store) SaveEmergencyStop(
	ctx context.Context, item *biz.EmergencyStop,
) (*biz.EmergencyStop, error) {
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	var version int64
	err = tx.GetContext(ctx, &version, `SELECT row_version
 FROM agent_emergency_stops WHERE stop_id=?`, item.StopID)
	if errors.Is(err, sql.ErrNoRows) {
		_, err = tx.ExecContext(ctx, `INSERT INTO agent_emergency_stops
 (stop_id,scope_type,scope_id,hospital_id,capability_id,authorization_id,task_id,
 state,reason,set_by,set_at_ms,cleared_by,cleared_at_ms,request_id,row_version)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,1)`,
			item.StopID, item.ScopeType, item.ScopeID, item.HospitalID,
			item.CapabilityID, item.AuthorizationID, item.TaskID,
			item.State, item.Reason, item.SetBy, item.SetAtMS,
			item.ClearedBy, item.ClearedAtMS, item.RequestID)
	} else if err == nil {
		_, err = tx.ExecContext(ctx, `UPDATE agent_emergency_stops
 SET state=?,reason=?,cleared_by=?,cleared_at_ms=?,row_version=row_version+1
 WHERE stop_id=? AND row_version=?`,
			item.State, item.Reason, item.ClearedBy, item.ClearedAtMS,
			item.StopID, version)
	}
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	var stored biz.EmergencyStop
	if err := sqlx.GetContext(ctx, s.db, &stored, `SELECT stop_id,scope_type,
 scope_id,hospital_id,capability_id,authorization_id,task_id,state,reason,set_by,
 set_at_ms,cleared_by,cleared_at_ms,request_id,row_version
 FROM agent_emergency_stops WHERE stop_id=?`, item.StopID); err != nil {
		return nil, err
	}
	return &stored, nil
}

func (s *Store) GetActiveEmergencyStops(
	ctx context.Context, scope biz.EmergencyStopContext,
) ([]*biz.EmergencyStop, error) {
	if scope.HospitalID == "" {
		return []*biz.EmergencyStop{}, nil
	}
	const query = `SELECT stop_id,scope_type,scope_id,hospital_id,capability_id,
 authorization_id,task_id,state,reason,set_by,set_at_ms,cleared_by,
 cleared_at_ms,request_id,row_version
 FROM agent_emergency_stops
 WHERE state='ACTIVE' AND hospital_id=? AND (
   (scope_type='HOSPITAL' AND scope_id=?)
   OR (scope_type='CAPABILITY' AND capability_id=?)
   OR (scope_type='AUTHORIZATION' AND authorization_id=?)
   OR (scope_type='TASK' AND task_id=?)
 ) ORDER BY set_at_ms DESC,stop_id`
	var rows []*biz.EmergencyStop
	if err := sqlx.SelectContext(
		ctx, s.db, &rows, query, scope.HospitalID, scope.HospitalID,
		scope.CapabilityID, scope.AuthorizationID, scope.TaskID,
	); err != nil {
		return nil, err
	}
	return rows, nil
}

func (s *Store) IncrementPilotMetric(
	ctx context.Context, governanceID, metric string, atMS int64,
) error {
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var current int64
	err = tx.GetContext(ctx, &current, `SELECT metric_value
 FROM agent_pilot_metrics WHERE governance_id=? AND metric=?`,
		governanceID, metric)
	if errors.Is(err, sql.ErrNoRows) {
		_, err = tx.ExecContext(ctx, `INSERT INTO agent_pilot_metrics
 (governance_id,metric,metric_value,updated_at_ms) VALUES(?,?,1,?)`,
			governanceID, metric, atMS)
	} else if err == nil {
		_, err = tx.ExecContext(ctx, `UPDATE agent_pilot_metrics
 SET metric_value=metric_value+1,updated_at_ms=?
 WHERE governance_id=? AND metric=?`, atMS, governanceID, metric)
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) GetPilotMetric(
	ctx context.Context, governanceID, metric string,
) (int64, error) {
	var value int64
	if err := sqlx.GetContext(ctx, s.db, &value, `SELECT metric_value
 FROM agent_pilot_metrics WHERE governance_id=? AND metric=?`,
		governanceID, metric); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, nil
		}
		return 0, err
	}
	return value, nil
}
