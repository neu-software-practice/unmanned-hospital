package biz

import (
	"context"
	"strconv"
	"testing"
	"time"
)

type agentCapabilityStoreFixture struct {
	versions []*AgentCapabilityVersion
}

func (s *agentCapabilityStoreFixture) ListAgentCapabilityVersions(
	context.Context,
) ([]*AgentCapabilityVersion, error) {
	out := make([]*AgentCapabilityVersion, 0, len(s.versions))
	for _, item := range s.versions {
		copy := *item
		out = append(out, &copy)
	}
	return out, nil
}

func TestAgentCapabilityCatalogSupersedesOldVersionsAndExplainsDisablement(t *testing.T) {
	store := &agentCapabilityStoreFixture{versions: []*AgentCapabilityVersion{
		{
			CapabilityID: "inpatient.bed.candidates.read", CapabilityVersion: 1,
			DisplayName: "床位候选", ActorRoles: []string{"AGENT"}, RiskLevel: "L0",
			State: "PUBLISHED", EffectiveFromMS: 1_000,
		},
		{
			CapabilityID: "inpatient.bed.candidates.read", CapabilityVersion: 2,
			DisplayName: "床位候选", ActorRoles: []string{"AGENT"}, RiskLevel: "L0",
			State: "PUBLISHED", EffectiveFromMS: 20_000,
		},
		{
			CapabilityID: "inpatient.care_task.cancel", CapabilityVersion: 3,
			DisplayName: "取消普通护理任务", ActorRoles: []string{"AGENT"},
			RiskLevel: "L2", State: "DISABLED", UnavailableReason: "R3_GATE_NOT_APPROVED",
			EffectiveFromMS: 1_000,
		},
	}}
	service := NewService(Dependencies{AgentCapabilities: store})
	service.now = func() time.Time { return time.UnixMilli(10_000).UTC() }

	items, err := service.ListAgentCapabilities(t.Context(), "AGENT")
	if err != nil {
		t.Fatal(err)
	}
	byKey := make(map[string]*AgentCapabilityDefinition, len(items))
	for _, item := range items {
		byKey[item.CapabilityID+"@"+strconv.FormatInt(item.CapabilityVersion, 10)] = item
	}
	oldBed := byKey["inpatient.bed.candidates.read@1"]
	newBed := byKey["inpatient.bed.candidates.read@2"]
	if oldBed == nil || newBed == nil {
		t.Fatalf("catalog items = %+v", items)
	}
	if oldBed.Enabled || oldBed.UnavailableReason != "SUPERSEDED_BY_VERSION_2" {
		t.Fatalf("old version = %+v", oldBed)
	}
	if newBed.Enabled || newBed.UnavailableReason != "NOT_YET_EFFECTIVE" {
		t.Fatalf("future version = %+v", newBed)
	}
	cancel := byKey["inpatient.care_task.cancel@3"]
	if cancel == nil || cancel.Enabled ||
		cancel.UnavailableReason != "R3_GATE_NOT_APPROVED" {
		t.Fatalf("disabled cancellation = %+v", cancel)
	}
}

func TestAgentCapabilityCatalogReturnsTheLatestEnabledVersionForAnAgent(t *testing.T) {
	store := &agentCapabilityStoreFixture{versions: []*AgentCapabilityVersion{
		{
			CapabilityID: "inpatient.bed.candidates.read", CapabilityVersion: 1,
			DisplayName: "床位候选", ActorRoles: []string{"AGENT"}, RiskLevel: "L0",
			State: "PUBLISHED", EffectiveFromMS: 1_000,
		},
		{
			CapabilityID: "inpatient.bed.candidates.read", CapabilityVersion: 2,
			DisplayName: "床位候选", ActorRoles: []string{"AGENT"}, RiskLevel: "L0",
			State: "PUBLISHED", EffectiveFromMS: 5_000,
		},
		{
			CapabilityID: "patient.inpatient_records.read", CapabilityVersion: 1,
			DisplayName: "患者资料", ActorRoles: []string{"PATIENT"}, RiskLevel: "L0",
			State: "PUBLISHED", EffectiveFromMS: 1_000,
		},
	}}
	service := NewService(Dependencies{AgentCapabilities: store})
	service.now = func() time.Time { return time.UnixMilli(10_000).UTC() }

	item, err := service.ResolveAgentCapability(
		t.Context(), "inpatient.bed.candidates.read", "AGENT",
	)
	if err != nil {
		t.Fatal(err)
	}
	if item.CapabilityVersion != 2 || !item.Enabled {
		t.Fatalf("resolved capability = %+v", item)
	}
	if _, err := service.ResolveAgentCapability(
		t.Context(), "patient.inpatient_records.read", "AGENT",
	); err == nil {
		t.Fatal("agent resolved a patient-only capability")
	}
}
