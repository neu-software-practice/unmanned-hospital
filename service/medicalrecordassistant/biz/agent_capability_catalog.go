package biz

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type AgentCapabilityVersion struct {
	CapabilityID          string
	CapabilityVersion     int64
	DisplayName           string
	Description           string
	ActorRoles            []string
	InputSchemaJSON       string
	OutputSchemaJSON      string
	PreconditionsJSON     string
	RiskLevel             string
	RiskRulesJSON         string
	Reversible            bool
	DefaultReviewRequired bool
	IdempotencyScope      string
	State                 string
	UnavailableReason     string
	ReviewID              string
	ReviewedBy            string
	ReviewedAtMS          int64
	PublishedBy           string
	PublishedAtMS         int64
	EffectiveFromMS       int64
	EffectiveUntilMS      int64
	ChangeReason          string
	RowVersion            int64
	GovernanceID          string
	GovernanceVersion     int64
}

type AgentCapabilityDefinition struct {
	CapabilityID          string
	CapabilityVersion     int64
	DisplayName           string
	Description           string
	ActorRoles            []string
	InputSchemaJSON       string
	OutputSchemaJSON      string
	PreconditionsJSON     string
	RiskLevel             string
	RiskRulesJSON         string
	Reversible            bool
	DefaultReviewRequired bool
	IdempotencyScope      string
	Enabled               bool
	UnavailableReason     string
	ReviewID              string
	ReviewedBy            string
	ReviewedAtMS          int64
	PublishedBy           string
	PublishedAtMS         int64
	EffectiveFromMS       int64
	EffectiveUntilMS      int64
	ChangeReason          string
	RowVersion            int64
	GovernanceID          string
	GovernanceVersion     int64
}

type AgentCapabilityStore interface {
	ListAgentCapabilityVersions(context.Context) ([]*AgentCapabilityVersion, error)
}

func (s *Service) ListAgentCapabilities(
	ctx context.Context, actorRole string,
) ([]*AgentCapabilityDefinition, error) {
	if s.agentCapabilities == nil {
		return nil, errno.ErrInternal.WithMsg("agent capability catalog is unavailable")
	}
	versions, err := s.agentCapabilities.ListAgentCapabilityVersions(ctx)
	if err != nil {
		return nil, err
	}
	nowMS := s.now().UnixMilli()
	latest := make(map[string]int64, len(versions))
	for _, version := range versions {
		if version == nil || strings.TrimSpace(version.CapabilityID) == "" ||
			version.CapabilityVersion <= 0 ||
			version.State == "DRAFT" || version.State == "PENDING_REVIEW" {
			continue
		}
		if version.CapabilityVersion > latest[version.CapabilityID] {
			latest[version.CapabilityID] = version.CapabilityVersion
		}
	}
	out := make([]*AgentCapabilityDefinition, 0, len(versions))
	for _, version := range versions {
		if version == nil || strings.TrimSpace(version.CapabilityID) == "" ||
			version.CapabilityVersion <= 0 ||
			version.State == "DRAFT" || version.State == "PENDING_REVIEW" {
			continue
		}
		if actorRole != "ADMIN" &&
			!slices.Contains(version.ActorRoles, actorRole) {
			continue
		}
		definition := &AgentCapabilityDefinition{
			CapabilityID:      version.CapabilityID,
			CapabilityVersion: version.CapabilityVersion,
			DisplayName:       version.DisplayName, Description: version.Description,
			ActorRoles:        append([]string(nil), version.ActorRoles...),
			InputSchemaJSON:   version.InputSchemaJSON,
			OutputSchemaJSON:  version.OutputSchemaJSON,
			PreconditionsJSON: version.PreconditionsJSON,
			RiskLevel:         version.RiskLevel, RiskRulesJSON: version.RiskRulesJSON,
			Reversible:            version.Reversible,
			DefaultReviewRequired: version.DefaultReviewRequired,
			IdempotencyScope:      version.IdempotencyScope,
			ReviewID:              version.ReviewID, ReviewedBy: version.ReviewedBy,
			ReviewedAtMS: version.ReviewedAtMS,
			PublishedBy:  version.PublishedBy, PublishedAtMS: version.PublishedAtMS,
			EffectiveFromMS:  version.EffectiveFromMS,
			EffectiveUntilMS: version.EffectiveUntilMS,
			ChangeReason:     version.ChangeReason, RowVersion: version.RowVersion,
		}
		definition.Enabled, definition.UnavailableReason =
			agentCapabilityAvailability(
				version, latest[version.CapabilityID], nowMS,
			)
		out = append(out, definition)
	}
	return out, nil
}

func (s *Service) ResolveAgentCapability(
	ctx context.Context, capabilityID, actorRole string,
) (*AgentCapabilityDefinition, error) {
	items, err := s.ListAgentCapabilities(ctx, actorRole)
	if err != nil {
		return nil, err
	}
	var selected *AgentCapabilityDefinition
	for _, item := range items {
		if item.CapabilityID != capabilityID {
			continue
		}
		if selected == nil || item.CapabilityVersion > selected.CapabilityVersion {
			selected = item
		}
	}
	if selected == nil {
		return nil, errno.ErrNotFound.WithMsg("agent capability is not in the catalog")
	}
	if !selected.Enabled {
		reason := selected.UnavailableReason
		if reason == "" {
			reason = "CAPABILITY_DISABLED"
		}
		return nil, errno.ErrInvalidParam.WithMsg(
			"agent capability is unavailable: " + reason,
		)
	}
	return selected, nil
}

func agentCapabilityAvailability(
	version *AgentCapabilityVersion, latestVersion, nowMS int64,
) (bool, string) {
	if version.CapabilityVersion < latestVersion {
		return false, "SUPERSEDED_BY_VERSION_" +
			strconv.FormatInt(latestVersion, 10)
	}
	if version.State != "PUBLISHED" {
		if strings.TrimSpace(version.UnavailableReason) != "" {
			return false, strings.TrimSpace(version.UnavailableReason)
		}
		if version.State == "" {
			return false, "CAPABILITY_DISABLED"
		}
		return false, version.State
	}
	if version.EffectiveFromMS > nowMS {
		return false, "NOT_YET_EFFECTIVE"
	}
	if version.EffectiveUntilMS > 0 && version.EffectiveUntilMS <= nowMS {
		return false, "EFFECTIVE_WINDOW_ENDED"
	}
	return true, ""
}
