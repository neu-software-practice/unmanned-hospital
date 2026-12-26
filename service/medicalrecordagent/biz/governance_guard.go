package biz

import (
	"context"
	"strings"
)

func (s *Service) governanceStillCurrent(
	ctx context.Context, task *Task, nowMS int64,
) (bool, error) {
	if task == nil || task.Plan == nil ||
		task.Plan.Governance == nil ||
		len(task.Plan.Steps) == 0 ||
		strings.HasPrefix(task.Plan.Steps[0].CapabilityID, "shadow.") {
		return true, nil
	}
	catalog, ok := s.catalog.(GovernedCapabilityCatalog)
	if !ok || task.Plan.Governance.GovernanceID == "" {
		return false, ErrCapabilityUnavailable
	}
	binding := task.Plan.Governance
	step := task.Plan.Steps[0]
	resolved, err := catalog.ResolveAgentGovernedCapability(
		ctx, GovernedCapabilityResolutionQuery{
			CapabilityID:      step.CapabilityID,
			CapabilityVersion: int64(step.CapabilityVer),
			ActorRole:         "AGENT",
			HospitalID:        task.Actor.HospitalID,
			CampusID:          binding.CampusID,
			DepartmentID:      task.Actor.DepartmentID,
			WardID:            task.Actor.WardID,
			NurseStationID:    task.Actor.NurseStationID,
			ShiftID:           binding.ShiftID, ModelName: binding.ModelName,
			PromptVersion:  binding.PromptVersion,
			CatalogVersion: binding.CatalogVersion,
			PolicyVersion:  binding.PolicyVersion,
		},
	)
	if err != nil {
		return false, err
	}
	if !resolved.Enabled ||
		resolved.GovernanceID != binding.GovernanceID ||
		resolved.GovernanceVersion != binding.Version {
		return false, nil
	}
	return true, nil
}

func (s *Service) cancelTaskForGovernance(
	ctx context.Context, task *Task, nowMS int64,
) {
	task.State = TaskStateCancelled
	task.StopRequested = true
	task.ErrorCode = "GOVERNANCE_STOPPED_OR_CHANGED"
	task.LeaseOwner = ""
	task.LeaseUntilMS = 0
	task.UpdatedAtMS = nowMS
	_, _ = s.store.SaveTask(ctx, task, task.Version)
	_ = s.store.AppendAudit(ctx, AuditEvent{
		EntityType: "task", EntityID: task.TaskID,
		Action:          "TASK_CANCELLED_BY_GOVERNANCE",
		ActorID:         "SYSTEM_GOVERNANCE_GUARD",
		AuthorizationID: task.AuthorizationID,
		PayloadJSON: mustJSON(map[string]any{
			"governance_id":      task.Plan.Governance.GovernanceID,
			"governance_version": task.Plan.Governance.Version,
			"error_code":         task.ErrorCode,
		}), CreatedAtMS: nowMS,
	})
}

func (s *Service) cancelTaskIfGovernanceChanged(
	ctx context.Context, task *Task, nowMS int64,
) bool {
	current, err := s.governanceStillCurrent(ctx, task, nowMS)
	if err == nil && current {
		return false
	}
	s.cancelTaskForGovernance(ctx, task, nowMS)
	return true
}
