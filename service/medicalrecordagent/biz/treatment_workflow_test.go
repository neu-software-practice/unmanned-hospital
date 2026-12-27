package biz

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type fixedToolCaller struct {
	request ToolCallRequest
	result  ToolCallingResult
}

func (c *fixedToolCaller) SelectTools(
	_ context.Context, request ToolCallRequest,
) (ToolCallingResult, error) {
	c.request = request
	return c.result, nil
}

func treatmentWorkflowCatalog() fixedCapabilityCatalog {
	return fixedCapabilityCatalog{items: []CapabilityCatalogItem{
		{CapabilityID: CapabilityDoctorTreatmentRead, Version: 1, Enabled: true, RiskLevel: RiskL0},
		{CapabilityID: CapabilityDoctorTreatmentRecord, Version: 1, Enabled: true, RiskLevel: RiskL1},
		{CapabilityID: CapabilityDoctorInpatientArchive, Version: 1, Enabled: true, RiskLevel: RiskL1},
	}}
}

func TestDoctorTreatmentWorkflowExecutesGroundedToolCallsAndArchives(t *testing.T) {
	core := &fakeCapabilityGateway{
		t: t, secret: "agent-test-only-signing-secret",
		results: map[string]CapabilityResult{
			CapabilityDoctorTreatmentRead: {
				Outcome: CapabilitySucceeded, Authoritative: true,
				ResultJSON: `{
					"encounter":{"encounter_no":"ENC-1","patient_id":"P1","version":3},
					"prescriptions":[{"record_id":"MED-1","resource_type":"MEDICATION_ORDER","version":2,"data_json":"{\"drug_name\":\"阿莫西林\"}"}],
					"document_templates":[{"doc_type":"DAILY_PROGRESS_NOTE","sections":["病情变化","诊疗计划"]}]
				}`,
				Evidence: []EvidenceRef{
					{Type: "encounter", ID: "ENC-1", Version: 3},
					{Type: "inpatient_record", ID: "MED-1", Version: 2, Field: "prescription"},
				},
			},
			CapabilityDoctorTreatmentRecord: {
				Outcome: CapabilitySucceeded, Authoritative: true,
				ResultJSON: `{"document":{"document_id":"DOC-1","current_version":1,"status":"DRAFT"},"quality_run":{"run_id":"QC-1","blocker_count":0}}`,
				Evidence: []EvidenceRef{{
					Type: "document", ID: "DOC-1", Version: 1,
				}},
				ObjectType: "document", ObjectID: "DOC-1", ObjectVersion: 1,
			},
			CapabilityDoctorInpatientArchive: {
				Outcome: CapabilitySucceeded, Authoritative: true,
				ResultJSON: `{"archive":{"archive_id":"ARC-1","snapshot_version":1,"status":"ARCHIVED"}}`,
				Evidence: []EvidenceRef{{
					Type: "archive", ID: "ARC-1", Version: 1,
				}},
			},
		},
	}
	toolCaller := &fixedToolCaller{result: ToolCallingResult{
		Provider: "model-test", Model: "record-model", TotalTokens: 100,
		Calls: []ToolCall{
			{
				ID: "generate-1", Name: "generate_treatment_record",
				Arguments: map[string]any{
					"doc_type": "DAILY_PROGRESS_NOTE", "title": "今日病程",
					"sections": map[string]any{
						"病情变化": "患者服用阿莫西林后病情平稳。",
						"诊疗计划": "继续观察。",
					},
					"narrative": "患者服用阿莫西林后病情平稳。",
					"citations": []any{map[string]any{
						"evidence_id": "inpatient_record:MED-1:2",
						"field":       "prescription",
						"quote":       "患者当前处方包含阿莫西林",
					}},
					"reason": "根据医生意图生成今日病程",
				},
			},
			{
				ID: "archive-1", Name: "archive_inpatient_record",
				Arguments: map[string]any{"reason": "医生要求完成归档"},
			},
		},
	}}
	deps := testDependencies(core, &fakeGenerator{}, ApprovingReviewer{})
	deps.Catalog = treatmentWorkflowCatalog()
	deps.ToolCaller = toolCaller
	svc := NewService(deps)
	task, err := svc.CreateTask(t.Context(), CreateTaskInput{
		Actor: Actor{ID: "DOC-1", Role: "DOCTOR"},
		Kind:  TaskKindTreatmentWorkflow, PatientID: "P1", EncounterNo: "ENC-1",
		Goal:           "根据今日病情和处方生成病程并归档",
		InputJSON:      `{"rule_id":"INPATIENT_PROGRESS_ARCHIVE_V1","mode":"GENERATE_AND_ARCHIVE"}`,
		IdempotencyKey: "treatment-workflow-1", ExpiresAtMS: 70_000,
	})
	if err != nil {
		t.Fatal(err)
	}
	worked, err := svc.RunOnce(t.Context(), "worker-1")
	if err != nil || !worked {
		t.Fatalf("RunOnce worked=%v err=%v", worked, err)
	}
	got, err := deps.Store.GetTask(t.Context(), task.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	if got.State != TaskStateCompleted || got.ResultStatus != "TOOL_WORKFLOW_COMPLETED" {
		t.Fatalf("task state=%s result_status=%s error=%s", got.State, got.ResultStatus, got.ErrorCode)
	}
	if core.count(CapabilityDoctorTreatmentRead) != 1 ||
		core.count(CapabilityDoctorTreatmentRecord) != 1 ||
		core.count(CapabilityDoctorInpatientArchive) != 1 {
		t.Fatalf("capability calls=%+v", core.calls)
	}
	if !strings.Contains(toolCaller.request.DataJSON, "阿莫西林") {
		t.Fatalf("tool caller did not receive prescription context: %s", toolCaller.request.DataJSON)
	}
	if len(got.Steps) != 3 ||
		got.Steps[1].CapabilityID != CapabilityDoctorTreatmentRecord ||
		got.Steps[2].CapabilityID != CapabilityDoctorInpatientArchive {
		t.Fatalf("workflow steps=%+v", got.Steps)
	}
	if !strings.Contains(got.Result.Output, "DOC-1") ||
		!strings.Contains(got.Result.Output, "ARC-1") {
		t.Fatalf("workflow result=%s", got.Result.Output)
	}
}

func TestDoctorTreatmentWorkflowRejectsModelSelectedArchiveWhenNotAuthorized(t *testing.T) {
	core := &fakeCapabilityGateway{
		t: t, secret: "agent-test-only-signing-secret",
		results: map[string]CapabilityResult{
			CapabilityDoctorTreatmentRead: {
				Outcome: CapabilitySucceeded, Authoritative: true,
				ResultJSON: `{
					"encounter":{"encounter_no":"ENC-1","patient_id":"P1","version":3},
					"document_templates":[{"doc_type":"DAILY_PROGRESS_NOTE","sections":["病情变化"]}]
				}`,
				Evidence: []EvidenceRef{{Type: "encounter", ID: "ENC-1", Version: 3}},
			},
		},
	}
	toolCaller := &fixedToolCaller{result: ToolCallingResult{
		Calls: []ToolCall{{
			ID: "archive-1", Name: "archive_inpatient_record",
			Arguments: map[string]any{"reason": "模型自行决定归档"},
		}},
	}}
	deps := testDependencies(core, &fakeGenerator{}, ApprovingReviewer{})
	deps.Catalog = treatmentWorkflowCatalog()
	deps.ToolCaller = toolCaller
	svc := NewService(deps)
	task, err := svc.CreateTask(t.Context(), CreateTaskInput{
		Actor: Actor{ID: "DOC-1", Role: "DOCTOR"},
		Kind:  TaskKindTreatmentWorkflow, PatientID: "P1", EncounterNo: "ENC-1",
		Goal: "生成病程", InputJSON: `{"mode":"GENERATE_ONLY","doc_type":"DAILY_PROGRESS_NOTE"}`,
		IdempotencyKey: "treatment-workflow-archive-denied", ExpiresAtMS: 70_000,
	})
	if err != nil {
		t.Fatal(err)
	}
	if worked, runErr := svc.RunOnce(t.Context(), "worker-1"); runErr != nil || !worked {
		t.Fatalf("RunOnce worked=%v err=%v", worked, runErr)
	}
	got, err := deps.Store.GetTask(t.Context(), task.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	if got.State != TaskStateFailed || got.ErrorCode != "TOOL_PLAN_REJECTED" ||
		core.count(CapabilityDoctorInpatientArchive) != 0 {
		t.Fatalf("task=%+v archive_calls=%d", got, core.count(CapabilityDoctorInpatientArchive))
	}
}

func TestDoctorTreatmentWorkflowWaitsForHumanWhenArchiveGateBlocks(t *testing.T) {
	core := &fakeCapabilityGateway{
		t: t, secret: "agent-test-only-signing-secret",
		results: map[string]CapabilityResult{
			CapabilityDoctorTreatmentRead: {
				Outcome: CapabilitySucceeded, Authoritative: true,
				ResultJSON: `{
					"encounter":{"encounter_no":"ENC-1","patient_id":"P1","version":3},
					"document_templates":[{"doc_type":"DAILY_PROGRESS_NOTE","sections":["病情变化"]}]
				}`,
				Evidence: []EvidenceRef{{Type: "encounter", ID: "ENC-1", Version: 3}},
			},
			CapabilityDoctorTreatmentRecord: {
				Outcome: CapabilitySucceeded, Authoritative: true,
				ResultJSON: `{"document":{"document_id":"DOC-1","current_version":2,"status":"DRAFT"},"quality_run":{"run_id":"QC-1","blocker_count":0}}`,
			},
			CapabilityDoctorInpatientArchive: {
				Outcome: "PRECONDITION_FAILED", Authoritative: true,
				ResultJSON: `{"archive_blocked":true,"reason":"unsigned discharge summary"}`,
			},
		},
	}
	toolCaller := &fixedToolCaller{result: ToolCallingResult{Calls: []ToolCall{
		{
			ID: "generate-1", Name: "generate_treatment_record",
			Arguments: map[string]any{
				"doc_type": "DAILY_PROGRESS_NOTE", "title": "今日病程",
				"sections":  map[string]any{"病情变化": "病情平稳"},
				"narrative": "病情平稳",
				"citations": []any{map[string]any{
					"evidence_id": "encounter:ENC-1:3", "field": "encounter", "quote": "住院中",
				}},
				"reason": "生成病程",
			},
		},
		{
			ID: "archive-1", Name: "archive_inpatient_record",
			Arguments: map[string]any{"reason": "完成归档"},
		},
	}}}
	deps := testDependencies(core, &fakeGenerator{}, ApprovingReviewer{})
	deps.Catalog = treatmentWorkflowCatalog()
	deps.ToolCaller = toolCaller
	svc := NewService(deps)
	task, err := svc.CreateTask(t.Context(), CreateTaskInput{
		Actor: Actor{ID: "DOC-1", Role: "DOCTOR"},
		Kind:  TaskKindTreatmentWorkflow, PatientID: "P1", EncounterNo: "ENC-1",
		Goal:           "生成并归档",
		InputJSON:      `{"mode":"GENERATE_AND_ARCHIVE","doc_type":"DAILY_PROGRESS_NOTE"}`,
		IdempotencyKey: "treatment-workflow-human-gate", ExpiresAtMS: 70_000,
	})
	if err != nil {
		t.Fatal(err)
	}
	if worked, runErr := svc.RunOnce(t.Context(), "worker-1"); runErr != nil || !worked {
		t.Fatalf("RunOnce worked=%v err=%v", worked, runErr)
	}
	got, err := deps.Store.GetTask(t.Context(), task.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	if got.State != TaskStateWaitingHuman || got.ErrorCode != "ARCHIVE_GATE_BLOCKED" ||
		got.ResultStatus != "DRAFT_GENERATED_REQUIRES_HUMAN_REVIEW" ||
		!strings.Contains(got.Result.Output, "DOC-1") ||
		!strings.Contains(got.Result.Output, "unsigned discharge summary") {
		t.Fatalf("task=%+v", got)
	}
}

type treatmentSaveHookStore struct {
	Store
	afterSave func(*Task)
}

func (s *treatmentSaveHookStore) SaveTask(
	ctx context.Context, task *Task, expectedVersion int64,
) (*Task, error) {
	saved, err := s.Store.SaveTask(ctx, task, expectedVersion)
	if err == nil && s.afterSave != nil {
		s.afterSave(saved)
	}
	return saved, err
}

func treatmentWorkflowFakeCore(
	t *testing.T, includeArchive bool,
) *fakeCapabilityGateway {
	t.Helper()
	results := map[string]CapabilityResult{
		CapabilityDoctorTreatmentRead: {
			Outcome: CapabilitySucceeded, Authoritative: true,
			ResultJSON: `{
				"encounter":{"encounter_no":"ENC-1","patient_id":"P1","version":3},
				"document_templates":[{"doc_type":"DAILY_PROGRESS_NOTE","sections":["病情变化"]}]
			}`,
			Evidence: []EvidenceRef{{
				Type: "encounter", ID: "ENC-1", Version: 3, Field: "encounter",
			}},
		},
		CapabilityDoctorTreatmentRecord: {
			Outcome: CapabilitySucceeded, Authoritative: true,
			ResultJSON: `{"document":{"document_id":"DOC-1","current_version":2,"status":"DRAFT"},"quality_run":{"run_id":"QC-1","blocker_count":0}}`,
		},
	}
	if includeArchive {
		results[CapabilityDoctorInpatientArchive] = CapabilityResult{
			Outcome: CapabilitySucceeded, Authoritative: true,
			ResultJSON: `{"archive":{"archive_id":"ARC-1","snapshot_version":1,"status":"ARCHIVED"}}`,
		}
	}
	return &fakeCapabilityGateway{
		t: t, secret: "agent-test-only-signing-secret", results: results,
	}
}

func treatmentWorkflowFakeToolCaller(includeArchive bool) *fixedToolCaller {
	calls := []ToolCall{{
		ID: "generate-1", Name: "generate_treatment_record",
		Arguments: map[string]any{
			"doc_type": "DAILY_PROGRESS_NOTE", "title": "今日病程",
			"sections":  map[string]any{"病情变化": "病情平稳"},
			"narrative": "病情平稳",
			"citations": []any{map[string]any{
				"evidence_id": "encounter:ENC-1:3",
				"field":       "encounter",
				"quote":       "住院中",
			}},
			"reason": "生成病程",
		},
	}}
	if includeArchive {
		calls = append(calls, ToolCall{
			ID: "archive-1", Name: "archive_inpatient_record",
			Arguments: map[string]any{"reason": "医生要求归档"},
		})
	}
	return &fixedToolCaller{result: ToolCallingResult{
		Provider: "model-test", Model: "record-model", TotalTokens: 100, Calls: calls,
	}}
}

func TestDoctorTreatmentWorkflowResumesAfterPlannedToolFailure(t *testing.T) {
	core := treatmentWorkflowFakeCore(t, false)
	attempts := 0
	core.handlers = map[string]func(Invocation) (CapabilityResult, error){
		CapabilityDoctorTreatmentRecord: func(Invocation) (CapabilityResult, error) {
			attempts++
			if attempts == 1 {
				return CapabilityResult{}, errors.New("temporary downstream timeout")
			}
			return core.results[CapabilityDoctorTreatmentRecord], nil
		},
	}
	deps := testDependencies(core, &fakeGenerator{}, ApprovingReviewer{})
	deps.Catalog = treatmentWorkflowCatalog()
	deps.ToolCaller = treatmentWorkflowFakeToolCaller(false)
	svc := NewService(deps)
	task, err := svc.CreateTask(t.Context(), CreateTaskInput{
		Actor: Actor{ID: "DOC-1", Role: "DOCTOR"},
		Kind:  TaskKindTreatmentWorkflow, PatientID: "P1", EncounterNo: "ENC-1",
		Goal:           "生成今日病程",
		InputJSON:      `{"mode":"GENERATE_ONLY","doc_type":"DAILY_PROGRESS_NOTE"}`,
		IdempotencyKey: "treatment-workflow-resume", ExpiresAtMS: 70_000,
	})
	if err != nil {
		t.Fatal(err)
	}
	if worked, runErr := svc.RunOnce(t.Context(), "worker-1"); runErr != nil || !worked {
		t.Fatalf("first run worked=%v err=%v", worked, runErr)
	}
	first, err := deps.Store.GetTask(t.Context(), task.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	if first.State != TaskStateCreated {
		t.Fatalf("first attempt state=%s error=%s", first.State, first.ErrorCode)
	}
	if worked, runErr := svc.RunOnce(t.Context(), "worker-2"); runErr != nil || !worked {
		t.Fatalf("resume worked=%v err=%v", worked, runErr)
	}
	got, err := deps.Store.GetTask(t.Context(), task.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	if got.State != TaskStateCompleted || got.ErrorCode != "" {
		t.Fatalf("resumed task state=%s error=%s", got.State, got.ErrorCode)
	}
	if core.count(CapabilityDoctorTreatmentRecord) != 2 {
		t.Fatalf("generate attempts=%d, want 2", core.count(CapabilityDoctorTreatmentRecord))
	}
}

func TestDoctorTreatmentWorkflowChecksStopBeforeNextTool(t *testing.T) {
	core := treatmentWorkflowFakeCore(t, true)
	deps := testDependencies(core, &fakeGenerator{}, ApprovingReviewer{})
	deps.Catalog = treatmentWorkflowCatalog()
	deps.ToolCaller = treatmentWorkflowFakeToolCaller(true)
	store := &treatmentSaveHookStore{Store: deps.Store}
	deps.Store = store
	svc := NewService(deps)
	stopped := false
	store.afterSave = func(saved *Task) {
		if stopped || saved.StopRequested {
			return
		}
		for _, step := range saved.Steps {
			if step.CapabilityID != CapabilityDoctorTreatmentRecord ||
				step.State != "COMPLETED" {
				continue
			}
			stopped = true
			if _, err := svc.ControlTask(t.Context(), TaskControlInput{
				Actor:  Actor{ID: "DOC-1", Role: "DOCTOR"},
				TaskID: saved.TaskID, Action: "STOP",
				Reason: "医生停止后续归档", RequestID: "stop-between-tools",
			}); err != nil {
				t.Fatalf("stop task: %v", err)
			}
			return
		}
	}
	task, err := svc.CreateTask(t.Context(), CreateTaskInput{
		Actor: Actor{ID: "DOC-1", Role: "DOCTOR"},
		Kind:  TaskKindTreatmentWorkflow, PatientID: "P1", EncounterNo: "ENC-1",
		Goal:           "生成今日病程并归档",
		InputJSON:      `{"mode":"GENERATE_AND_ARCHIVE","doc_type":"DAILY_PROGRESS_NOTE"}`,
		IdempotencyKey: "treatment-workflow-stop", ExpiresAtMS: 70_000,
	})
	if err != nil {
		t.Fatal(err)
	}
	if worked, runErr := svc.RunOnce(t.Context(), "worker-1"); runErr != nil || !worked {
		t.Fatalf("run worked=%v err=%v", worked, runErr)
	}
	got, err := deps.Store.GetTask(t.Context(), task.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	if got.State != TaskStateCancelled || got.ErrorCode != "STOP_REQUESTED" {
		t.Fatalf("task state=%s error=%s", got.State, got.ErrorCode)
	}
	if core.count(CapabilityDoctorInpatientArchive) != 0 {
		t.Fatalf("archive calls=%d, want 0", core.count(CapabilityDoctorInpatientArchive))
	}
}
