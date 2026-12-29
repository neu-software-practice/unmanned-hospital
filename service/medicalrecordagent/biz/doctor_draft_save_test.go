package biz

import (
	"errors"
	"testing"
	"time"

	"github.com/neu-software-practice/unmanned-hospital/pkg/agentcapability"
)

func doctorDraftCatalog() fixedCapabilityCatalog {
	return fixedCapabilityCatalog{items: []CapabilityCatalogItem{{
		CapabilityID: CapabilityDoctorDraftSave, Version: 3,
		Enabled: true, RiskLevel: RiskL0,
	}}}
}

func TestDoctorDraftSavePlanBindsExpectedVersionAndRunsCapability(t *testing.T) {
	const secret = "agent-test-only-signing-secret"
	store := newMemoryStore()
	core := &fakeCapabilityGateway{
		t:      t,
		secret: secret,
		results: map[string]CapabilityResult{
			CapabilityDoctorDraftSave: {
				Outcome:       CapabilitySucceeded,
				Authoritative: true,
				ResultJSON: `{"document":{"document_id":"DOC-1","current_version":2},` +
					`"draft":true,"unconfirmed":true}`,
				Evidence: []EvidenceRef{{
					Type: "document", ID: "DOC-1", Version: 2,
					Field: "unconfirmed_draft_readback",
				}},
			},
		},
	}
	svc := NewService(Dependencies{
		Store: store, Core: core, Catalog: doctorDraftCatalog(),
		Options: Options{
			CredentialSecret: secret,
			Now:              func() time.Time { return time.UnixMilli(10_000).UTC() },
			NewID:            func(prefix string) string { return prefix + "DRAFT" },
		},
	})
	task, err := svc.CreateTask(t.Context(), CreateTaskInput{
		Actor:          Actor{ID: "DOC-1", Role: "DOCTOR"},
		Kind:           TaskKindDoctorDraftSave,
		EncounterNo:    "ENC-DRAFT-1",
		Goal:           "保存今日病程草稿",
		IdempotencyKey: "draft-save-1",
		ExpiresAtMS:    70_000,
		InputJSON: `{"encounter_no":"ENC-DRAFT-1","expected_version":4,` +
			`"doc_type":"DAILY_PROGRESS_NOTE","title":"今日病程",` +
			`"sections":{"condition_summary":"病情平稳"},"narrative":"病情平稳",` +
			`"citations_json":"[{\"evidence_id\":\"EV-1\",\"field\":\"summary\",\"quote\":\"平稳\"}]",` +
			`"reason":"生成未确认草稿","occurred_at_ms":60000}`,
	})
	if err != nil {
		t.Fatal(err)
	}
	if task.EncounterNo != "ENC-DRAFT-1" || task.Plan == nil ||
		len(task.Plan.Steps) != 1 {
		t.Fatalf("task = %+v", task)
	}
	step := task.Plan.Steps[0]
	if step.ObjectType != "encounter" || step.ObjectID != "ENC-DRAFT-1" ||
		step.ExpectedVersion != 4 || step.CapabilityVer != 3 {
		t.Fatalf("plan step = %+v", step)
	}
	if step.Input["encounter_no"] != "ENC-DRAFT-1" ||
		step.Input["expected_version"] != float64(4) {
		t.Fatalf("plan input = %+v", step.Input)
	}
	if worked, runErr := svc.RunOnce(t.Context(), "worker-draft"); runErr != nil || !worked {
		t.Fatalf("RunOnce = %v, %v", worked, runErr)
	}
	got, err := store.GetTask(t.Context(), task.TaskID)
	if err != nil || got.State != TaskStateCompleted || !got.Result.Draft {
		t.Fatalf("completed task = %+v, err = %v", got, err)
	}
	if len(core.calls) != 1 {
		t.Fatalf("core calls = %d, want 1", len(core.calls))
	}
	call := core.calls[0]
	if call.capability != CapabilityDoctorDraftSave ||
		call.grant.ActorID != "DOC-1" || call.grant.ActorRole != "DOCTOR" ||
		call.grant.ObjectType != "encounter" || call.grant.ObjectID != "ENC-DRAFT-1" ||
		call.grant.ExpectedVersion != 4 ||
		call.grant.IdempotencyKey != task.TaskID+":read-1" {
		t.Fatalf("grant = %+v", call.grant)
	}
	if err := agentcapability.VerifyGrant(call.grant, secret, 10_000); err != nil {
		t.Fatalf("signed grant did not verify: %v", err)
	}
}

func TestDoctorDraftSaveDerivesEncounterBindingFromInputJSON(t *testing.T) {
	const secret = "agent-test-only-signing-secret"
	core := &fakeCapabilityGateway{
		t: t, secret: secret,
		results: map[string]CapabilityResult{
			CapabilityDoctorDraftSave: {
				Outcome: CapabilitySucceeded, Authoritative: true,
				ResultJSON: `{"document":{"document_id":"DOC-2"},"draft":true}`,
			},
		},
	}
	svc := NewService(Dependencies{
		Store: newMemoryStore(), Core: core, Catalog: doctorDraftCatalog(),
		Options: Options{
			CredentialSecret: secret,
			Now:              func() time.Time { return time.UnixMilli(10_000).UTC() },
			NewID:            func(prefix string) string { return prefix + "DRAFT2" },
		},
	})
	task, err := svc.CreateTask(t.Context(), CreateTaskInput{
		Actor:          Actor{ID: "DOC-1", Role: "DOCTOR"},
		Kind:           TaskKindDoctorDraftSave,
		Goal:           "从 input_json 绑定住院周期",
		IdempotencyKey: "draft-save-input-encounter",
		ExpiresAtMS:    70_000,
		InputJSON: `{"encounter_no":"ENC-DRAFT-INPUT","expected_version":2,` +
			`"doc_type":"DAILY_PROGRESS_NOTE","sections":{"plan":"观察"},` +
			`"narrative":"观察","citations_json":"[]","reason":"草稿"}`,
	})
	if err != nil {
		t.Fatal(err)
	}
	if task.EncounterNo != "ENC-DRAFT-INPUT" ||
		task.Plan.Steps[0].ObjectID != "ENC-DRAFT-INPUT" ||
		task.Plan.Steps[0].ExpectedVersion != 2 {
		t.Fatalf("task=%+v plan=%+v", task, task.Plan)
	}
	if worked, runErr := svc.RunOnce(t.Context(), "worker-draft-input"); runErr != nil || !worked {
		t.Fatalf("RunOnce = %v, %v", worked, runErr)
	}
	if len(core.calls) != 1 ||
		core.calls[0].grant.ObjectID != "ENC-DRAFT-INPUT" ||
		core.calls[0].grant.ExpectedVersion != 2 {
		t.Fatalf("core calls = %+v", core.calls)
	}
}

func TestDoctorDraftSaveRejectsMissingOrInvalidBindings(t *testing.T) {
	const secret = "agent-test-only-signing-secret"
	validSections := `"doc_type":"DAILY_PROGRESS_NOTE","sections":{"plan":"观察"},` +
		`"narrative":"观察","citations_json":"[]","reason":"草稿"`
	tests := []struct {
		name        string
		encounterNo string
		inputJSON   string
	}{
		{
			name:        "missing expected version",
			encounterNo: "ENC-1",
			inputJSON:   `{"encounter_no":"ENC-1",` + validSections + `}`,
		},
		{
			name:        "non numeric expected version",
			encounterNo: "ENC-1",
			inputJSON:   `{"encounter_no":"ENC-1","expected_version":"4",` + validSections + `}`,
		},
		{
			name:        "fractional expected version",
			encounterNo: "ENC-1",
			inputJSON:   `{"encounter_no":"ENC-1","expected_version":4.5,` + validSections + `}`,
		},
		{
			name:        "zero expected version",
			encounterNo: "ENC-1",
			inputJSON:   `{"encounter_no":"ENC-1","expected_version":0,` + validSections + `}`,
		},
		{
			name:        "negative expected version",
			encounterNo: "ENC-1",
			inputJSON:   `{"encounter_no":"ENC-1","expected_version":-1,` + validSections + `}`,
		},
		{
			name:        "missing encounter number",
			encounterNo: "",
			inputJSON:   `{"expected_version":4,` + validSections + `}`,
		},
		{
			name:        "conflicting encounter number",
			encounterNo: "ENC-OUTER",
			inputJSON:   `{"encounter_no":"ENC-INPUT","expected_version":4,` + validSections + `}`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			store := newMemoryStore()
			core := &fakeCapabilityGateway{t: t, secret: secret}
			svc := NewService(Dependencies{
				Store: store, Core: core, Catalog: doctorDraftCatalog(),
				Options: Options{
					CredentialSecret: secret,
					Now:              func() time.Time { return time.UnixMilli(10_000).UTC() },
					NewID:            func(prefix string) string { return prefix + "BAD" },
				},
			})
			_, err := svc.CreateTask(t.Context(), CreateTaskInput{
				Actor:          Actor{ID: "DOC-1", Role: "DOCTOR"},
				Kind:           TaskKindDoctorDraftSave,
				EncounterNo:    test.encounterNo,
				Goal:           "invalid binding",
				IdempotencyKey: "draft-save-invalid-" + test.name,
				ExpiresAtMS:    70_000,
				InputJSON:      test.inputJSON,
			})
			if !errors.Is(err, ErrForbidden) {
				t.Fatalf("CreateTask error = %v, want ErrForbidden", err)
			}
			if len(core.calls) != 0 || len(store.tasks) != 0 {
				t.Fatalf("core calls=%d tasks=%d, want none", len(core.calls), len(store.tasks))
			}
		})
	}
}
