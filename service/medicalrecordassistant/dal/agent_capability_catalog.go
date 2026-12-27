package dal

import (
	"context"
	"encoding/json"

	"github.com/jmoiron/sqlx"
	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordassistant/biz"
)

type agentCapabilityVersionRow struct {
	CapabilityID          string `db:"capability_id"`
	CapabilityVersion     int64  `db:"capability_version"`
	DisplayName           string `db:"display_name"`
	Description           string `db:"description"`
	ActorRolesJSON        []byte `db:"actor_roles_json"`
	InputSchemaJSON       []byte `db:"input_schema_json"`
	OutputSchemaJSON      []byte `db:"output_schema_json"`
	PreconditionsJSON     []byte `db:"preconditions_json"`
	RiskLevel             string `db:"risk_level"`
	RiskRulesJSON         []byte `db:"risk_rules_json"`
	Reversible            bool   `db:"reversible"`
	DefaultReviewRequired bool   `db:"default_review_required"`
	IdempotencyScope      string `db:"idempotency_scope"`
	State                 string `db:"state"`
	UnavailableReason     string `db:"unavailable_reason"`
	ReviewID              string `db:"review_id"`
	ReviewedBy            string `db:"reviewed_by"`
	ReviewedAtMS          int64  `db:"reviewed_at_ms"`
	PublishedBy           string `db:"published_by"`
	PublishedAtMS         int64  `db:"published_at_ms"`
	EffectiveFromMS       int64  `db:"effective_from_ms"`
	EffectiveUntilMS      int64  `db:"effective_until_ms"`
	ChangeReason          string `db:"change_reason"`
	RowVersion            int64  `db:"row_version"`
}

func (r agentCapabilityVersionRow) domain() (*biz.AgentCapabilityVersion, error) {
	var roles []string
	if err := json.Unmarshal(r.ActorRolesJSON, &roles); err != nil {
		return nil, err
	}
	return &biz.AgentCapabilityVersion{
		CapabilityID: r.CapabilityID, CapabilityVersion: r.CapabilityVersion,
		DisplayName: r.DisplayName, Description: r.Description,
		ActorRoles: roles, InputSchemaJSON: string(r.InputSchemaJSON),
		OutputSchemaJSON:  string(r.OutputSchemaJSON),
		PreconditionsJSON: string(r.PreconditionsJSON),
		RiskLevel:         r.RiskLevel, RiskRulesJSON: string(r.RiskRulesJSON),
		Reversible:            r.Reversible,
		DefaultReviewRequired: r.DefaultReviewRequired,
		IdempotencyScope:      r.IdempotencyScope, State: r.State,
		UnavailableReason: r.UnavailableReason, ReviewID: r.ReviewID,
		ReviewedBy: r.ReviewedBy, ReviewedAtMS: r.ReviewedAtMS,
		PublishedBy: r.PublishedBy, PublishedAtMS: r.PublishedAtMS,
		EffectiveFromMS:  r.EffectiveFromMS,
		EffectiveUntilMS: r.EffectiveUntilMS,
		ChangeReason:     r.ChangeReason, RowVersion: r.RowVersion,
	}, nil
}

func (s *Store) ListAgentCapabilityVersions(
	ctx context.Context,
) ([]*biz.AgentCapabilityVersion, error) {
	const query = `SELECT capability_id,capability_version,display_name,description,
 actor_roles_json,input_schema_json,output_schema_json,preconditions_json,risk_level,
 risk_rules_json,reversible,default_review_required,idempotency_scope,state,
 unavailable_reason,review_id,reviewed_by,reviewed_at_ms,published_by,published_at_ms,
 effective_from_ms,effective_until_ms,change_reason,row_version
 FROM agent_capability_versions
 ORDER BY capability_id ASC,capability_version DESC`
	var rows []agentCapabilityVersionRow
	if err := sqlx.SelectContext(ctx, s.db, &rows, query); err != nil {
		return nil, err
	}
	out := make([]*biz.AgentCapabilityVersion, 0, len(rows))
	for _, row := range rows {
		item, err := row.domain()
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, nil
}
