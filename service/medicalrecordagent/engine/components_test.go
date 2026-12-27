package engine

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordagent/biz"
)

func TestTemplateGeneratorUsesOnlySuppliedEvidenceAndStatesEmptyData(t *testing.T) {
	generator := TemplateGenerator{}
	result, err := generator.Generate(t.Context(), biz.GenerationInput{
		TaskID: "TASK-1", Goal: "总结住院资料",
		DataJSON: `{"encounter":{"encounter_no":"ENC-1","status":"IN_HOSPITAL"},` +
			`"documents":[{"document_id":"DOC-1","title":"出院小结","status":"DRAFT"}]}`,
		Evidence: []biz.EvidenceRef{
			{Type: "encounter", ID: "ENC-1", Version: 4, Field: "encounter"},
			{Type: "document", ID: "DOC-1", Version: 3, Field: "current_version"},
		},
		Draft: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(result.Content, "ENC-1") ||
		!strings.Contains(result.Content, "出院小结") ||
		len(result.Citations) != 2 ||
		result.Citations[0].ID != "ENC-1" ||
		result.Citations[1].ID != "DOC-1" {
		t.Fatalf("template result=%+v", result)
	}

	empty, err := generator.Generate(t.Context(), biz.GenerationInput{
		TaskID: "TASK-2", Goal: "总结住院资料", DataJSON: `{}`,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(empty.Content, "资料不足") || len(empty.Citations) != 0 {
		t.Fatalf("empty template result=%+v", empty)
	}
}

func TestTemplateGeneratorIncludesAuthorizedPrescriptionContent(t *testing.T) {
	result, err := TemplateGenerator{}.Generate(t.Context(), biz.GenerationInput{
		Goal: "生成今日病程",
		DataJSON: `{
			"encounter":{"encounter_no":"ENC-1"},
			"prescriptions":[{"drug_name":"阿莫西林","dose":"0.5g","frequency":"每日三次"}]
		}`,
		Evidence: []biz.EvidenceRef{{
			Type: "inpatient_record", ID: "MED-1", Version: 2, Field: "prescription",
		}},
		Draft: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{"阿莫西林", "0.5g", "每日三次"} {
		if !strings.Contains(result.Content, expected) {
			t.Fatalf("generated content %q is missing prescription value %q", result.Content, expected)
		}
	}
}

func TestPolicyReviewerRejectsDuplicateObjectsAndUnknownCapabilities(t *testing.T) {
	reviewer := PolicyReviewer{}
	plan := biz.Plan{
		Version: 1, RiskLevel: biz.RiskL2,
		Steps: []biz.PlanStep{
			{
				ActionID: "create-1", CapabilityID: biz.CapabilityCareTaskCreate,
				CapabilityVer: 1, ObjectType: "inpatient_order",
				ObjectID: "ORD-1", ExpectedVersion: 2,
			},
			{
				ActionID: "create-2", CapabilityID: biz.CapabilityCareTaskCreate,
				CapabilityVer: 1, ObjectType: "inpatient_order",
				ObjectID: "ORD-1", ExpectedVersion: 2,
			},
		},
	}
	raw, _ := json.Marshal(plan)
	decision, err := reviewer.Review(t.Context(), biz.ReviewRequest{
		TaskID: "TASK-1", PlanHash: "plan-hash", RiskLevel: biz.RiskL2,
		PlanJSON:      string(raw),
		EvidenceJSON:  `[{"type":"inpatient_order","id":"ORD-1","version":2}]`,
		PolicyVersion: "AGENT_POLICY_V1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if decision.Decision != biz.ReviewRejected ||
		!strings.Contains(strings.ToLower(decision.Reason), "duplicate") {
		t.Fatalf("duplicate decision=%+v", decision)
	}

	plan.Steps[1].ObjectID = "ORD-2"
	plan.Steps[1].CapabilityID = "inpatient.permission.grant"
	raw, _ = json.Marshal(plan)
	decision, err = reviewer.Review(t.Context(), biz.ReviewRequest{
		TaskID: "TASK-1", PlanHash: "plan-hash", RiskLevel: biz.RiskL2,
		PlanJSON: string(raw),
		EvidenceJSON: `[{"type":"inpatient_order","id":"ORD-1","version":2},` +
			`{"type":"inpatient_order","id":"ORD-2","version":2}]`,
		PolicyVersion: "AGENT_POLICY_V1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if decision.Decision != biz.ReviewRejected ||
		!strings.Contains(strings.ToLower(decision.Reason), "capability") {
		t.Fatalf("unknown capability decision=%+v", decision)
	}
}

func TestPolicyReviewerApprovesBoundedL2CarePlan(t *testing.T) {
	plan := biz.Plan{
		Version: 1, RiskLevel: biz.RiskL2,
		Steps: []biz.PlanStep{{
			ActionID: "create-1", CapabilityID: biz.CapabilityCareTaskCreate,
			CapabilityVer: 1, ObjectType: "inpatient_order",
			ObjectID: "ORD-1", ExpectedVersion: 2,
		}},
	}
	raw, _ := json.Marshal(plan)
	decision, err := (PolicyReviewer{}).Review(t.Context(), biz.ReviewRequest{
		TaskID: "TASK-1", PlanHash: "plan-hash", RiskLevel: biz.RiskL2,
		PlanJSON:      string(raw),
		EvidenceJSON:  `[{"type":"inpatient_order","id":"ORD-1","version":2}]`,
		PolicyVersion: "AGENT_POLICY_V1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if decision.Decision != biz.ReviewApproved {
		t.Fatalf("bounded plan decision=%+v", decision)
	}
}

func TestPolicyL3ReviewerUsesFourIsolatedSessionsAndPromptStrategies(t *testing.T) {
	plan := biz.Plan{
		Version: 1, RiskLevel: biz.RiskL3,
		Steps: []biz.PlanStep{{
			ActionID:      "reschedule-1",
			CapabilityID:  biz.CapabilityCareTaskReschedule,
			CapabilityVer: 1, ObjectType: "nurse_station", ObjectID: "NS-1",
			ExpectedVersion: 3,
			Input: map[string]any{
				"ward_id": "WARD-1", "nurse_station_id": "NS-1",
				"plan_hash": "fixed-plan", "tasks": []any{},
				"reason": "整站重排",
			},
		}},
	}
	raw, _ := json.Marshal(plan)
	votes, err := (PolicyL3Reviewer{}).ReviewL3(t.Context(), biz.L3ReviewRequest{
		TaskID: "TASK-L3", PlanHash: "fixed-plan-hash",
		PlanJSON:      string(raw),
		EvidenceJSON:  `[{"type":"nurse_station","id":"NS-1","version":3}]`,
		PolicyVersion: "AGENT_L3_POLICY_V1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(votes) != 4 {
		t.Fatalf("votes = %+v", votes)
	}
	sessions := map[string]struct{}{}
	prompts := map[string]struct{}{}
	for _, vote := range votes {
		if vote.Decision != biz.ReviewApproved {
			t.Fatalf("vote rejected: %+v", vote)
		}
		sessions[vote.SessionID] = struct{}{}
		prompts[vote.PromptVersion] = struct{}{}
	}
	if len(sessions) != 4 || len(prompts) != 4 {
		t.Fatalf("sessions=%v prompts=%v", sessions, prompts)
	}
}
