package coreclient

import (
	"context"
	"testing"

	"github.com/cloudwego/kitex/client/callopt"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/base"
	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant/medicalrecordassistantservice"
	"github.com/neu-software-practice/unmanned-hospital/pkg/agentcapability"
	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordagent/biz"
)

type capabilityStub struct {
	medicalrecordassistantservice.Client
	request  *mra.AgentCapabilityReq
	response *mra.AgentCapabilityResp
}

func (s *capabilityStub) ListAgentCapabilities(
	_ context.Context, _ *mra.ListAgentCapabilitiesReq, _ ...callopt.Option,
) (*mra.ListAgentCapabilitiesResp, error) {
	return &mra.ListAgentCapabilitiesResp{
		Base: &base.BaseResp{Code: 0, Msg: "ok"},
		Capabilities: []*mra.AgentCapabilityDefinitionDTO{{
			CapabilityId: "inpatient.bed.candidates.read",
			CapabilityVersion: 3, RiskLevel: "L0", Enabled: true,
			IdempotencyScope: "task-action",
		}},
	}, nil
}

func (s *capabilityStub) InvokeAgentCapability(
	_ context.Context, req *mra.AgentCapabilityReq, _ ...callopt.Option,
) (*mra.AgentCapabilityResp, error) {
	copy := *req
	s.request = &copy
	return s.response, nil
}

func TestListCapabilitiesMirrorsCoreCatalogWithoutLocalRegistration(t *testing.T) {
	client := New(&capabilityStub{})
	items, err := client.ListAgentCapabilities(t.Context(), "AGENT")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].CapabilityID != "inpatient.bed.candidates.read" ||
		items[0].Version != 3 || !items[0].Enabled {
		t.Fatalf("capabilities = %+v", items)
	}
}

func TestInvokeMapsSignedGrantAndReturnsStructuredEvidence(t *testing.T) {
	stub := &capabilityStub{response: &mra.AgentCapabilityResp{
		Base: &base.BaseResp{Code: 0, Msg: "ok"}, Outcome: "SUCCEEDED", Authoritative: true,
		ResultJson:   `{"records":[{"record_id":"REC-1"}]}`,
		EvidenceJson: `[{"type":"inpatient_record","id":"REC-1","version":2,"field":"record"}]`,
	}}
	client := New(stub)
	grant := agentcapability.Grant{
		GrantID: "GRANT-1", TaskID: "TASK-1", DelegationID: "DELEGATION-1",
		CapabilityID: "patient.inpatient_records.read", CapabilityVer: 1,
		ActorID: "P1", ActorRole: "PATIENT", ObjectType: "patient", ObjectID: "P1",
		PlanHash: "plan", IdempotencyKey: "idem", IssuedAtMS: 1_000,
		ExpiresAtMS: 2_000, Signature: "signature",
	}
	result, err := client.Invoke(t.Context(), biz.Invocation{
		Grant: grant, CapabilityID: grant.CapabilityID,
		CapabilityVer: 1, Input: map[string]any{"patient_id": "P1", "limit": 10},
	})
	if err != nil {
		t.Fatal(err)
	}
	if stub.request == nil || stub.request.ActorId != "P1" ||
		stub.request.Signature != "signature" ||
		stub.request.InputJson == "" {
		t.Fatalf("mapped core request=%+v", stub.request)
	}
	if result.Outcome != "SUCCEEDED" || !result.Authoritative ||
		len(result.Evidence) != 1 || result.Evidence[0].ID != "REC-1" {
		t.Fatalf("mapped capability result=%+v", result)
	}
}
