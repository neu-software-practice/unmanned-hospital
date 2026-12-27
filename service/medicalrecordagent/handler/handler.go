package handler

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/bytedance/gopkg/cloud/metainfo"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/base"
	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordagent"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordagent/biz"
)

type Handler struct {
	service *biz.Service
}

func New(service *biz.Service) *Handler {
	return &Handler{service: service}
}

var _ mra.MedicalRecordAgentService = (*Handler)(nil)

func actorFromDTO(ctx context.Context, _ *mra.ActorContext) biz.Actor {
	actorID, _ := metainfo.GetPersistentValue(ctx, "x-medicalrecordagent-actor-id")
	actorRole, _ := metainfo.GetPersistentValue(ctx, "x-medicalrecordagent-actor-role")
	return biz.Actor{ID: actorID, Role: actorRole}
}

func (h *Handler) CreateTask(
	ctx context.Context, req *mra.CreateTaskReq,
) (*mra.CreateTaskResp, error) {
	if req == nil {
		return &mra.CreateTaskResp{Base: errorBase(errno.ErrInvalidParam)}, nil
	}
	actor := actorFromDTO(ctx, req.Actor)
	actor.WardID = req.WardId
	actor.NurseStationID = req.NurseStationId
	task, err := h.service.CreateTask(ctx, biz.CreateTaskInput{
		Actor: actor, Kind: req.TaskKind,
		PatientID: req.PatientId, EncounterNo: req.EncounterNo,
		WardID: req.WardId, NurseStationID: req.NurseStationId,
		FromMS: req.FromMs, ToMS: req.ToMs,
		InputJSON: req.InputJson,
		Goal:      req.Goal, IdempotencyKey: req.IdempotencyKey,
		ExpiresAtMS: req.ExpiresAtMs,
	})
	if err != nil {
		return &mra.CreateTaskResp{Base: errorBase(err)}, nil
	}
	return &mra.CreateTaskResp{Base: errno.OkBaseResp(), Task: taskDTO(task)}, nil
}

func (h *Handler) CreateAuthorizedAction(
	ctx context.Context, req *mra.CreateAuthorizedActionReq,
) (*mra.CreateAuthorizedActionResp, error) {
	if req == nil {
		return &mra.CreateAuthorizedActionResp{
			Base: errorBase(errno.ErrInvalidParam),
		}, nil
	}
	task, err := h.service.CreateAuthorizedAction(
		ctx, biz.AuthorizedActionInput{
			Actor:                        actorFromDTO(ctx, req.Actor),
			AuthorizationID:              req.AuthorizationId,
			ExpectedAuthorizationVersion: req.ExpectedAuthorizationVersion,
			CapabilityID:                 req.CapabilityId, TargetType: req.TargetType,
			TargetID: req.TargetId, ExpectedVersion: req.ExpectedVersion,
			InputJSON: req.InputJson, Goal: req.Goal,
			IdempotencyKey: req.IdempotencyKey, RequestID: req.RequestId,
			ModelName: req.ModelName, PromptVersion: req.PromptVersion,
			PolicyVersion: req.PolicyVersion,
		},
	)
	if err != nil {
		return &mra.CreateAuthorizedActionResp{
			Base: errorBase(err),
		}, nil
	}
	return &mra.CreateAuthorizedActionResp{
		Base: errno.OkBaseResp(), Task: taskDTO(task),
	}, nil
}

func (h *Handler) GetTask(
	ctx context.Context, req *mra.GetTaskReq,
) (*mra.GetTaskResp, error) {
	if req == nil {
		return &mra.GetTaskResp{Base: errorBase(errno.ErrInvalidParam)}, nil
	}
	task, err := h.service.GetTask(ctx, actorFromDTO(ctx, req.Actor), req.TaskId)
	if err != nil {
		return &mra.GetTaskResp{Base: errorBase(err)}, nil
	}
	return &mra.GetTaskResp{Base: errno.OkBaseResp(), Task: taskDTO(task)}, nil
}

func (h *Handler) ListTasks(
	ctx context.Context, req *mra.ListTasksReq,
) (*mra.ListTasksResp, error) {
	if req == nil {
		return &mra.ListTasksResp{Base: errorBase(errno.ErrInvalidParam)}, nil
	}
	items, err := h.service.ListTasks(
		ctx, actorFromDTO(ctx, req.Actor), biz.TaskFilter{
			State: req.State, Limit: int(req.Limit), Offset: int(req.Offset),
			AuthorizationID: req.AuthorizationId, PatientID: req.PatientId,
			WardID: req.WardId, ResponsibleActorID: req.ResponsibleActorId,
		},
	)
	if err != nil {
		return &mra.ListTasksResp{Base: errorBase(err)}, nil
	}
	out := make([]*mra.TaskDTO, 0, len(items))
	for _, item := range items {
		out = append(out, taskDTO(item))
	}
	return &mra.ListTasksResp{Base: errno.OkBaseResp(), Tasks: out}, nil
}

func (h *Handler) ControlTask(
	ctx context.Context, req *mra.ControlTaskReq,
) (*mra.ControlTaskResp, error) {
	if req == nil {
		return &mra.ControlTaskResp{Base: errorBase(errno.ErrInvalidParam)}, nil
	}
	task, err := h.service.ControlTask(ctx, biz.TaskControlInput{
		Actor: actorFromDTO(ctx, req.Actor), TaskID: req.TaskId,
		Action: req.Action, Reason: req.Reason, RequestID: req.RequestId,
	})
	if err != nil {
		return &mra.ControlTaskResp{Base: errorBase(err)}, nil
	}
	return &mra.ControlTaskResp{Base: errno.OkBaseResp(), Task: taskDTO(task)}, nil
}

func (h *Handler) ConfirmL3Action(
	ctx context.Context, req *mra.ConfirmL3ActionReq,
) (*mra.ConfirmL3ActionResp, error) {
	if req == nil {
		return &mra.ConfirmL3ActionResp{
			Base: errorBase(errno.ErrInvalidParam),
		}, nil
	}
	task, err := h.service.ConfirmL3Action(
		ctx, biz.ConfirmL3ActionInput{
			Actor:  actorFromDTO(ctx, req.Actor),
			TaskID: req.TaskId, ExpectedVersion: req.ExpectedVersion,
			PlanHash: req.PlanHash, Decision: req.Decision,
			Reason: req.Reason, EvidenceHash: req.EvidenceHash,
			RequestID: req.RequestId,
		},
	)
	if err != nil {
		return &mra.ConfirmL3ActionResp{
			Base: errorBase(err),
		}, nil
	}
	return &mra.ConfirmL3ActionResp{
		Base: errno.OkBaseResp(), Task: taskDTO(task),
	}, nil
}

func (h *Handler) SetEmergencyStop(
	ctx context.Context, req *mra.SetEmergencyStopReq,
) (*mra.SetEmergencyStopResp, error) {
	if req == nil {
		return &mra.SetEmergencyStopResp{
			Base: errorBase(errno.ErrInvalidParam),
		}, nil
	}
	result, err := h.service.SetEmergencyStop(
		ctx, biz.EmergencyStopInput{
			Actor:     actorFromDTO(ctx, req.Actor),
			ScopeType: req.ScopeType, ScopeID: req.ScopeId,
			HospitalID: req.HospitalId, CapabilityID: req.CapabilityId,
			AuthorizationID: req.AuthorizationId, TaskID: req.TaskId,
			Action: req.Action, Reason: req.Reason, RequestID: req.RequestId,
		},
	)
	if err != nil {
		return &mra.SetEmergencyStopResp{Base: errorBase(err)}, nil
	}
	stops := make([]*mra.EmergencyStopDTO, 0, len(result.Stops))
	for _, stop := range result.Stops {
		stops = append(stops, emergencyStopDTO(stop))
	}
	tasks := make([]*mra.TaskDTO, 0, len(result.AffectedTasks))
	for _, task := range result.AffectedTasks {
		tasks = append(tasks, taskDTO(task))
	}
	return &mra.SetEmergencyStopResp{
		Base: errno.OkBaseResp(), Stops: stops, AffectedTasks: tasks,
	}, nil
}

func (h *Handler) ExportPilotAudit(
	ctx context.Context, req *mra.ExportPilotAuditReq,
) (*mra.ExportPilotAuditResp, error) {
	if req == nil {
		return &mra.ExportPilotAuditResp{
			Base: errorBase(errno.ErrInvalidParam),
		}, nil
	}
	export, err := h.service.ExportPilotAudit(
		ctx, actorFromDTO(ctx, req.Actor), biz.PilotAuditFilter{
			GovernanceID: req.GovernanceId, HospitalID: req.HospitalId,
			WardID: req.WardId, CapabilityID: req.CapabilityId,
			FromMS: req.FromMs, ToMS: req.ToMs,
			SampleSize: int(req.SampleSize),
		},
	)
	if err != nil {
		return &mra.ExportPilotAuditResp{Base: errorBase(err)}, nil
	}
	raw, err := json.Marshal(export)
	if err != nil {
		return &mra.ExportPilotAuditResp{
			Base: errorBase(err),
		}, nil
	}
	return &mra.ExportPilotAuditResp{
		Base: errno.OkBaseResp(), ExportJson: string(raw),
	}, nil
}

func (h *Handler) CompareAgentShadow(
	ctx context.Context, req *mra.CompareAgentShadowReq,
) (*mra.CompareAgentShadowResp, error) {
	if req == nil {
		return &mra.CompareAgentShadowResp{
			Base: errorBase(errno.ErrInvalidParam),
		}, nil
	}
	result, err := h.service.CompareAgentShadow(
		ctx, biz.ShadowComparisonInput{
			Actor:  actorFromDTO(ctx, req.Actor),
			TaskID: req.TaskId, HumanEligible: req.HumanEligible,
			HumanFactHash: req.HumanFactHash, Reason: req.Reason,
			RequestID: req.RequestId,
		},
	)
	if err != nil {
		return &mra.CompareAgentShadowResp{Base: errorBase(err)}, nil
	}
	return &mra.CompareAgentShadowResp{
		Base: errno.OkBaseResp(), TaskId: result.TaskID,
		GovernanceId:   result.GovernanceID,
		ShadowEligible: result.ShadowEligible,
		HumanEligible:  result.HumanEligible,
		Matched:        result.Matched, HumanFactHash: result.HumanFactHash,
		ComparedAtMs: result.ComparedAtMS,
	}, nil
}

func emergencyStopDTO(stop *biz.EmergencyStop) *mra.EmergencyStopDTO {
	if stop == nil {
		return nil
	}
	return &mra.EmergencyStopDTO{
		StopId: stop.StopID, ScopeType: stop.ScopeType,
		ScopeId: stop.ScopeID, HospitalId: stop.HospitalID,
		CapabilityId:    stop.CapabilityID,
		AuthorizationId: stop.AuthorizationID, TaskId: stop.TaskID,
		State: stop.State, Reason: stop.Reason,
		SetBy: stop.SetBy, SetAtMs: stop.SetAtMS,
		ClearedBy: stop.ClearedBy, ClearedAtMs: stop.ClearedAtMS,
		RequestId: stop.RequestID, Version: stop.Version,
	}
}

func (h *Handler) CreateContinuousAuthorization(
	ctx context.Context, req *mra.CreateContinuousAuthorizationReq,
) (*mra.CreateContinuousAuthorizationResp, error) {
	if req == nil {
		return &mra.CreateContinuousAuthorizationResp{
			Base: errorBase(errno.ErrInvalidParam),
		}, nil
	}
	auth, err := h.service.CreateAuthorization(ctx, biz.CreateAuthorizationInput{
		Actor: actorFromDTO(ctx, req.Actor), FunctionKind: req.FunctionKind,
		HospitalID: req.HospitalId, DepartmentID: req.DepartmentId,
		WardID: req.WardId, NurseStationID: req.NurseStationId,
		AllowedNurseStationIDs: req.AllowedNurseStationIds,
		AssignedStaffID:        req.AssignedStaffId,
		ResponsibleDepartment:  req.ResponsibleDepartment,
		MaxActionsPerBatch:     int(req.MaxActionsPerBatch),
		ValidFromMS:            req.ValidFromMs, ValidUntilMS: req.ValidUntilMs,
		RequestID: req.RequestId,
	})
	if err != nil {
		return &mra.CreateContinuousAuthorizationResp{Base: errorBase(err)}, nil
	}
	return &mra.CreateContinuousAuthorizationResp{
		Base: errno.OkBaseResp(), Authorization: authorizationDTO(auth),
	}, nil
}

func (h *Handler) GetContinuousAuthorization(
	ctx context.Context, req *mra.GetContinuousAuthorizationReq,
) (*mra.GetContinuousAuthorizationResp, error) {
	if req == nil {
		return &mra.GetContinuousAuthorizationResp{
			Base: errorBase(errno.ErrInvalidParam),
		}, nil
	}
	auth, err := h.service.GetAuthorization(ctx, actorFromDTO(ctx, req.Actor), req.AuthorizationId)
	if err != nil {
		return &mra.GetContinuousAuthorizationResp{Base: errorBase(err)}, nil
	}
	return &mra.GetContinuousAuthorizationResp{
		Base: errno.OkBaseResp(), Authorization: authorizationDTO(auth),
	}, nil
}

func (h *Handler) ListContinuousAuthorizations(
	ctx context.Context, req *mra.ListContinuousAuthorizationsReq,
) (*mra.ListContinuousAuthorizationsResp, error) {
	if req == nil {
		return &mra.ListContinuousAuthorizationsResp{
			Base: errorBase(errno.ErrInvalidParam),
		}, nil
	}
	items, err := h.service.ListAuthorizations(
		ctx, actorFromDTO(ctx, req.Actor), biz.AuthorizationFilter{
			State: req.State, Limit: int(req.Limit), Offset: int(req.Offset),
			WardID: req.WardId, ResponsibleActorID: req.ResponsibleActorId,
		},
	)
	if err != nil {
		return &mra.ListContinuousAuthorizationsResp{Base: errorBase(err)}, nil
	}
	out := make([]*mra.ContinuousAuthorizationDTO, 0, len(items))
	for _, item := range items {
		out = append(out, authorizationDTO(item))
	}
	return &mra.ListContinuousAuthorizationsResp{
		Base: errno.OkBaseResp(), Authorizations: out,
	}, nil
}

func (h *Handler) SetContinuousAuthorizationState(
	ctx context.Context, req *mra.SetContinuousAuthorizationStateReq,
) (*mra.SetContinuousAuthorizationStateResp, error) {
	if req == nil {
		return &mra.SetContinuousAuthorizationStateResp{
			Base: errorBase(errno.ErrInvalidParam),
		}, nil
	}
	auth, err := h.service.SetAuthorizationState(ctx, biz.SetAuthorizationStateInput{
		Actor: actorFromDTO(ctx, req.Actor), AuthorizationID: req.AuthorizationId,
		ExpectedVersion: req.ExpectedVersion, Action: req.Action,
		Reason: req.Reason, RequestID: req.RequestId,
	})
	if err != nil {
		return &mra.SetContinuousAuthorizationStateResp{Base: errorBase(err)}, nil
	}
	return &mra.SetContinuousAuthorizationStateResp{
		Base: errno.OkBaseResp(), Authorization: authorizationDTO(auth),
	}, nil
}

func taskDTO(task *biz.Task) *mra.TaskDTO {
	resultJSON, _ := json.Marshal(task.Result)
	stepsJSON, _ := json.Marshal(task.Steps)
	return &mra.TaskDTO{
		TaskId: task.TaskID, TaskKind: task.Kind, State: task.State,
		Goal: task.Goal, ActorId: task.Actor.ID, ActorRole: task.Actor.Role,
		PatientId: task.PatientID, EncounterNo: task.EncounterNo,
		AuthorizationId:      task.AuthorizationID,
		AuthorizationVersion: task.AuthorizationVersion,
		PlanHash:             task.PlanHash, ResultJson: string(resultJSON),
		ResultStatus: task.ResultStatus, ErrorCode: task.ErrorCode,
		StopRequested: task.StopRequested, CreatedAtMs: task.CreatedAtMS,
		UpdatedAtMs: task.UpdatedAtMS, Version: task.Version,
		StepsJson: string(stepsJSON),
	}
}

func authorizationDTO(auth *biz.ContinuousAuthorization) *mra.ContinuousAuthorizationDTO {
	return &mra.ContinuousAuthorizationDTO{
		AuthorizationId: auth.AuthorizationID, FunctionKind: auth.FunctionKind,
		State: auth.State, HospitalId: auth.HospitalID,
		DepartmentId: auth.DepartmentID, WardId: auth.WardID,
		NurseStationId: auth.NurseStationID, AssignedStaffId: auth.AssignedStaffID,
		AllowedNurseStationIds: append([]string(nil), auth.AllowedNurseStationIDs...),
		ResponsibleDepartment:  auth.ResponsibleDepartment,
		ResponsibleActorId:     auth.ResponsibleActorID, CreatedBy: auth.CreatedBy,
		MaxActionsPerBatch: int32(auth.MaxActionsPerBatch),
		ValidFromMs:        auth.ValidFromMS, ValidUntilMs: auth.ValidUntilMS,
		LastRunAtMs: auth.LastRunAtMS, CreatedAtMs: auth.CreatedAtMS,
		UpdatedAtMs: auth.UpdatedAtMS, Version: auth.Version,
	}
}

func errorBase(err error) *base.BaseResp {
	switch {
	case errors.Is(err, biz.ErrForbidden):
		return errno.ToBaseResp(errno.ErrUnauthorized)
	case errors.Is(err, biz.ErrNotFound):
		return errno.ToBaseResp(errno.ErrNotFound)
	case errors.Is(err, biz.ErrVersionConflict):
		return errno.ToBaseResp(errno.ErrSessionBusy)
	default:
		return errno.ToBaseResp(err)
	}
}
