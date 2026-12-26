package handler

import (
	"context"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordassistant/biz"
)

func (h *Handler) CreateAgentGovernance(
	ctx context.Context, req *mra.CreateAgentGovernanceReq,
) (*mra.CreateAgentGovernanceResp, error) {
	if req == nil {
		return &mra.CreateAgentGovernanceResp{
			Base: errno.ToBaseResp(errno.ErrInvalidParam),
		}, nil
	}
	item, err := h.service.CreateAgentGovernance(
		ctx, biz.AgentGovernanceCreateInput{
			ActorID: req.ActorId, GovernanceID: req.GovernanceId,
			CapabilityID:      req.CapabilityId,
			CapabilityVersion: req.CapabilityVersion,
			HospitalID:        req.HospitalId, CampusID: req.CampusId,
			DepartmentID: req.DepartmentId, WardID: req.WardId,
			NurseStationID: req.NurseStationId, ShiftScope: req.ShiftScope,
			DataFields: append([]string(nil), req.DataFields...),
			ModelName:  req.ModelName, PromptVersion: req.PromptVersion,
			CatalogVersion: req.CatalogVersion, PolicyVersion: req.PolicyVersion,
			RiskLevel: req.RiskLevel, ResponsibleActorID: req.ResponsibleActorId,
			EffectiveFromMS: req.EffectiveFromMs, ExpiresAtMS: req.ExpiresAtMs,
			ReviewAtMS: req.ReviewAtMs, MetricsJSON: req.MetricsJson,
			StopThresholdsJSON: req.StopThresholdsJson, RequestID: req.RequestId,
		},
	)
	if err != nil {
		return &mra.CreateAgentGovernanceResp{
			Base: errno.ToBaseResp(err),
		}, nil
	}
	return &mra.CreateAgentGovernanceResp{
		Base: errno.OkBaseResp(), Governance: agentGovernanceDTO(item),
	}, nil
}

func (h *Handler) DecideAgentGovernanceApproval(
	ctx context.Context, req *mra.DecideAgentGovernanceApprovalReq,
) (*mra.DecideAgentGovernanceApprovalResp, error) {
	if req == nil {
		return &mra.DecideAgentGovernanceApprovalResp{
			Base: errno.ToBaseResp(errno.ErrInvalidParam),
		}, nil
	}
	item, err := h.service.DecideAgentGovernanceApproval(
		ctx, biz.AgentGovernanceApprovalInput{
			GovernanceID: req.GovernanceId, Domain: req.Domain,
			ReviewerID: req.ReviewerId, Decision: req.Decision,
			EvidenceHash: req.EvidenceHash, Reason: req.Reason,
			RequestID: req.RequestId,
		},
	)
	if err != nil {
		return &mra.DecideAgentGovernanceApprovalResp{
			Base: errno.ToBaseResp(err),
		}, nil
	}
	return &mra.DecideAgentGovernanceApprovalResp{
		Base: errno.OkBaseResp(), Governance: agentGovernanceDTO(item),
	}, nil
}

func (h *Handler) SetAgentGovernanceState(
	ctx context.Context, req *mra.SetAgentGovernanceStateReq,
) (*mra.SetAgentGovernanceStateResp, error) {
	if req == nil {
		return &mra.SetAgentGovernanceStateResp{
			Base: errno.ToBaseResp(errno.ErrInvalidParam),
		}, nil
	}
	input := biz.AgentGovernanceStateInput{
		GovernanceID: req.GovernanceId, ExpectedVersion: req.ExpectedVersion,
		ActorID: req.ActorId, Action: req.Action,
		Reason: req.Reason, RequestID: req.RequestId,
	}
	var (
		item *biz.AgentCapabilityGovernance
		err  error
	)
	if req.Action == "ACTIVATE" {
		item, err = h.service.ActivateAgentGovernance(ctx, input)
	} else {
		item, err = h.service.SetAgentGovernanceState(ctx, input)
	}
	if err != nil {
		return &mra.SetAgentGovernanceStateResp{
			Base: errno.ToBaseResp(err),
		}, nil
	}
	return &mra.SetAgentGovernanceStateResp{
		Base: errno.OkBaseResp(), Governance: agentGovernanceDTO(item),
	}, nil
}

func (h *Handler) GetAgentGovernance(
	ctx context.Context, req *mra.GetAgentGovernanceReq,
) (*mra.GetAgentGovernanceResp, error) {
	if req == nil {
		return &mra.GetAgentGovernanceResp{
			Base: errno.ToBaseResp(errno.ErrInvalidParam),
		}, nil
	}
	item, err := h.service.GetAgentGovernance(ctx, req.GovernanceId)
	if err != nil {
		return &mra.GetAgentGovernanceResp{
			Base: errno.ToBaseResp(err),
		}, nil
	}
	return &mra.GetAgentGovernanceResp{
		Base: errno.OkBaseResp(), Governance: agentGovernanceDTO(item),
	}, nil
}

func (h *Handler) ListAgentGovernance(
	ctx context.Context, req *mra.ListAgentGovernanceReq,
) (*mra.ListAgentGovernanceResp, error) {
	if req == nil {
		return &mra.ListAgentGovernanceResp{
			Base: errno.ToBaseResp(errno.ErrInvalidParam),
		}, nil
	}
	items, err := h.service.ListAgentGovernance(
		ctx, biz.AgentGovernanceFilter{
			CapabilityID: req.CapabilityId, HospitalID: req.HospitalId,
			State: req.State, Limit: req.Limit, Offset: req.Offset,
		},
	)
	if err != nil {
		return &mra.ListAgentGovernanceResp{
			Base: errno.ToBaseResp(err),
		}, nil
	}
	out := make([]*mra.AgentCapabilityGovernanceDTO, 0, len(items))
	for _, item := range items {
		out = append(out, agentGovernanceDTO(item))
	}
	return &mra.ListAgentGovernanceResp{
		Base: errno.OkBaseResp(), Records: out,
	}, nil
}

func (h *Handler) ResolveAgentGovernedCapability(
	ctx context.Context, req *mra.ResolveAgentGovernedCapabilityReq,
) (*mra.ResolveAgentGovernedCapabilityResp, error) {
	if req == nil {
		return &mra.ResolveAgentGovernedCapabilityResp{
			Base: errno.ToBaseResp(errno.ErrInvalidParam),
		}, nil
	}
	definition, governance, err := h.service.ResolveAgentGovernedCapability(
		ctx, biz.AgentGovernedCapabilityQuery{
			AgentGovernanceResolutionQuery: biz.AgentGovernanceResolutionQuery{
				CapabilityID:      req.CapabilityId,
				CapabilityVersion: req.CapabilityVersion,
				HospitalID:        req.HospitalId, CampusID: req.CampusId,
				DepartmentID: req.DepartmentId, WardID: req.WardId,
				NurseStationID: req.NurseStationId, ShiftID: req.ShiftId,
				ModelName: req.ModelName, PromptVersion: req.PromptVersion,
				CatalogVersion: req.CatalogVersion,
				PolicyVersion:  req.PolicyVersion, AtMS: req.AtMs,
			},
			ActorRole: req.ActorRole,
		},
	)
	if err != nil {
		return &mra.ResolveAgentGovernedCapabilityResp{
			Base: errno.ToBaseResp(err),
		}, nil
	}
	return &mra.ResolveAgentGovernedCapabilityResp{
		Base:       errno.OkBaseResp(),
		Capability: agentCapabilityDefinitionDTO(definition),
		Governance: agentGovernanceDTO(governance),
	}, nil
}

func agentGovernanceDTO(
	item *biz.AgentCapabilityGovernance,
) *mra.AgentCapabilityGovernanceDTO {
	if item == nil {
		return nil
	}
	approvals := make(
		[]*mra.AgentGovernanceApprovalDTO, 0, len(item.Approvals),
	)
	for _, approval := range item.Approvals {
		if approval == nil {
			continue
		}
		approvals = append(approvals, &mra.AgentGovernanceApprovalDTO{
			GovernanceId: approval.GovernanceID, Domain: approval.Domain,
			ReviewerId: approval.ReviewerID, Decision: approval.Decision,
			EvidenceHash: approval.EvidenceHash, Reason: approval.Reason,
			RequestId: approval.RequestID, ReviewedAtMs: approval.ReviewedAtMS,
			Version: approval.Version,
		})
	}
	return &mra.AgentCapabilityGovernanceDTO{
		GovernanceId: item.GovernanceID, CapabilityId: item.CapabilityID,
		CapabilityVersion: item.CapabilityVersion,
		HospitalId:        item.HospitalID, CampusId: item.CampusID,
		DepartmentId: item.DepartmentID, WardId: item.WardID,
		NurseStationId: item.NurseStationID, ShiftScope: item.ShiftScope,
		DataFields: append([]string(nil), item.DataFields...),
		ModelName:  item.ModelName, PromptVersion: item.PromptVersion,
		CatalogVersion: item.CatalogVersion, PolicyVersion: item.PolicyVersion,
		RiskLevel: item.RiskLevel, State: item.State,
		ResponsibleActorId: item.ResponsibleActorID, CreatedBy: item.CreatedBy,
		EffectiveFromMs: item.EffectiveFromMS, ExpiresAtMs: item.ExpiresAtMS,
		ReviewAtMs: item.ReviewAtMS, MetricsJson: item.MetricsJSON,
		StopThresholdsJson: item.StopThresholdsJSON,
		RequestId:          item.RequestID, CreatedAtMs: item.CreatedAtMS,
		UpdatedAtMs: item.UpdatedAtMS, Version: item.Version,
		Approvals: approvals,
	}
}

func (h *Handler) ListInpatientAdapterStatuses(
	ctx context.Context, _ *mra.ListInpatientAdapterStatusesReq,
) (*mra.ListInpatientAdapterStatusesResp, error) {
	statuses := h.service.ListExternalAdapterStatuses(ctx)
	out := make([]*mra.InpatientAdapterStatusDTO, 0, len(statuses))
	for _, status := range statuses {
		out = append(out, &mra.InpatientAdapterStatusDTO{
			Domain: string(status.Domain), State: status.State,
			Version:          status.Version,
			EvidenceBoundary: status.EvidenceLimit,
			Reason:           status.Reason,
		})
	}
	return &mra.ListInpatientAdapterStatusesResp{
		Base: errno.OkBaseResp(), Adapters: out,
	}, nil
}
