package biz

import (
	"context"
	"encoding/json"
	"strings"
)

type ShadowComparisonInput struct {
	Actor         Actor
	TaskID        string
	HumanEligible bool
	HumanFactHash string
	Reason        string
	RequestID     string
}

type ShadowComparisonResult struct {
	TaskID         string `json:"task_id"`
	GovernanceID   string `json:"governance_id"`
	ShadowEligible bool   `json:"shadow_eligible"`
	HumanEligible  bool   `json:"human_eligible"`
	Matched        bool   `json:"matched"`
	HumanFactHash  string `json:"human_fact_hash"`
	ComparedAtMS   int64  `json:"compared_at_ms"`
}

func (s *Service) CompareAgentShadow(
	ctx context.Context, input ShadowComparisonInput,
) (*ShadowComparisonResult, error) {
	if s.store == nil || input.Actor.Role != "ADMIN" ||
		!validAgentText(input.Actor.ID, 128) ||
		!validAgentText(input.TaskID, 64) ||
		!validAgentText(input.HumanFactHash, 128) ||
		!validAgentText(input.Reason, 1000) ||
		!validAgentText(input.RequestID, 128) {
		return nil, ErrForbidden
	}
	task, err := s.store.GetTask(ctx, input.TaskID)
	if err != nil {
		return nil, err
	}
	if task == nil || task.State != TaskStateCompleted ||
		task.Plan == nil || len(task.Plan.Steps) == 0 ||
		!strings.HasPrefix(
			task.Plan.Steps[0].CapabilityID, "shadow.",
		) || task.Plan.Governance == nil {
		return nil, ErrForbidden
	}
	var shadow struct {
		Eligible bool `json:"eligible"`
	}
	if err := json.Unmarshal([]byte(task.Result.Output), &shadow); err != nil {
		return nil, ErrCapabilityUnavailable
	}
	nowMS := s.now().UnixMilli()
	result := &ShadowComparisonResult{
		TaskID:         task.TaskID,
		GovernanceID:   task.Plan.Governance.GovernanceID,
		ShadowEligible: shadow.Eligible,
		HumanEligible:  input.HumanEligible,
		Matched:        shadow.Eligible == input.HumanEligible,
		HumanFactHash:  input.HumanFactHash, ComparedAtMS: nowMS,
	}
	_ = s.store.AppendAudit(ctx, AuditEvent{
		EntityType: "shadow_task", EntityID: task.TaskID,
		Action: "PILOT_SHADOW_COMPARED", ActorID: input.Actor.ID,
		AuthorizationID: task.AuthorizationID,
		PayloadJSON: mustJSON(map[string]any{
			"governance_id":   result.GovernanceID,
			"shadow_eligible": shadow.Eligible,
			"human_eligible":  input.HumanEligible,
			"matched":         result.Matched,
			"human_fact_hash": input.HumanFactHash,
			"reason":          strings.TrimSpace(input.Reason),
			"request_id":      input.RequestID,
		}), CreatedAtMS: nowMS,
	})
	s.recordPilotMetric(ctx, task, "shadow_comparisons")
	if !result.Matched {
		s.recordPilotMetric(ctx, task, "shadow_mismatches")
	}
	return result, nil
}
