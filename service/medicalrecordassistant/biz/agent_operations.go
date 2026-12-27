package biz

import (
	"context"
	"encoding/json"
	"strings"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type AgentNursingTaskReassignInput struct {
	TaskID          string
	ExpectedVersion int64
	AssignedStaffID string
	WardID          string
	NurseStationID  string
	AuthorizationID string
	Reason          string
	RequestID       string
	AtMS            int64
}

type AgentNursingTaskCancelInput struct {
	TaskID          string
	ExpectedVersion int64
	WardID          string
	NurseStationID  string
	AuthorizationID string
	Reason          string
	RequestID       string
	AtMS            int64
}

type AgentNursingTaskPriorityInput struct {
	TaskID          string
	ExpectedVersion int64
	Priority        string
	WardID          string
	NurseStationID  string
	AuthorizationID string
	Reason          string
	RequestID       string
	AtMS            int64
}

type AgentNursingTaskRescheduleItem struct {
	TaskID          string `json:"task_id"`
	ExpectedVersion int64  `json:"expected_version"`
	AssignedStaffID string `json:"assigned_staff_id"`
	Priority        string `json:"priority"`
	DueAtMS         int64  `json:"due_at_ms"`
}

type AgentNursingStationRescheduleInput struct {
	WardID          string
	NurseStationID  string
	PlanHash        string
	Tasks           []AgentNursingTaskRescheduleItem
	AuthorizationID string
	Reason          string
	RequestID       string
	AtMS            int64
}

type agentNursingTaskOperations interface {
	UpdateNursingTaskPriority(
		context.Context, string, string, int64, string, string, string,
	) (*mra.NursingTaskDTO, error)
	RescheduleAgentNursingStation(
		context.Context, string, string, []AgentNursingTaskRescheduleItem,
		string, string, string, string,
	) ([]*mra.NursingTaskDTO, error)
}

func (s *Service) ReassignAgentNursingTask(
	ctx context.Context, input AgentNursingTaskReassignInput,
) (*mra.NursingTaskDTO, error) {
	if s.organization == nil ||
		!validText(input.TaskID, 64) || input.ExpectedVersion <= 0 ||
		!validText(input.AssignedStaffID, 64) ||
		!validText(input.WardID, 64) ||
		!validText(input.NurseStationID, 64) ||
		!validText(input.AuthorizationID, 64) ||
		!validText(input.Reason, 500) ||
		!validText(input.RequestID, 128) {
		return nil, errno.ErrInvalidParam
	}
	task, err := s.organization.GetNursingTask(ctx, input.TaskID)
	if err != nil {
		return nil, err
	}
	if task == nil || task.TaskId != input.TaskID ||
		task.WardId != input.WardID ||
		task.NurseStationId != input.NurseStationID ||
		task.Status != "PENDING" ||
		task.Version != input.ExpectedVersion {
		return nil, errno.ErrSessionBusy.WithMsg(
			"agent nursing task reassignment target is outside current scope or state",
		)
	}
	if task.AssignedStaffId == input.AssignedStaffID {
		return task, nil
	}
	atMS := input.AtMS
	if atMS <= 0 {
		atMS = s.now().UnixMilli()
	}
	sourceAllowed, _, source, err := s.organization.GetStaffAuthorization(
		ctx, task.AssignedStaffId, "NURSE", input.WardID,
		"NURSING_TASK_EXECUTE", atMS,
	)
	if err != nil || !sourceAllowed || source == nil {
		return nil, errno.ErrInvalidParam.WithMsg(
			"current assignee does not have a current nursing credential",
		)
	}
	targetAllowed, _, target, err := s.organization.GetStaffAuthorization(
		ctx, input.AssignedStaffID, "NURSE", input.WardID,
		"NURSING_TASK_EXECUTE", atMS,
	)
	if err != nil || !targetAllowed || target == nil ||
		target.JobRole != source.JobRole ||
		target.NursingLevel != source.NursingLevel {
		return nil, errno.ErrInvalidParam.WithMsg(
			"target nurse does not hold an equivalent current qualification",
		)
	}
	updated, err := s.organization.AssignNursingTask(
		ctx, input.TaskID, input.AssignedStaffID, input.ExpectedVersion,
		strings.TrimSpace(input.Reason),
		"AGENT:"+input.AuthorizationID, input.RequestID,
	)
	if err != nil {
		return nil, err
	}
	readback, err := s.organization.GetNursingTask(ctx, input.TaskID)
	if err != nil {
		return nil, err
	}
	if readback == nil || updated == nil ||
		readback.TaskId != task.TaskId ||
		readback.AssignedStaffId != input.AssignedStaffID ||
		readback.Version != input.ExpectedVersion+1 ||
		readback.Status != task.Status {
		return nil, errno.ErrSessionBusy.WithMsg(
			"nursing task reassignment readback did not match committed state",
		)
	}
	return readback, nil
}

func (s *Service) CancelAgentNursingTask(
	ctx context.Context, input AgentNursingTaskCancelInput,
) (*mra.NursingTaskDTO, error) {
	if s.organization == nil ||
		!validText(input.TaskID, 64) || input.ExpectedVersion <= 0 ||
		!validText(input.WardID, 64) ||
		!validText(input.NurseStationID, 64) ||
		!validText(input.AuthorizationID, 64) ||
		!validText(input.Reason, 500) ||
		!validText(input.RequestID, 128) {
		return nil, errno.ErrInvalidParam
	}
	task, err := s.organization.GetNursingTask(ctx, input.TaskID)
	if err != nil {
		return nil, err
	}
	if task == nil || task.TaskId != input.TaskID ||
		task.WardId != input.WardID ||
		task.NurseStationId != input.NurseStationID ||
		task.Status != "PENDING" ||
		task.Version != input.ExpectedVersion {
		return nil, errno.ErrInvalidParam.WithMsg(
			"only an unstarted in-scope nursing task can be cancelled",
		)
	}
	resultJSON, err := json.Marshal(map[string]any{
		"cancelled_by": "AGENT:" + input.AuthorizationID,
		"reason":       strings.TrimSpace(input.Reason),
	})
	if err != nil {
		return nil, err
	}
	updated, err := s.organization.CompleteNursingTask(
		ctx, input.TaskID, "CANCELLED", string(resultJSON),
		false, task.DoubleCheckRequired, "", input.ExpectedVersion,
		strings.TrimSpace(input.Reason),
		"AGENT:"+input.AuthorizationID, input.RequestID,
	)
	if err != nil {
		return nil, err
	}
	readback, err := s.organization.GetNursingTask(ctx, input.TaskID)
	if err != nil {
		return nil, err
	}
	if readback == nil || updated == nil ||
		readback.TaskId != task.TaskId ||
		readback.Status != "CANCELLED" ||
		readback.Version != input.ExpectedVersion+1 {
		return nil, errno.ErrSessionBusy.WithMsg(
			"nursing task cancellation readback did not match committed state",
		)
	}
	return readback, nil
}

func (s *Service) UpdateAgentNursingTaskPriority(
	ctx context.Context, input AgentNursingTaskPriorityInput,
) (*mra.NursingTaskDTO, error) {
	if s.organization == nil ||
		!validText(input.TaskID, 64) || input.ExpectedVersion <= 0 ||
		(input.Priority != "NORMAL" && input.Priority != "URGENT") ||
		!validText(input.WardID, 64) ||
		!validText(input.NurseStationID, 64) ||
		!validText(input.AuthorizationID, 64) ||
		!validText(input.Reason, 500) ||
		!validText(input.RequestID, 128) {
		return nil, errno.ErrInvalidParam
	}
	task, err := s.organization.GetNursingTask(ctx, input.TaskID)
	if err != nil {
		return nil, err
	}
	if task == nil || task.TaskId != input.TaskID ||
		task.WardId != input.WardID ||
		task.NurseStationId != input.NurseStationID ||
		(task.Status != "PENDING" && task.Status != "IN_PROGRESS") ||
		task.Version != input.ExpectedVersion {
		return nil, errno.ErrSessionBusy.WithMsg(
			"agent priority target is outside current scope or state",
		)
	}
	if task.Priority == input.Priority {
		return task, nil
	}
	operations, ok := s.organization.(agentNursingTaskOperations)
	if !ok {
		return nil, errno.ErrInternal.WithMsg(
			"nursing task operations are unavailable",
		)
	}
	updated, err := operations.UpdateNursingTaskPriority(
		ctx, input.TaskID, input.Priority, input.ExpectedVersion,
		strings.TrimSpace(input.Reason),
		"AGENT:"+input.AuthorizationID, input.RequestID,
	)
	if err != nil {
		return nil, err
	}
	readback, err := s.organization.GetNursingTask(ctx, input.TaskID)
	if err != nil {
		return nil, err
	}
	if readback == nil || updated == nil ||
		readback.TaskId != task.TaskId ||
		readback.Priority != input.Priority ||
		readback.Version != input.ExpectedVersion+1 {
		return nil, errno.ErrSessionBusy.WithMsg(
			"nursing task priority readback did not match committed state",
		)
	}
	return readback, nil
}

func (s *Service) RescheduleAgentNursingStation(
	ctx context.Context, input AgentNursingStationRescheduleInput,
) ([]*mra.NursingTaskDTO, error) {
	if s.organization == nil ||
		!validText(input.WardID, 64) ||
		!validText(input.NurseStationID, 64) ||
		!validText(input.PlanHash, 128) ||
		len(input.Tasks) == 0 || len(input.Tasks) > 100 ||
		!validText(input.AuthorizationID, 64) ||
		!validText(input.Reason, 500) ||
		!validText(input.RequestID, 128) {
		return nil, errno.ErrInvalidParam
	}
	atMS := input.AtMS
	if atMS <= 0 {
		atMS = s.now().UnixMilli()
	}
	seen := make(map[string]struct{}, len(input.Tasks))
	normalized := make([]AgentNursingTaskRescheduleItem, 0, len(input.Tasks))
	for _, item := range input.Tasks {
		if !validText(item.TaskID, 64) || item.ExpectedVersion <= 0 ||
			item.DueAtMS <= atMS ||
			(item.Priority != "NORMAL" && item.Priority != "URGENT") {
			return nil, errno.ErrInvalidParam.WithMsg(
				"invalid station reschedule task item",
			)
		}
		if _, duplicate := seen[item.TaskID]; duplicate {
			return nil, errno.ErrInvalidParam.WithMsg(
				"duplicate nursing task in station reschedule",
			)
		}
		seen[item.TaskID] = struct{}{}
		current, err := s.organization.GetNursingTask(ctx, item.TaskID)
		if err != nil {
			return nil, err
		}
		if current == nil || current.TaskId != item.TaskID ||
			current.WardId != input.WardID ||
			current.NurseStationId != input.NurseStationID ||
			current.Status != "PENDING" ||
			current.Version != item.ExpectedVersion {
			return nil, errno.ErrSessionBusy.WithMsg(
				"station reschedule contains an out-of-scope or stale task",
			)
		}
		targetStaff := strings.TrimSpace(item.AssignedStaffID)
		if targetStaff == "" {
			targetStaff = current.AssignedStaffId
		}
		sourceAllowed, _, source, err := s.organization.GetStaffAuthorization(
			ctx, current.AssignedStaffId, "NURSE", input.WardID,
			"NURSING_TASK_EXECUTE", atMS,
		)
		if err != nil || !sourceAllowed || source == nil {
			return nil, errno.ErrInvalidParam.WithMsg(
				"current assignee is not qualified for station reschedule",
			)
		}
		targetAllowed, _, target, err := s.organization.GetStaffAuthorization(
			ctx, targetStaff, "NURSE", input.WardID,
			"NURSING_TASK_EXECUTE", atMS,
		)
		if err != nil || !targetAllowed || target == nil ||
			target.JobRole != source.JobRole ||
			target.NursingLevel != source.NursingLevel {
			return nil, errno.ErrInvalidParam.WithMsg(
				"target assignee is not equivalently qualified",
			)
		}
		normalized = append(normalized, AgentNursingTaskRescheduleItem{
			TaskID: item.TaskID, ExpectedVersion: item.ExpectedVersion,
			AssignedStaffID: targetStaff, Priority: item.Priority,
			DueAtMS: item.DueAtMS,
		})
	}
	operations, ok := s.organization.(agentNursingTaskOperations)
	if !ok {
		return nil, errno.ErrInternal.WithMsg(
			"station reschedule is unavailable",
		)
	}
	updated, err := operations.RescheduleAgentNursingStation(
		ctx, input.WardID, input.NurseStationID, normalized,
		input.PlanHash, strings.TrimSpace(input.Reason),
		"AGENT:"+input.AuthorizationID, input.RequestID,
	)
	if err != nil {
		return nil, err
	}
	if len(updated) != len(normalized) {
		return nil, errno.ErrSessionBusy.WithMsg(
			"station reschedule readback count mismatch",
		)
	}
	readbacks := make([]*mra.NursingTaskDTO, 0, len(normalized))
	for _, item := range normalized {
		readback, getErr := s.organization.GetNursingTask(ctx, item.TaskID)
		if getErr != nil {
			return nil, getErr
		}
		if readback == nil || readback.Version != item.ExpectedVersion+1 ||
			readback.AssignedStaffId != item.AssignedStaffID ||
			readback.Priority != item.Priority ||
			readback.DueAtMs != item.DueAtMS ||
			readback.WardId != input.WardID ||
			readback.NurseStationId != input.NurseStationID {
			return nil, errno.ErrSessionBusy.WithMsg(
				"station reschedule authoritative readback mismatch",
			)
		}
		readbacks = append(readbacks, readback)
	}
	return readbacks, nil
}
