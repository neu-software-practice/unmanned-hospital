package biz

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/neu-software-practice/unmanned-hospital/pkg/obs"
)

type EmergencyStopInput struct {
	Actor           Actor
	ScopeType       string
	ScopeID         string
	HospitalID      string
	CapabilityID    string
	AuthorizationID string
	TaskID          string
	Action          string
	Reason          string
	RequestID       string
}

type EmergencyStopResult struct {
	Stops         []*EmergencyStop `json:"stops"`
	AffectedTasks []*Task          `json:"affected_tasks"`
}

func (s *Service) SetEmergencyStop(
	ctx context.Context, input EmergencyStopInput,
) (*EmergencyStopResult, error) {
	if s.store == nil || input.Actor.Role != "ADMIN" ||
		!validAgentText(input.Actor.ID, 128) ||
		!validAgentText(input.ScopeID, 128) ||
		!validAgentText(input.Reason, 1000) ||
		!validAgentText(input.RequestID, 128) ||
		(input.Action != "STOP" && input.Action != "CLEAR") {
		return nil, ErrForbidden
	}
	scope, err := s.resolveEmergencyStopScope(ctx, input)
	if err != nil {
		return nil, err
	}
	active, err := s.authorityIsActive(
		ctx, input.Actor.ID, scope.HospitalID, "",
		"PILOT_CONTROL", "PILOT_EMERGENCY_"+input.Action,
	)
	if err != nil {
		return nil, err
	}
	if !active {
		return nil, ErrForbidden
	}
	nowMS := s.now().UnixMilli()
	if input.Action == "CLEAR" {
		activeStops, listErr := s.store.GetActiveEmergencyStops(
			ctx, scopeContext(scope),
		)
		if listErr != nil {
			return nil, listErr
		}
		cleared := make([]*EmergencyStop, 0)
		for _, stop := range activeStops {
			if stop.ScopeType != scope.ScopeType ||
				stop.ScopeID != scope.ScopeID {
				continue
			}
			stop.State = EmergencyStopCleared
			stop.ClearedBy = input.Actor.ID
			stop.ClearedAtMS = nowMS
			stop.Reason = strings.TrimSpace(input.Reason)
			saved, saveErr := s.store.SaveEmergencyStop(ctx, stop)
			if saveErr != nil {
				return nil, saveErr
			}
			cleared = append(cleared, saved)
		}
		_ = s.store.AppendAudit(ctx, AuditEvent{
			EntityType: "emergency_stop",
			EntityID:   scope.ScopeType + ":" + scope.ScopeID,
			Action:     "PILOT_EMERGENCY_STOP_CLEARED",
			ActorID:    input.Actor.ID,
			PayloadJSON: mustJSON(map[string]any{
				"scope_type": scope.ScopeType, "scope_id": scope.ScopeID,
				"cleared": len(cleared), "reason": input.Reason,
			}),
			CreatedAtMS: nowMS,
		})
		obs.AddMedicalRecordAgentOperation("emergency_stop", "CLEARED")
		return &EmergencyStopResult{Stops: cleared}, nil
	}
	stop := &EmergencyStop{
		StopID: s.newID("STOP_"), ScopeType: scope.ScopeType,
		ScopeID: scope.ScopeID, HospitalID: scope.HospitalID,
		CapabilityID:    scope.CapabilityID,
		AuthorizationID: scope.AuthorizationID, TaskID: scope.TaskID,
		State: EmergencyStopActive, Reason: strings.TrimSpace(input.Reason),
		SetBy: input.Actor.ID, SetAtMS: nowMS,
		RequestID: input.RequestID, Version: 1,
	}
	saved, err := s.store.SaveEmergencyStop(ctx, stop)
	if err != nil {
		return nil, err
	}
	affected, err := s.cancelTasksForEmergencyStop(
		ctx, saved, input.Actor.ID, nowMS,
	)
	if err != nil {
		return nil, err
	}
	_ = s.store.AppendAudit(ctx, AuditEvent{
		EntityType: "emergency_stop", EntityID: saved.StopID,
		Action: "PILOT_EMERGENCY_STOPPED", ActorID: input.Actor.ID,
		PayloadJSON: mustJSON(map[string]any{
			"scope_type": saved.ScopeType, "scope_id": saved.ScopeID,
			"hospital_id":      saved.HospitalID,
			"capability_id":    saved.CapabilityID,
			"authorization_id": saved.AuthorizationID,
			"task_id":          saved.TaskID, "affected_tasks": len(affected),
			"reason": saved.Reason,
		}),
		CreatedAtMS: nowMS,
	})
	obs.AddMedicalRecordAgentOperation("emergency_stop", saved.ScopeType)
	return &EmergencyStopResult{Stops: []*EmergencyStop{saved}, AffectedTasks: affected}, nil
}

func (s *Service) resolveEmergencyStopScope(
	ctx context.Context, input EmergencyStopInput,
) (EmergencyStop, error) {
	scope := EmergencyStop{
		ScopeType: input.ScopeType, ScopeID: input.ScopeID,
		HospitalID: input.HospitalID, CapabilityID: input.CapabilityID,
		AuthorizationID: input.AuthorizationID, TaskID: input.TaskID,
	}
	switch input.ScopeType {
	case EmergencyStopHospital:
		if scope.HospitalID == "" {
			scope.HospitalID = input.ScopeID
		}
		if scope.HospitalID == "" || scope.HospitalID != input.ScopeID {
			return scope, ErrForbidden
		}
	case EmergencyStopCapability:
		if scope.CapabilityID == "" {
			scope.CapabilityID = input.ScopeID
		}
		if scope.HospitalID == "" ||
			scope.CapabilityID != input.ScopeID {
			return scope, ErrForbidden
		}
	case EmergencyStopAuthorization:
		authorization, err := s.store.GetAuthorization(ctx, input.ScopeID)
		if err != nil {
			return scope, err
		}
		scope.HospitalID = authorization.HospitalID
		scope.AuthorizationID = authorization.AuthorizationID
	case EmergencyStopTask:
		task, err := s.store.GetTask(ctx, input.ScopeID)
		if err != nil {
			return scope, err
		}
		scope.HospitalID = task.Actor.HospitalID
		scope.TaskID = task.TaskID
		scope.AuthorizationID = task.AuthorizationID
		if task.Plan != nil && len(task.Plan.Steps) > 0 {
			scope.CapabilityID = task.Plan.Steps[0].CapabilityID
		}
		if scope.HospitalID == "" && task.AuthorizationID != "" {
			if authorization, getErr := s.store.GetAuthorization(
				ctx, task.AuthorizationID,
			); getErr == nil {
				scope.HospitalID = authorization.HospitalID
			}
		}
	default:
		return scope, ErrForbidden
	}
	if scope.HospitalID == "" {
		return scope, ErrForbidden
	}
	return scope, nil
}

func (s *Service) cancelTasksForEmergencyStop(
	ctx context.Context, stop *EmergencyStop, actorID string, nowMS int64,
) ([]*Task, error) {
	states := []string{
		TaskStateCreated, TaskStateWaitingReview, TaskStateWaitingHuman,
		TaskStateRunning,
	}
	affected := make([]*Task, 0)
	seen := map[string]struct{}{}
	for _, state := range states {
		tasks, err := s.store.ListTasks(ctx, TaskFilter{State: state, Limit: 100})
		if err != nil {
			return affected, err
		}
		for _, task := range tasks {
			if task == nil {
				continue
			}
			if _, duplicate := seen[task.TaskID]; duplicate ||
				!taskMatchesEmergencyStop(task, stop) {
				continue
			}
			seen[task.TaskID] = struct{}{}
			task.StopRequested = true
			task.ErrorCode = "EMERGENCY_STOPPED_" + stop.ScopeType
			if task.State != TaskStateRunning {
				task.State = TaskStateCancelled
				task.LeaseUntilMS = 0
			}
			task.UpdatedAtMS = nowMS
			saved, saveErr := s.store.SaveTask(ctx, task, task.Version)
			if saveErr != nil {
				return affected, saveErr
			}
			affected = append(affected, saved)
			_ = s.store.AppendAudit(ctx, AuditEvent{
				EntityType: "task", EntityID: task.TaskID,
				Action: "TASK_EMERGENCY_STOPPED", ActorID: actorID,
				AuthorizationID: task.AuthorizationID,
				PayloadJSON: mustJSON(map[string]any{
					"stop_id": stop.StopID, "scope_type": stop.ScopeType,
					"scope_id": stop.ScopeID, "reason": stop.Reason,
				}),
				CreatedAtMS: nowMS,
			})
		}
	}
	return affected, nil
}

func (s *Service) emergencyStopForTask(
	ctx context.Context, task *Task,
) (*EmergencyStop, error) {
	if s.store == nil || task == nil {
		return nil, nil
	}
	scope := EmergencyStopContext{
		HospitalID:      task.Actor.HospitalID,
		AuthorizationID: task.AuthorizationID,
		TaskID:          task.TaskID,
	}
	if scope.HospitalID == "" && task.AuthorizationID != "" {
		if authorization, err := s.store.GetAuthorization(
			ctx, task.AuthorizationID,
		); err == nil {
			scope.HospitalID = authorization.HospitalID
		}
	}
	if task.Plan != nil && len(task.Plan.Steps) > 0 {
		scope.CapabilityID = task.Plan.Steps[0].CapabilityID
	}
	stops, err := s.store.GetActiveEmergencyStops(ctx, scope)
	if err != nil || len(stops) == 0 {
		return nil, err
	}
	return stops[0], nil
}

func taskMatchesEmergencyStop(task *Task, stop *EmergencyStop) bool {
	if task == nil || stop == nil ||
		task.Actor.HospitalID != stop.HospitalID {
		return false
	}
	switch stop.ScopeType {
	case EmergencyStopHospital:
		return stop.ScopeID == stop.HospitalID
	case EmergencyStopCapability:
		if task.Plan == nil {
			return false
		}
		for _, step := range task.Plan.Steps {
			if step.CapabilityID == stop.CapabilityID {
				return true
			}
		}
	case EmergencyStopAuthorization:
		return task.AuthorizationID == stop.AuthorizationID
	case EmergencyStopTask:
		return task.TaskID == stop.TaskID
	}
	return false
}

func scopeContext(stop EmergencyStop) EmergencyStopContext {
	return EmergencyStopContext{
		HospitalID: stop.HospitalID, CapabilityID: stop.CapabilityID,
		AuthorizationID: stop.AuthorizationID, TaskID: stop.TaskID,
	}
}

func (s *Service) recordPilotMetric(
	ctx context.Context, task *Task, metric string,
) {
	if s.store == nil || task == nil || task.Plan == nil ||
		task.Plan.Governance == nil {
		return
	}
	binding := task.Plan.Governance
	nowMS := s.now().UnixMilli()
	if err := s.store.IncrementPilotMetric(
		ctx, binding.GovernanceID, metric, nowMS,
	); err != nil {
		return
	}
	thresholds := map[string]int64{}
	if json.Unmarshal(
		[]byte(binding.StopThresholdsJSON), &thresholds,
	) != nil {
		return
	}
	limit := thresholds[metric]
	if limit <= 0 {
		return
	}
	count, err := s.store.GetPilotMetric(
		ctx, binding.GovernanceID, metric,
	)
	if err != nil || count < limit {
		return
	}
	stop := &EmergencyStop{
		StopID: "STOP_AUTO_" + digestStrings(
			binding.GovernanceID, metric,
		)[:24],
		ScopeType:    EmergencyStopCapability,
		ScopeID:      task.Plan.Steps[0].CapabilityID,
		HospitalID:   task.Actor.HospitalID,
		CapabilityID: task.Plan.Steps[0].CapabilityID,
		State:        EmergencyStopActive,
		Reason:       "AUTO_THRESHOLD:" + metric + "=" + intString(count),
		SetBy:        "SYSTEM_PILOT_THRESHOLD", SetAtMS: nowMS,
		RequestID: "AUTO_STOP:" + binding.GovernanceID + ":" + metric,
		Version:   1,
	}
	if saved, saveErr := s.store.SaveEmergencyStop(ctx, stop); saveErr == nil {
		_, _ = s.cancelTasksForEmergencyStop(
			ctx, saved, "SYSTEM_PILOT_THRESHOLD", nowMS,
		)
	}
	obs.AddMedicalRecordAgentOperation("pilot_auto_stop", metric)
}

func (s *Service) applyTaskEmergencyStop(
	ctx context.Context, task *Task, nowMS int64,
) (bool, error) {
	stop, err := s.emergencyStopForTask(ctx, task)
	if err != nil || stop == nil {
		return false, err
	}
	task.StopRequested = true
	task.ErrorCode = "EMERGENCY_STOPPED_" + stop.ScopeType
	task.UpdatedAtMS = nowMS
	if task.State != TaskStateRunning {
		task.State = TaskStateCancelled
		task.LeaseOwner = ""
		task.LeaseUntilMS = 0
	}
	_, err = s.store.SaveTask(ctx, task, task.Version)
	if err != nil {
		return true, err
	}
	_ = s.store.AppendAudit(ctx, AuditEvent{
		EntityType: "task", EntityID: task.TaskID,
		Action: "TASK_EMERGENCY_STOPPED", ActorID: stop.SetBy,
		AuthorizationID: task.AuthorizationID,
		PayloadJSON: mustJSON(map[string]any{
			"stop_id": stop.StopID, "scope_type": stop.ScopeType,
			"scope_id": stop.ScopeID, "reason": stop.Reason,
		}), CreatedAtMS: nowMS,
	})
	obs.AddMedicalRecordAgentOperation("task", "EMERGENCY_STOPPED")
	return true, nil
}
