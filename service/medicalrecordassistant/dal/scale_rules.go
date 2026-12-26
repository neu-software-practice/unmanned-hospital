package dal

import (
	"context"
	"errors"

	"github.com/jmoiron/sqlx"
	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/dbx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type scaleRuleRow struct {
	RuleID      string `db:"rule_id"`
	ScaleType   string `db:"scale_type"`
	Version     string `db:"version"`
	Status      string `db:"status"`
	ConfigJSON  []byte `db:"config_json"`
	ConfigHash  string `db:"config_hash"`
	CreatedBy   string `db:"created_by"`
	CreatedAtMs int64  `db:"created_at_ms"`
	RetiredBy   string `db:"retired_by"`
	RetiredAtMs int64  `db:"retired_at_ms"`
}

func (r scaleRuleRow) dto() *mra.InpatientScaleRuleDTO {
	return &mra.InpatientScaleRuleDTO{
		RuleId: r.RuleID, ScaleType: r.ScaleType, Version: r.Version,
		Status: r.Status, ConfigJson: string(r.ConfigJSON),
		ConfigHash: r.ConfigHash, CreatedBy: r.CreatedBy,
		CreatedAtMs: r.CreatedAtMs, RetiredBy: r.RetiredBy,
		RetiredAtMs: r.RetiredAtMs,
	}
}

const scaleRuleSelect = `SELECT rule_id,scale_type,version,status,config_json,
 config_hash,created_by,created_at_ms,retired_by,retired_at_ms FROM inpatient_scale_rules`

func (s *Store) CreateInpatientScaleRule(
	ctx context.Context, item *mra.InpatientScaleRuleDTO, actorID, requestID string,
) (*mra.InpatientScaleRuleDTO, error) {
	if existing, err := s.scaleRuleByRequest(ctx, requestID); err == nil {
		return existing, nil
	} else if !errors.Is(err, errno.ErrNotFound) {
		return nil, err
	}
	now := s.now().UnixMilli()
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO inpatient_scale_rules
 (rule_id,scale_type,version,status,config_json,config_hash,created_by,
 created_at_ms,retired_by,retired_at_ms,request_id)
 VALUES(?,?,?, 'PUBLISHED',?,?,?,?, '',0,?)`,
			item.RuleId, item.ScaleType, item.Version, []byte(item.ConfigJson),
			item.ConfigHash, actorID, now, requestID); err != nil {
			return duplicateConflict(err, "scale rule version already exists or request was applied")
		}
		return s.audit(ctx, tx, actorID, "INPATIENT_SCALE_RULE_CREATE", "scale_rule",
			item.RuleId, requestID, map[string]any{
				"scale_type": item.ScaleType, "version": item.Version,
				"config_hash": item.ConfigHash,
			}, now)
	})
	if err != nil {
		if existing, requestErr := s.scaleRuleByRequest(ctx, requestID); requestErr == nil {
			return existing, nil
		}
		return nil, err
	}
	return s.GetInpatientScaleRule(ctx, item.RuleId)
}

func (s *Store) scaleRuleByRequest(
	ctx context.Context, requestID string,
) (*mra.InpatientScaleRuleDTO, error) {
	var row scaleRuleRow
	if err := sqlx.GetContext(ctx, s.db, &row, scaleRuleSelect+" WHERE request_id=?",
		requestID); err != nil {
		return nil, notFound(err)
	}
	return row.dto(), nil
}

func (s *Store) GetInpatientScaleRule(
	ctx context.Context, ruleID string,
) (*mra.InpatientScaleRuleDTO, error) {
	var row scaleRuleRow
	if err := sqlx.GetContext(ctx, s.db, &row, scaleRuleSelect+" WHERE rule_id=?",
		ruleID); err != nil {
		return nil, notFound(err)
	}
	return row.dto(), nil
}

func (s *Store) GetActiveInpatientScaleRule(
	ctx context.Context, scaleType, version string,
) (*mra.InpatientScaleRuleDTO, error) {
	var row scaleRuleRow
	if err := sqlx.GetContext(ctx, s.db, &row, scaleRuleSelect+
		" WHERE scale_type=? AND version=? AND status='PUBLISHED'",
		scaleType, version); err != nil {
		return nil, notFound(err)
	}
	return row.dto(), nil
}

func (s *Store) RetireInpatientScaleRule(
	ctx context.Context, ruleID, reason, actorID, requestID string,
) (*mra.InpatientScaleRuleDTO, error) {
	now := s.now().UnixMilli()
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		var row scaleRuleRow
		if err := sqlx.GetContext(ctx, tx, &row, scaleRuleSelect+
			" WHERE rule_id=? FOR UPDATE", ruleID); err != nil {
			return notFound(err)
		}
		if row.Status == "RETIRED" {
			return nil
		}
		if _, err := tx.ExecContext(ctx, `UPDATE inpatient_scale_rules
 SET status='RETIRED',retired_by=?,retired_at_ms=? WHERE rule_id=?`,
			actorID, now, ruleID); err != nil {
			return err
		}
		return s.audit(ctx, tx, actorID, "INPATIENT_SCALE_RULE_RETIRE", "scale_rule",
			ruleID, requestID, map[string]any{
				"scale_type": row.ScaleType, "version": row.Version, "reason": reason,
			}, now)
	})
	if err != nil {
		return nil, err
	}
	return s.GetInpatientScaleRule(ctx, ruleID)
}

func (s *Store) ListInpatientScaleRules(
	ctx context.Context, scaleType string, includeRetired bool,
	limit, offset int32,
) ([]*mra.InpatientScaleRuleDTO, error) {
	query := scaleRuleSelect + " WHERE 1=1"
	args := []any{}
	if scaleType != "" {
		query += " AND scale_type=?"
		args = append(args, scaleType)
	}
	if !includeRetired {
		query += " AND status='PUBLISHED'"
	}
	query += " ORDER BY scale_type,created_at_ms DESC,rule_id DESC LIMIT ? OFFSET ?"
	args = append(args, limit, offset)
	var rows []scaleRuleRow
	if err := sqlx.SelectContext(ctx, s.db, &rows, query, args...); err != nil {
		return nil, err
	}
	out := make([]*mra.InpatientScaleRuleDTO, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.dto())
	}
	return out, nil
}
