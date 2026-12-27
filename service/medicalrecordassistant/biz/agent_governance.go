package biz

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

const (
	AgentGovernanceDraft            = "DRAFT"
	AgentGovernancePendingReview    = "PENDING_REVIEW"
	AgentGovernanceActive           = "ACTIVE"
	AgentGovernanceSuspended        = "SUSPENDED"
	AgentGovernanceEmergencyStopped = "EMERGENCY_STOPPED"
	AgentGovernanceExpired          = "EXPIRED"
	AgentGovernanceRevoked          = "REVOKED"
	AgentGovernanceApprovalApprove  = "APPROVED"
	AgentGovernanceApprovalReject   = "REJECTED"
	AgentApprovalMedical            = "MEDICAL"
	AgentApprovalNursing            = "NURSING"
	AgentApprovalQuality            = "QUALITY"
	AgentApprovalPrivacy            = "PRIVACY"
	AgentApprovalSecurity           = "SECURITY"
	AgentApprovalInstitutionLead    = "INSTITUTION_LEAD"
)

var agentGovernanceApprovalDomains = []string{
	AgentApprovalMedical,
	AgentApprovalNursing,
	AgentApprovalQuality,
	AgentApprovalPrivacy,
	AgentApprovalSecurity,
	AgentApprovalInstitutionLead,
}

type AgentCapabilityGovernance struct {
	GovernanceID       string
	CapabilityID       string
	CapabilityVersion  int64
	HospitalID         string
	CampusID           string
	DepartmentID       string
	WardID             string
	NurseStationID     string
	ShiftScope         string
	DataFields         []string
	ModelName          string
	PromptVersion      string
	CatalogVersion     string
	PolicyVersion      string
	RiskLevel          string
	State              string
	ResponsibleActorID string
	CreatedBy          string
	EffectiveFromMS    int64
	ExpiresAtMS        int64
	ReviewAtMS         int64
	MetricsJSON        string
	StopThresholdsJSON string
	RequestID          string
	CreatedAtMS        int64
	UpdatedAtMS        int64
	Version            int64
	UpdatedBy          string
	Approvals          []*AgentGovernanceApproval
}

type AgentGovernanceApproval struct {
	GovernanceID string
	Domain       string
	ReviewerID   string
	Decision     string
	EvidenceHash string
	Reason       string
	RequestID    string
	ReviewedAtMS int64
	Version      int64
}

type AgentGovernanceCreateInput struct {
	ActorID            string
	GovernanceID       string
	CapabilityID       string
	CapabilityVersion  int64
	HospitalID         string
	CampusID           string
	DepartmentID       string
	WardID             string
	NurseStationID     string
	ShiftScope         string
	DataFields         []string
	ModelName          string
	PromptVersion      string
	CatalogVersion     string
	PolicyVersion      string
	RiskLevel          string
	ResponsibleActorID string
	EffectiveFromMS    int64
	ExpiresAtMS        int64
	ReviewAtMS         int64
	MetricsJSON        string
	StopThresholdsJSON string
	RequestID          string
}

type AgentGovernanceApprovalInput struct {
	GovernanceID string
	Domain       string
	ReviewerID   string
	Decision     string
	EvidenceHash string
	Reason       string
	RequestID    string
}

type AgentGovernanceStateInput struct {
	GovernanceID    string
	ExpectedVersion int64
	ActorID         string
	Action          string
	Reason          string
	RequestID       string
}

type AgentGovernanceResolutionQuery struct {
	CapabilityID      string
	CapabilityVersion int64
	HospitalID        string
	CampusID          string
	DepartmentID      string
	WardID            string
	NurseStationID    string
	ShiftID           string
	ModelName         string
	PromptVersion     string
	CatalogVersion    string
	PolicyVersion     string
	AtMS              int64
}

type AgentGovernedCapabilityQuery struct {
	AgentGovernanceResolutionQuery
	ActorRole string
}

type AgentGovernanceFilter struct {
	CapabilityID string
	HospitalID   string
	State        string
	Limit        int32
	Offset       int32
}

type AgentGovernanceStore interface {
	CreateAgentGovernance(
		context.Context, *AgentCapabilityGovernance,
	) (*AgentCapabilityGovernance, error)
	GetAgentGovernance(
		context.Context, string,
	) (*AgentCapabilityGovernance, error)
	ListAgentGovernance(
		context.Context, AgentGovernanceFilter,
	) ([]*AgentCapabilityGovernance, error)
	SaveAgentGovernanceApproval(
		context.Context, *AgentGovernanceApproval,
	) (*AgentGovernanceApproval, error)
	SaveAgentGovernance(
		context.Context, *AgentCapabilityGovernance, int64,
	) (*AgentCapabilityGovernance, error)
}

func (s *Service) CreateAgentGovernance(
	ctx context.Context, input AgentGovernanceCreateInput,
) (*AgentCapabilityGovernance, error) {
	if s.agentGovernance == nil ||
		!validText(input.ActorID, 64) ||
		!validText(input.GovernanceID, 64) ||
		!validText(input.CapabilityID, 128) ||
		input.CapabilityVersion <= 0 ||
		!validText(input.HospitalID, 64) ||
		!validText(input.CampusID, 64) ||
		!validText(input.DepartmentID, 64) ||
		!validText(input.WardID, 64) ||
		!validText(input.NurseStationID, 64) ||
		!validText(input.ShiftScope, 64) ||
		len(input.DataFields) == 0 ||
		!validText(input.ModelName, 128) ||
		!validText(input.PromptVersion, 128) ||
		!validText(input.CatalogVersion, 64) ||
		!validText(input.PolicyVersion, 128) ||
		!validText(input.ResponsibleActorID, 64) ||
		input.EffectiveFromMS <= 0 ||
		input.ExpiresAtMS <= input.EffectiveFromMS ||
		input.ReviewAtMS <= input.EffectiveFromMS ||
		input.ReviewAtMS > input.ExpiresAtMS ||
		!json.Valid([]byte(input.MetricsJSON)) ||
		!json.Valid([]byte(input.StopThresholdsJSON)) ||
		!validText(input.RequestID, 128) {
		return nil, errno.ErrInvalidParam
	}
	risk := input.RiskLevel
	if risk == "" {
		risk = "L3"
	}
	nowMS := s.now().UnixMilli()
	item := &AgentCapabilityGovernance{
		GovernanceID: input.GovernanceID, CapabilityID: input.CapabilityID,
		CapabilityVersion: input.CapabilityVersion,
		HospitalID:        input.HospitalID, CampusID: strings.TrimSpace(input.CampusID),
		DepartmentID: input.DepartmentID, WardID: input.WardID,
		NurseStationID: input.NurseStationID,
		ShiftScope:     strings.TrimSpace(input.ShiftScope),
		DataFields:     append([]string(nil), input.DataFields...),
		ModelName:      input.ModelName, PromptVersion: input.PromptVersion,
		CatalogVersion: input.CatalogVersion, PolicyVersion: input.PolicyVersion,
		RiskLevel: risk, State: AgentGovernanceDraft,
		ResponsibleActorID: input.ResponsibleActorID, CreatedBy: input.ActorID,
		EffectiveFromMS: input.EffectiveFromMS, ExpiresAtMS: input.ExpiresAtMS,
		ReviewAtMS: input.ReviewAtMS, MetricsJSON: input.MetricsJSON,
		StopThresholdsJSON: input.StopThresholdsJSON, RequestID: input.RequestID,
		CreatedAtMS: nowMS, UpdatedAtMS: nowMS, Version: 1,
	}
	return s.agentGovernance.CreateAgentGovernance(ctx, item)
}

func (s *Service) DecideAgentGovernanceApproval(
	ctx context.Context, input AgentGovernanceApprovalInput,
) (*AgentCapabilityGovernance, error) {
	if s.agentGovernance == nil ||
		!validText(input.GovernanceID, 64) ||
		!validText(input.ReviewerID, 64) ||
		!validText(input.EvidenceHash, 128) ||
		!validText(input.Reason, 1000) ||
		!validText(input.RequestID, 128) ||
		!validText(input.Domain, 64) ||
		(input.Decision != AgentGovernanceApprovalApprove &&
			input.Decision != AgentGovernanceApprovalReject) ||
		!validGovernanceDomain(input.Domain) {
		return nil, errno.ErrInvalidParam
	}
	item, err := s.agentGovernance.GetAgentGovernance(ctx, input.GovernanceID)
	if err != nil {
		return nil, err
	}
	if item.State != AgentGovernanceDraft &&
		item.State != AgentGovernancePendingReview {
		return nil, errno.ErrSessionBusy.WithMsg("governance is not awaiting review")
	}
	if input.ReviewerID == item.CreatedBy ||
		input.ReviewerID == item.ResponsibleActorID {
		return nil, errno.ErrInvalidParam.WithMsg(
			"requester or responsible actor cannot approve governance",
		)
	}
	for _, approval := range item.Approvals {
		if approval.ReviewerID == input.ReviewerID {
			return nil, errno.ErrInvalidParam.WithMsg(
				"one reviewer cannot approve multiple governance domains",
			)
		}
	}
	nowMS := s.now().UnixMilli()
	approval, err := s.agentGovernance.SaveAgentGovernanceApproval(
		ctx, &AgentGovernanceApproval{
			GovernanceID: item.GovernanceID, Domain: input.Domain,
			ReviewerID: input.ReviewerID, Decision: input.Decision,
			EvidenceHash: input.EvidenceHash, Reason: strings.TrimSpace(input.Reason),
			RequestID: input.RequestID, ReviewedAtMS: nowMS, Version: 1,
		},
	)
	if err != nil {
		return nil, err
	}
	if approval.Decision == AgentGovernanceApprovalReject {
		item.State = AgentGovernanceRevoked
	} else if item.State == AgentGovernanceDraft {
		item.State = AgentGovernancePendingReview
	}
	item.UpdatedAtMS = nowMS
	item.UpdatedBy = input.ReviewerID
	return s.agentGovernance.SaveAgentGovernance(
		ctx, item, item.Version,
	)
}

func (s *Service) ActivateAgentGovernance(
	ctx context.Context, input AgentGovernanceStateInput,
) (*AgentCapabilityGovernance, error) {
	if s.agentGovernance == nil ||
		!validText(input.GovernanceID, 64) ||
		input.ExpectedVersion <= 0 ||
		!validText(input.ActorID, 64) ||
		!validText(input.RequestID, 128) {
		return nil, errno.ErrInvalidParam
	}
	item, err := s.agentGovernance.GetAgentGovernance(ctx, input.GovernanceID)
	if err != nil {
		return nil, err
	}
	if item.Version != input.ExpectedVersion ||
		(item.State != AgentGovernanceDraft &&
			item.State != AgentGovernancePendingReview) {
		return nil, errno.ErrSessionBusy.WithMsg("governance version or state conflict")
	}
	if input.ActorID == item.CreatedBy ||
		input.ActorID == item.ResponsibleActorID {
		return nil, errno.ErrInvalidParam.WithMsg(
			"activation requires separation from requester and responsible actor",
		)
	}
	if !governanceApprovalsComplete(item) {
		return nil, errno.ErrInvalidParam.WithMsg(
			"all six independent governance approvals are required",
		)
	}
	for _, approval := range item.Approvals {
		if approval.ReviewerID == input.ActorID {
			return nil, errno.ErrInvalidParam.WithMsg(
				"activation requires separation from reviewers",
			)
		}
	}
	item.State = AgentGovernanceActive
	item.UpdatedAtMS = s.now().UnixMilli()
	item.UpdatedBy = input.ActorID
	return s.agentGovernance.SaveAgentGovernance(
		ctx, item, item.Version,
	)
}

func (s *Service) SetAgentGovernanceState(
	ctx context.Context, input AgentGovernanceStateInput,
) (*AgentCapabilityGovernance, error) {
	if s.agentGovernance == nil ||
		!validText(input.GovernanceID, 64) ||
		input.ExpectedVersion <= 0 ||
		!validText(input.ActorID, 64) ||
		!validText(input.Reason, 1000) ||
		!validText(input.RequestID, 128) {
		return nil, errno.ErrInvalidParam
	}
	item, err := s.agentGovernance.GetAgentGovernance(ctx, input.GovernanceID)
	if err != nil {
		return nil, err
	}
	if item.Version != input.ExpectedVersion {
		return nil, errno.ErrSessionBusy.WithMsg("governance version conflict")
	}
	switch input.Action {
	case "SUSPEND":
		item.State = AgentGovernanceSuspended
	case "EMERGENCY_STOP":
		item.State = AgentGovernanceEmergencyStopped
	case "REVOKE":
		item.State = AgentGovernanceRevoked
	default:
		return nil, errno.ErrInvalidParam
	}
	item.UpdatedAtMS = s.now().UnixMilli()
	item.UpdatedBy = input.ActorID
	return s.agentGovernance.SaveAgentGovernance(
		ctx, item, item.Version,
	)
}

func (s *Service) ResolveAgentGovernance(
	ctx context.Context, query AgentGovernanceResolutionQuery,
) (*AgentCapabilityGovernance, error) {
	if s.agentGovernance == nil ||
		!validText(query.CapabilityID, 128) ||
		query.CapabilityVersion <= 0 ||
		!validText(query.HospitalID, 64) ||
		!validText(query.ModelName, 128) ||
		!validText(query.PromptVersion, 128) ||
		!validText(query.CatalogVersion, 64) ||
		!validText(query.PolicyVersion, 128) {
		return nil, errno.ErrInvalidParam
	}
	nowMS := query.AtMS
	if nowMS <= 0 {
		nowMS = s.now().UnixMilli()
	}
	items, err := s.agentGovernance.ListAgentGovernance(
		ctx, AgentGovernanceFilter{
			CapabilityID: query.CapabilityID, HospitalID: query.HospitalID,
			State: AgentGovernanceActive,
		},
	)
	if err != nil {
		return nil, err
	}
	for _, item := range items {
		if governanceMatchesQuery(item, query, nowMS) &&
			governanceApprovalsComplete(item) {
			copy := *item
			copy.Approvals = append([]*AgentGovernanceApproval(nil), item.Approvals...)
			return &copy, nil
		}
	}
	return nil, errno.ErrNotFound.WithMsg(
		"no active valid hospital governance record for capability version",
	)
}

func (s *Service) GetAgentGovernance(
	ctx context.Context, id string,
) (*AgentCapabilityGovernance, error) {
	if s.agentGovernance == nil || !validText(id, 64) {
		return nil, errno.ErrInvalidParam
	}
	return s.agentGovernance.GetAgentGovernance(ctx, id)
}

func (s *Service) ListAgentGovernance(
	ctx context.Context, filter AgentGovernanceFilter,
) ([]*AgentCapabilityGovernance, error) {
	if s.agentGovernance == nil || filter.Offset < 0 ||
		(filter.State != "" &&
			filter.State != AgentGovernanceDraft &&
			filter.State != AgentGovernancePendingReview &&
			filter.State != AgentGovernanceActive &&
			filter.State != AgentGovernanceSuspended &&
			filter.State != AgentGovernanceEmergencyStopped &&
			filter.State != AgentGovernanceExpired &&
			filter.State != AgentGovernanceRevoked) {
		return nil, errno.ErrInvalidParam
	}
	return s.agentGovernance.ListAgentGovernance(ctx, filter)
}

func (s *Service) ResolveAgentGovernedCapability(
	ctx context.Context, query AgentGovernedCapabilityQuery,
) (*AgentCapabilityDefinition, *AgentCapabilityGovernance, error) {
	if s.agentCapabilities == nil || s.agentGovernance == nil ||
		!validText(query.CapabilityID, 128) ||
		query.CapabilityVersion <= 0 ||
		!validText(query.ActorRole, 32) {
		return nil, nil, errno.ErrInvalidParam
	}
	items, err := s.ListAgentCapabilities(ctx, "ADMIN")
	if err != nil {
		return nil, nil, err
	}
	var definition *AgentCapabilityDefinition
	for _, item := range items {
		if item.CapabilityID == query.CapabilityID &&
			item.CapabilityVersion == query.CapabilityVersion {
			definition = item
			break
		}
	}
	if definition == nil ||
		(query.ActorRole != "ADMIN" &&
			!containsString(definition.ActorRoles, query.ActorRole)) {
		return nil, nil, errno.ErrNotFound.WithMsg(
			"capability version does not exist for the requested role",
		)
	}
	governance, err := s.ResolveAgentGovernance(
		ctx, query.AgentGovernanceResolutionQuery,
	)
	if err != nil {
		return nil, nil, err
	}
	resolved := *definition
	resolved.Enabled = true
	resolved.UnavailableReason = ""
	resolved.GovernanceID = governance.GovernanceID
	resolved.GovernanceVersion = governance.Version
	return &resolved, governance, nil
}

func governanceMatchesQuery(
	item *AgentCapabilityGovernance,
	query AgentGovernanceResolutionQuery, nowMS int64,
) bool {
	return item != nil &&
		item.State == AgentGovernanceActive &&
		item.CapabilityID == query.CapabilityID &&
		item.CapabilityVersion == query.CapabilityVersion &&
		item.HospitalID == query.HospitalID &&
		governanceScopeMatches(item.CampusID, query.CampusID) &&
		governanceScopeMatches(item.DepartmentID, query.DepartmentID) &&
		governanceScopeMatches(item.WardID, query.WardID) &&
		governanceScopeMatches(item.NurseStationID, query.NurseStationID) &&
		governanceScopeMatches(item.ShiftScope, query.ShiftID) &&
		item.ModelName == query.ModelName &&
		item.PromptVersion == query.PromptVersion &&
		item.CatalogVersion == query.CatalogVersion &&
		item.PolicyVersion == query.PolicyVersion &&
		item.EffectiveFromMS <= nowMS &&
		item.ExpiresAtMS > nowMS &&
		item.ReviewAtMS > nowMS
}

func governanceScopeMatches(approved, actual string) bool {
	return approved == "*" || (approved != "" && approved == actual)
}

func governanceApprovalsComplete(item *AgentCapabilityGovernance) bool {
	if item == nil || len(item.Approvals) < len(agentGovernanceApprovalDomains) {
		return false
	}
	reviewers := map[string]struct{}{}
	approved := map[string]struct{}{}
	for _, approval := range item.Approvals {
		if approval == nil ||
			approval.Decision != AgentGovernanceApprovalApprove ||
			approval.EvidenceHash == "" ||
			approval.ReviewerID == "" ||
			approval.ReviewerID == item.CreatedBy ||
			approval.ReviewerID == item.ResponsibleActorID {
			return false
		}
		if _, duplicate := reviewers[approval.ReviewerID]; duplicate {
			return false
		}
		reviewers[approval.ReviewerID] = struct{}{}
		approved[approval.Domain] = struct{}{}
	}
	for _, domain := range agentGovernanceApprovalDomains {
		if _, ok := approved[domain]; !ok {
			return false
		}
	}
	return true
}

func validGovernanceDomain(domain string) bool {
	for _, allowed := range agentGovernanceApprovalDomains {
		if allowed == domain {
			return true
		}
	}
	return false
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
