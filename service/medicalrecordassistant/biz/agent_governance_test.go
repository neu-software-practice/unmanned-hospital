package biz

import (
	"context"
	"testing"
	"time"

	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type agentGovernanceMemoryStore struct {
	records   map[string]*AgentCapabilityGovernance
	approvals map[string][]*AgentGovernanceApproval
}

func newAgentGovernanceMemoryStore() *agentGovernanceMemoryStore {
	return &agentGovernanceMemoryStore{
		records:   map[string]*AgentCapabilityGovernance{},
		approvals: map[string][]*AgentGovernanceApproval{},
	}
}

func (s *agentGovernanceMemoryStore) CreateAgentGovernance(
	_ context.Context, item *AgentCapabilityGovernance,
) (*AgentCapabilityGovernance, error) {
	copy := *item
	s.records[item.GovernanceID] = &copy
	return &copy, nil
}

func (s *agentGovernanceMemoryStore) GetAgentGovernance(
	_ context.Context, id string,
) (*AgentCapabilityGovernance, error) {
	item := s.records[id]
	if item == nil {
		return nil, errno.ErrNotFound
	}
	copy := *item
	copy.Approvals = append([]*AgentGovernanceApproval(nil), s.approvals[id]...)
	return &copy, nil
}

func (s *agentGovernanceMemoryStore) ListAgentGovernance(
	context.Context, AgentGovernanceFilter,
) ([]*AgentCapabilityGovernance, error) {
	out := make([]*AgentCapabilityGovernance, 0, len(s.records))
	for id, item := range s.records {
		copy := *item
		copy.Approvals = append([]*AgentGovernanceApproval(nil), s.approvals[id]...)
		out = append(out, &copy)
	}
	return out, nil
}

func (s *agentGovernanceMemoryStore) SaveAgentGovernanceApproval(
	_ context.Context, approval *AgentGovernanceApproval,
) (*AgentGovernanceApproval, error) {
	s.approvals[approval.GovernanceID] = append(
		s.approvals[approval.GovernanceID], approval,
	)
	copy := *approval
	return &copy, nil
}

func (s *agentGovernanceMemoryStore) SaveAgentGovernance(
	_ context.Context, item *AgentCapabilityGovernance, expectedVersion int64,
) (*AgentCapabilityGovernance, error) {
	current := s.records[item.GovernanceID]
	if current == nil || current.Version != expectedVersion {
		return nil, errno.ErrSessionBusy
	}
	copy := *item
	copy.Version = expectedVersion + 1
	s.records[item.GovernanceID] = &copy
	stored := copy
	stored.Approvals = append(
		[]*AgentGovernanceApproval(nil), s.approvals[item.GovernanceID]...,
	)
	return &stored, nil
}

func governanceDraftFixture() AgentGovernanceCreateInput {
	return AgentGovernanceCreateInput{
		ActorID: "OWNER-1", GovernanceID: "GOV-1",
		CapabilityID: "inpatient.cpoe.order.create", CapabilityVersion: 1,
		HospitalID: "H1", CampusID: "C1", DepartmentID: "D1",
		WardID: "WARD-1", NurseStationID: "NS-1", ShiftScope: "SHIFT-1",
		DataFields:         []string{"encounter_no", "order_type", "items", "reason"},
		ModelName:          "deterministic-workflow",
		PromptVersion:      "governed.cpoe.v1",
		CatalogVersion:     "1",
		PolicyVersion:      "AGENT_L3_POLICY_V1",
		ResponsibleActorID: "LEAD-1",
		EffectiveFromMS:    1_000, ExpiresAtMS: 100_000, ReviewAtMS: 50_000,
		MetricsJSON:        `{"shadow_agreement_rate":0.98,"takeover_rate":0.02}`,
		StopThresholdsJSON: `{"version_conflicts":3,"manual_overrides":5}`,
		RequestID:          "create-governance-1",
	}
}

func TestAgentGovernanceRequiresSixIndependentApprovalsBeforeActivation(t *testing.T) {
	store := newAgentGovernanceMemoryStore()
	svc := NewService(Dependencies{AgentGovernance: store})
	svc.now = func() time.Time { return time.UnixMilli(1_000).UTC() }
	item, err := svc.CreateAgentGovernance(t.Context(), governanceDraftFixture())
	if err != nil {
		t.Fatal(err)
	}
	if item.State != AgentGovernanceDraft {
		t.Fatalf("created governance state=%s", item.State)
	}
	domains := []string{
		AgentApprovalMedical, AgentApprovalNursing, AgentApprovalQuality,
		AgentApprovalPrivacy, AgentApprovalSecurity, AgentApprovalInstitutionLead,
	}
	for index, domain := range domains[:5] {
		item, err = svc.DecideAgentGovernanceApproval(
			t.Context(), AgentGovernanceApprovalInput{
				GovernanceID: item.GovernanceID, Domain: domain,
				ReviewerID:   "REVIEWER-" + string(rune('A'+index)),
				Decision:     AgentGovernanceApprovalApprove,
				EvidenceHash: "evidence-" + domain, Reason: "approved",
				RequestID: "approval-" + domain,
			},
		)
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, err := svc.ActivateAgentGovernance(
		t.Context(), AgentGovernanceStateInput{
			GovernanceID: item.GovernanceID, ExpectedVersion: item.Version,
			ActorID: "ACTIVATOR-1", RequestID: "activate-incomplete",
		},
	); err == nil {
		t.Fatal("activated governance without institution lead approval")
	}
	item, err = svc.DecideAgentGovernanceApproval(
		t.Context(), AgentGovernanceApprovalInput{
			GovernanceID: item.GovernanceID,
			Domain:       AgentApprovalInstitutionLead,
			ReviewerID:   "LEAD-REVIEWER",
			Decision:     AgentGovernanceApprovalApprove,
			EvidenceHash: "evidence-lead", Reason: "approved",
			RequestID: "approval-lead",
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	item, err = svc.ActivateAgentGovernance(
		t.Context(), AgentGovernanceStateInput{
			GovernanceID: item.GovernanceID, ExpectedVersion: item.Version,
			ActorID: "ACTIVATOR-1", RequestID: "activate-complete",
		},
	)
	if err != nil || item.State != AgentGovernanceActive {
		t.Fatalf("activated governance=%+v err=%v", item, err)
	}
}

func TestAgentGovernanceResolutionFailsClosedForVersionOrEmergencyStop(t *testing.T) {
	store := newAgentGovernanceMemoryStore()
	svc := NewService(Dependencies{AgentGovernance: store})
	nowMS := int64(10_000)
	svc.now = func() time.Time { return time.UnixMilli(nowMS).UTC() }
	draft := governanceDraftFixture()
	item, err := svc.CreateAgentGovernance(t.Context(), draft)
	if err != nil {
		t.Fatal(err)
	}
	for index, domain := range []string{
		AgentApprovalMedical, AgentApprovalNursing, AgentApprovalQuality,
		AgentApprovalPrivacy, AgentApprovalSecurity, AgentApprovalInstitutionLead,
	} {
		item, err = svc.DecideAgentGovernanceApproval(
			t.Context(), AgentGovernanceApprovalInput{
				GovernanceID: item.GovernanceID, Domain: domain,
				ReviewerID:   "REVIEWER-" + string(rune('A'+index)),
				Decision:     AgentGovernanceApprovalApprove,
				EvidenceHash: "evidence-" + domain, Reason: "approved",
				RequestID: "resolve-approval-" + domain,
			},
		)
		if err != nil {
			t.Fatal(err)
		}
	}
	item, err = svc.ActivateAgentGovernance(
		t.Context(), AgentGovernanceStateInput{
			GovernanceID: item.GovernanceID, ExpectedVersion: item.Version,
			ActorID: "ACTIVATOR-1", RequestID: "resolve-activate",
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	query := AgentGovernanceResolutionQuery{
		CapabilityID: item.CapabilityID, CapabilityVersion: item.CapabilityVersion,
		HospitalID: "H1", CampusID: "C1", DepartmentID: "D1",
		WardID: "WARD-1", NurseStationID: "NS-1", ShiftID: "SHIFT-1",
		ModelName: item.ModelName, PromptVersion: item.PromptVersion,
		CatalogVersion: item.CatalogVersion, PolicyVersion: item.PolicyVersion,
		AtMS: 10_000,
	}
	resolved, err := svc.ResolveAgentGovernance(t.Context(), query)
	if err != nil || resolved.GovernanceID != item.GovernanceID {
		t.Fatalf("resolved=%+v err=%v", resolved, err)
	}
	changed := query
	changed.PromptVersion = "unapproved-prompt.v2"
	if _, err := svc.ResolveAgentGovernance(
		t.Context(), changed,
	); err == nil {
		t.Fatal("resolved capability for an unapproved prompt version")
	}
	stopped, err := svc.SetAgentGovernanceState(
		t.Context(), AgentGovernanceStateInput{
			GovernanceID: item.GovernanceID, ExpectedVersion: resolved.Version,
			ActorID: "LEAD-1", Action: "EMERGENCY_STOP",
			Reason: "clinical safety stop", RequestID: "stop-governance",
		},
	)
	if err != nil || stopped.State != AgentGovernanceEmergencyStopped {
		t.Fatalf("stopped governance=%+v err=%v", stopped, err)
	}
	if _, err := svc.ResolveAgentGovernance(
		t.Context(), query,
	); err == nil {
		t.Fatal("resolved capability after emergency stop")
	}
}

func TestGovernedCapabilityResolutionNeverEnablesCatalogWithoutApprovedRecord(t *testing.T) {
	governanceStore := newAgentGovernanceMemoryStore()
	capabilityStore := &agentCapabilityStoreFixture{versions: []*AgentCapabilityVersion{{
		CapabilityID: "inpatient.cpoe.order.create", CapabilityVersion: 1,
		ActorRoles: []string{"AGENT"}, RiskLevel: "L3", State: "DISABLED",
		UnavailableReason: "GOVERNANCE_APPROVAL_REQUIRED",
	}}}
	svc := NewService(Dependencies{
		AgentGovernance: governanceStore, AgentCapabilities: capabilityStore,
	})
	svc.now = func() time.Time { return time.UnixMilli(10_000).UTC() }
	query := AgentGovernedCapabilityQuery{
		AgentGovernanceResolutionQuery: AgentGovernanceResolutionQuery{
			CapabilityID: "inpatient.cpoe.order.create", CapabilityVersion: 1,
			HospitalID: "H1", CampusID: "C1", DepartmentID: "D1",
			WardID: "WARD-1", NurseStationID: "NS-1", ShiftID: "SHIFT-1",
			ModelName: "deterministic-workflow", PromptVersion: "v1",
			CatalogVersion: "1", PolicyVersion: "AGENT_L3_POLICY_V1",
			AtMS: 10_000,
		},
		ActorRole: "AGENT",
	}
	if _, _, err := svc.ResolveAgentGovernedCapability(
		t.Context(), query,
	); err == nil {
		t.Fatal("disabled catalog capability resolved without governance")
	}
	draft := governanceDraftFixture()
	draft.PromptVersion = "v1"
	item, err := svc.CreateAgentGovernance(t.Context(), draft)
	if err != nil {
		t.Fatal(err)
	}
	for index, domain := range []string{
		AgentApprovalMedical, AgentApprovalNursing, AgentApprovalQuality,
		AgentApprovalPrivacy, AgentApprovalSecurity, AgentApprovalInstitutionLead,
	} {
		item, err = svc.DecideAgentGovernanceApproval(
			t.Context(), AgentGovernanceApprovalInput{
				GovernanceID: item.GovernanceID, Domain: domain,
				ReviewerID:   "CATALOG-REVIEWER-" + string(rune('A'+index)),
				Decision:     AgentGovernanceApprovalApprove,
				EvidenceHash: "evidence-" + domain, Reason: "approved",
				RequestID: "catalog-approval-" + domain,
			},
		)
		if err != nil {
			t.Fatal(err)
		}
	}
	item, err = svc.ActivateAgentGovernance(
		t.Context(), AgentGovernanceStateInput{
			GovernanceID: item.GovernanceID, ExpectedVersion: item.Version,
			ActorID: "CATALOG-ACTIVATOR", RequestID: "catalog-activate",
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	definition, governance, err := svc.ResolveAgentGovernedCapability(
		t.Context(), query,
	)
	if err != nil || definition == nil || governance == nil ||
		!definition.Enabled ||
		definition.GovernanceID != item.GovernanceID ||
		definition.GovernanceVersion != item.Version {
		t.Fatalf("definition=%+v governance=%+v err=%v",
			definition, governance, err)
	}
}
