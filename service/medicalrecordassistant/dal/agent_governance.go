package dal

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/jmoiron/sqlx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/dbx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordassistant/biz"
)

type agentGovernanceRow struct {
	GovernanceID       string `db:"governance_id"`
	CapabilityID       string `db:"capability_id"`
	CapabilityVersion  int64  `db:"capability_version"`
	HospitalID         string `db:"hospital_id"`
	CampusID           string `db:"campus_id"`
	DepartmentID       string `db:"department_id"`
	WardID             string `db:"ward_id"`
	NurseStationID     string `db:"nurse_station_id"`
	ShiftScope         string `db:"shift_scope"`
	DataFieldsJSON     []byte `db:"data_fields_json"`
	ModelName          string `db:"model_name"`
	PromptVersion      string `db:"prompt_version"`
	CatalogVersion     string `db:"catalog_version"`
	PolicyVersion      string `db:"policy_version"`
	RiskLevel          string `db:"risk_level"`
	State              string `db:"state"`
	ResponsibleActorID string `db:"responsible_actor_id"`
	CreatedBy          string `db:"created_by"`
	EffectiveFromMS    int64  `db:"effective_from_ms"`
	ExpiresAtMS        int64  `db:"expires_at_ms"`
	ReviewAtMS         int64  `db:"review_at_ms"`
	MetricsJSON        []byte `db:"metrics_json"`
	StopThresholdsJSON []byte `db:"stop_thresholds_json"`
	RequestID          string `db:"request_id"`
	CreatedAtMS        int64  `db:"created_at_ms"`
	UpdatedAtMS        int64  `db:"updated_at_ms"`
	RowVersion         int64  `db:"row_version"`
}

func (r agentGovernanceRow) dto() (*biz.AgentCapabilityGovernance, error) {
	var fields []string
	if err := json.Unmarshal(r.DataFieldsJSON, &fields); err != nil {
		return nil, err
	}
	return &biz.AgentCapabilityGovernance{
		GovernanceID: r.GovernanceID, CapabilityID: r.CapabilityID,
		CapabilityVersion: r.CapabilityVersion,
		HospitalID:        r.HospitalID, CampusID: r.CampusID,
		DepartmentID: r.DepartmentID, WardID: r.WardID,
		NurseStationID: r.NurseStationID, ShiftScope: r.ShiftScope,
		DataFields: fields, ModelName: r.ModelName,
		PromptVersion: r.PromptVersion, CatalogVersion: r.CatalogVersion,
		PolicyVersion: r.PolicyVersion, RiskLevel: r.RiskLevel,
		State: r.State, ResponsibleActorID: r.ResponsibleActorID,
		CreatedBy: r.CreatedBy, EffectiveFromMS: r.EffectiveFromMS,
		ExpiresAtMS: r.ExpiresAtMS, ReviewAtMS: r.ReviewAtMS,
		MetricsJSON:        string(r.MetricsJSON),
		StopThresholdsJSON: string(r.StopThresholdsJSON),
		RequestID:          r.RequestID, CreatedAtMS: r.CreatedAtMS,
		UpdatedAtMS: r.UpdatedAtMS, Version: r.RowVersion,
	}, nil
}

const agentGovernanceSelect = `SELECT governance_id,capability_id,
 capability_version,hospital_id,campus_id,department_id,ward_id,nurse_station_id,
 shift_scope,data_fields_json,model_name,prompt_version,catalog_version,policy_version,
 risk_level,state,responsible_actor_id,created_by,effective_from_ms,expires_at_ms,
 review_at_ms,metrics_json,stop_thresholds_json,request_id,created_at_ms,updated_at_ms,
 row_version FROM agent_capability_governance`

func (s *Store) CreateAgentGovernance(
	ctx context.Context, item *biz.AgentCapabilityGovernance,
) (*biz.AgentCapabilityGovernance, error) {
	if existing, err := s.governanceByRequest(ctx, item.RequestID); err == nil {
		return existing, nil
	} else if !errors.Is(err, errno.ErrNotFound) {
		return nil, err
	}
	fieldsJSON, err := json.Marshal(item.DataFields)
	if err != nil {
		return nil, err
	}
	err = dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO agent_capability_governance
 (governance_id,capability_id,capability_version,hospital_id,campus_id,department_id,
 ward_id,nurse_station_id,shift_scope,data_fields_json,model_name,prompt_version,
 catalog_version,policy_version,risk_level,state,responsible_actor_id,created_by,
 effective_from_ms,expires_at_ms,review_at_ms,metrics_json,stop_thresholds_json,
 request_id,created_at_ms,updated_at_ms,row_version)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			item.GovernanceID, item.CapabilityID, item.CapabilityVersion,
			item.HospitalID, item.CampusID, item.DepartmentID,
			item.WardID, item.NurseStationID, item.ShiftScope,
			fieldsJSON, item.ModelName, item.PromptVersion,
			item.CatalogVersion, item.PolicyVersion, item.RiskLevel,
			item.State, item.ResponsibleActorID, item.CreatedBy,
			item.EffectiveFromMS, item.ExpiresAtMS, item.ReviewAtMS,
			[]byte(item.MetricsJSON), []byte(item.StopThresholdsJSON),
			item.RequestID, item.CreatedAtMS, item.UpdatedAtMS, item.Version,
		); err != nil {
			return err
		}
		return s.audit(
			ctx, tx, item.CreatedBy, "AGENT_GOVERNANCE_CREATE",
			"agent_capability_governance", item.GovernanceID, item.RequestID,
			map[string]any{
				"capability_id":      item.CapabilityID,
				"capability_version": item.CapabilityVersion,
				"hospital_id":        item.HospitalID, "ward_id": item.WardID,
				"state": item.State,
			}, item.CreatedAtMS,
		)
	})
	if err != nil {
		return nil, err
	}
	return s.GetAgentGovernance(ctx, item.GovernanceID)
}

func (s *Store) governanceByRequest(
	ctx context.Context, requestID string,
) (*biz.AgentCapabilityGovernance, error) {
	var row agentGovernanceRow
	if err := sqlx.GetContext(
		ctx, s.db, &row, agentGovernanceSelect+" WHERE request_id=?",
		requestID,
	); err != nil {
		return nil, notFound(err)
	}
	item, err := row.dto()
	if err != nil {
		return nil, err
	}
	approvals, err := s.governanceApprovals(ctx, item.GovernanceID)
	if err != nil {
		return nil, err
	}
	item.Approvals = approvals
	return item, nil
}

func (s *Store) GetAgentGovernance(
	ctx context.Context, id string,
) (*biz.AgentCapabilityGovernance, error) {
	var row agentGovernanceRow
	if err := sqlx.GetContext(
		ctx, s.db, &row, agentGovernanceSelect+" WHERE governance_id=?", id,
	); err != nil {
		return nil, notFound(err)
	}
	item, err := row.dto()
	if err != nil {
		return nil, err
	}
	approvals, err := s.governanceApprovals(ctx, id)
	if err != nil {
		return nil, err
	}
	item.Approvals = approvals
	return item, nil
}

func (s *Store) ListAgentGovernance(
	ctx context.Context, filter biz.AgentGovernanceFilter,
) ([]*biz.AgentCapabilityGovernance, error) {
	query := agentGovernanceSelect + " WHERE 1=1"
	args := []any{}
	if filter.CapabilityID != "" {
		query += " AND capability_id=?"
		args = append(args, filter.CapabilityID)
	}
	if filter.HospitalID != "" {
		query += " AND hospital_id=?"
		args = append(args, filter.HospitalID)
	}
	if filter.State != "" {
		query += " AND state=?"
		args = append(args, filter.State)
	}
	limit := filter.Limit
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	query += " ORDER BY created_at_ms DESC,governance_id DESC LIMIT ? OFFSET ?"
	args = append(args, limit, max(filter.Offset, 0))
	var rows []agentGovernanceRow
	if err := sqlx.SelectContext(ctx, s.db, &rows, query, args...); err != nil {
		return nil, err
	}
	out := make([]*biz.AgentCapabilityGovernance, 0, len(rows))
	for _, row := range rows {
		item, err := row.dto()
		if err != nil {
			return nil, err
		}
		approvals, err := s.governanceApprovals(ctx, item.GovernanceID)
		if err != nil {
			return nil, err
		}
		item.Approvals = approvals
		out = append(out, item)
	}
	return out, nil
}

func (s *Store) governanceApprovals(
	ctx context.Context, governanceID string,
) ([]*biz.AgentGovernanceApproval, error) {
	var rows []struct {
		GovernanceID string `db:"governance_id"`
		Domain       string `db:"domain"`
		ReviewerID   string `db:"reviewer_id"`
		Decision     string `db:"decision"`
		EvidenceHash string `db:"evidence_hash"`
		Reason       string `db:"reason"`
		RequestID    string `db:"request_id"`
		ReviewedAtMS int64  `db:"reviewed_at_ms"`
		RowVersion   int64  `db:"row_version"`
	}
	if err := sqlx.SelectContext(ctx, s.db, &rows, `SELECT governance_id,domain,
 reviewer_id,decision,evidence_hash,reason,request_id,reviewed_at_ms,row_version
 FROM agent_governance_approvals WHERE governance_id=? ORDER BY domain`,
		governanceID); err != nil {
		return nil, err
	}
	out := make([]*biz.AgentGovernanceApproval, 0, len(rows))
	for _, row := range rows {
		out = append(out, &biz.AgentGovernanceApproval{
			GovernanceID: row.GovernanceID, Domain: row.Domain,
			ReviewerID: row.ReviewerID, Decision: row.Decision,
			EvidenceHash: row.EvidenceHash, Reason: row.Reason,
			RequestID: row.RequestID, ReviewedAtMS: row.ReviewedAtMS,
			Version: row.RowVersion,
		})
	}
	return out, nil
}

func (s *Store) SaveAgentGovernanceApproval(
	ctx context.Context, approval *biz.AgentGovernanceApproval,
) (*biz.AgentGovernanceApproval, error) {
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		var existing int64
		err := tx.GetContext(ctx, &existing, `SELECT row_version
 FROM agent_governance_approvals WHERE governance_id=? AND domain=?`,
			approval.GovernanceID, approval.Domain)
		if errors.Is(err, sql.ErrNoRows) {
			_, err = tx.ExecContext(ctx, `INSERT INTO agent_governance_approvals
 (governance_id,domain,reviewer_id,decision,evidence_hash,reason,request_id,
 reviewed_at_ms,row_version) VALUES(?,?,?,?,?,?,?,?,1)`,
				approval.GovernanceID, approval.Domain, approval.ReviewerID,
				approval.Decision, approval.EvidenceHash, approval.Reason,
				approval.RequestID, approval.ReviewedAtMS)
		} else if err == nil {
			_, err = tx.ExecContext(ctx, `UPDATE agent_governance_approvals SET
 reviewer_id=?,decision=?,evidence_hash=?,reason=?,request_id=?,reviewed_at_ms=?,
 row_version=row_version+1 WHERE governance_id=? AND domain=?`,
				approval.ReviewerID, approval.Decision, approval.EvidenceHash,
				approval.Reason, approval.RequestID, approval.ReviewedAtMS,
				approval.GovernanceID, approval.Domain)
		}
		if err != nil {
			return err
		}
		return s.audit(
			ctx, tx, approval.ReviewerID, "AGENT_GOVERNANCE_APPROVAL",
			"agent_capability_governance", approval.GovernanceID,
			approval.RequestID, map[string]any{
				"domain": approval.Domain, "decision": approval.Decision,
				"evidence_hash": approval.EvidenceHash,
			}, approval.ReviewedAtMS,
		)
	})
	if err != nil {
		return nil, err
	}
	approvals, err := s.governanceApprovals(ctx, approval.GovernanceID)
	if err != nil {
		return nil, err
	}
	for _, item := range approvals {
		if item.Domain == approval.Domain {
			return item, nil
		}
	}
	return nil, errno.ErrNotFound
}

func (s *Store) SaveAgentGovernance(
	ctx context.Context, item *biz.AgentCapabilityGovernance, expectedVersion int64,
) (*biz.AgentCapabilityGovernance, error) {
	actorID := item.UpdatedBy
	if actorID == "" {
		actorID = "SYSTEM_GOVERNANCE"
	}
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		result, err := tx.ExecContext(ctx, `UPDATE agent_capability_governance
 SET state=?,updated_at_ms=?,row_version=row_version+1
 WHERE governance_id=? AND row_version=?`,
			item.State, item.UpdatedAtMS, item.GovernanceID, expectedVersion)
		if err != nil {
			return err
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if affected != 1 {
			return errno.ErrSessionBusy.WithMsg("governance version conflict")
		}
		return s.audit(
			ctx, tx, actorID, "AGENT_GOVERNANCE_STATE_CHANGE",
			"agent_capability_governance", item.GovernanceID, "",
			map[string]any{
				"state": item.State, "version": expectedVersion + 1,
			}, item.UpdatedAtMS,
		)
	})
	if err != nil {
		return nil, err
	}
	return s.GetAgentGovernance(ctx, item.GovernanceID)
}
