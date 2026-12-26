package coreclient

import (
	"context"
	"encoding/json"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant/medicalrecordassistantservice"
	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordagent/biz"
)

type Client struct {
	rpc medicalrecordassistantservice.Client
}

func New(rpc medicalrecordassistantservice.Client) *Client {
	return &Client{rpc: rpc}
}

var _ biz.CapabilityGateway = (*Client)(nil)
var _ biz.CapabilityCatalog = (*Client)(nil)
var _ biz.GovernedCapabilityCatalog = (*Client)(nil)

func (c *Client) ListAgentCapabilities(
	ctx context.Context, actorRole string,
) ([]biz.CapabilityCatalogItem, error) {
	resp, err := c.rpc.ListAgentCapabilities(ctx, &mra.ListAgentCapabilitiesReq{
		ActorRole: actorRole,
	})
	if err != nil {
		return nil, err
	}
	if resp.Base != nil && resp.Base.Code != 0 {
		return nil, biz.ErrCapabilityUnavailable
	}
	out := make([]biz.CapabilityCatalogItem, 0, len(resp.Capabilities))
	for _, item := range resp.Capabilities {
		if item == nil {
			continue
		}
		out = append(out, biz.CapabilityCatalogItem{
			CapabilityID: item.CapabilityId,
			Version:      item.CapabilityVersion, RiskLevel: item.RiskLevel,
			Enabled: item.Enabled, UnavailableReason: item.UnavailableReason,
		})
	}
	return out, nil
}

func (c *Client) ResolveAgentGovernedCapability(
	ctx context.Context, query biz.GovernedCapabilityResolutionQuery,
) (biz.CapabilityCatalogItem, error) {
	resp, err := c.rpc.ResolveAgentGovernedCapability(
		ctx, &mra.ResolveAgentGovernedCapabilityReq{
			CapabilityId:      query.CapabilityID,
			CapabilityVersion: query.CapabilityVersion,
			ActorRole:         query.ActorRole, HospitalId: query.HospitalID,
			CampusId: query.CampusID, DepartmentId: query.DepartmentID,
			WardId: query.WardID, NurseStationId: query.NurseStationID,
			ShiftId: query.ShiftID, ModelName: query.ModelName,
			PromptVersion:  query.PromptVersion,
			CatalogVersion: query.CatalogVersion,
			PolicyVersion:  query.PolicyVersion,
		},
	)
	if err != nil {
		return biz.CapabilityCatalogItem{}, err
	}
	if resp.Base != nil && resp.Base.Code != 0 {
		return biz.CapabilityCatalogItem{}, biz.ErrCapabilityUnavailable
	}
	if resp.Capability == nil {
		return biz.CapabilityCatalogItem{}, biz.ErrCapabilityUnavailable
	}
	item := biz.CapabilityCatalogItem{
		CapabilityID:      resp.Capability.CapabilityId,
		Version:           resp.Capability.CapabilityVersion,
		RiskLevel:         resp.Capability.RiskLevel,
		Enabled:           resp.Capability.Enabled,
		UnavailableReason: resp.Capability.UnavailableReason,
		GovernanceID:      resp.Capability.GovernanceId,
		GovernanceVersion: resp.Capability.GovernanceVersion,
		ModelName:         query.ModelName, PromptVersion: query.PromptVersion,
		PolicyVersion: query.PolicyVersion,
		StopThresholdsJSON: resp.Governance.StopThresholdsJson,
	}
	return item, nil
}

func (c *Client) Invoke(
	ctx context.Context, invocation biz.Invocation,
) (biz.CapabilityResult, error) {
	inputJSON, err := json.Marshal(invocation.Input)
	if err != nil {
		return biz.CapabilityResult{}, err
	}
	grant := invocation.Grant
	resp, err := c.rpc.InvokeAgentCapability(ctx, &mra.AgentCapabilityReq{
		GrantId: grant.GrantID, TaskId: grant.TaskID,
		DelegationId: grant.DelegationID, AuthorizationId: grant.AuthorizationID,
		AuthorizationVersion: grant.AuthorizationVer,
		CapabilityId:         grant.CapabilityID, CapabilityVersion: grant.CapabilityVer,
		ActorId: grant.ActorID, ActorRole: grant.ActorRole,
		ActorHospitalId:       grant.HospitalID,
		ActorDepartmentId:     grant.DepartmentID,
		ActorWardId:           grant.WardID,
		NurseStationId:        grant.NurseStationID,
		AssignedStaffId:       grant.AssignedStaffID,
		ResponsibleDepartment: grant.ResponsibleDept,
		CampusId:              grant.CampusID,
		ShiftId:               grant.ShiftID,
		GovernanceId:          grant.GovernanceID,
		GovernanceVersion:     grant.GovernanceVer,
		ModelName:             grant.ModelName,
		PromptVersion:         grant.PromptVersion,
		CatalogVersion:        grant.CatalogVersion,
		PolicyVersion:         grant.PolicyVersion,
		ObjectType:            grant.ObjectType, ObjectId: grant.ObjectID,
		ExpectedVersion: grant.ExpectedVersion, PlanHash: grant.PlanHash,
		IdempotencyKey: grant.IdempotencyKey, IssuedAtMs: grant.IssuedAtMS,
		ExpiresAtMs: grant.ExpiresAtMS, Signature: grant.Signature,
		InputJson: string(inputJSON),
	})
	if err != nil {
		return biz.CapabilityResult{}, err
	}
	result := biz.CapabilityResult{
		Outcome: resp.Outcome, Authoritative: resp.Authoritative,
		Retryable: resp.Retryable, ResultJSON: resp.ResultJson,
		ObjectType: resp.ObjectType, ObjectID: resp.ObjectId,
		ObjectVersion: resp.ObjectVersion,
	}
	if resp.Base != nil && resp.Base.Code != 0 {
		result.Authoritative = false
		if result.Outcome == "" {
			result.Outcome = "FAILED"
		}
		return result, nil
	}
	if resp.EvidenceJson != "" {
		if err := json.Unmarshal([]byte(resp.EvidenceJson), &result.Evidence); err != nil {
			return biz.CapabilityResult{}, err
		}
	}
	return result, nil
}
