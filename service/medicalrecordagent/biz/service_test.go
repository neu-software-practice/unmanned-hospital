package biz

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neu-software-practice/unmanned-hospital/pkg/agentcapability"
	"github.com/neu-software-practice/unmanned-hospital/pkg/contract"
)

func testDependencies(core CapabilityGateway, generator Generator, reviewer Reviewer) Dependencies {
	return Dependencies{
		Store:     newMemoryStore(),
		Core:      core,
		Generator: generator,
		Reviewer:  reviewer,
		Catalog:   fixedCapabilityCatalog{},
		Options: Options{
			CredentialSecret: "agent-test-only-signing-secret",
			Now:              func() time.Time { return time.UnixMilli(10_000).UTC() },
			NewID:            func(prefix string) string { return prefix + "TEST" },
		},
	}
}

type fixedCapabilityCatalog struct {
	items []CapabilityCatalogItem
}

type fixedGovernedCapabilityCatalog struct {
	fixedCapabilityCatalog
	resolved []GovernedCapabilityResolutionQuery
	item     CapabilityCatalogItem
	err      error
}

func (c *fixedGovernedCapabilityCatalog) ResolveAgentGovernedCapability(
	_ context.Context, query GovernedCapabilityResolutionQuery,
) (CapabilityCatalogItem, error) {
	c.resolved = append(c.resolved, query)
	if c.err != nil {
		return CapabilityCatalogItem{}, c.err
	}
	return c.item, nil
}

type approvingL3Reviewer struct {
	calls int
}

func (r *approvingL3Reviewer) ReviewL3(
	_ context.Context, request L3ReviewRequest,
) ([]L3ReviewVote, error) {
	r.calls++
	votes := make([]L3ReviewVote, 0, 4)
	for _, dimension := range []string{
		L3DimensionPermission, L3DimensionSafety,
		L3DimensionResource, L3DimensionRecovery,
	} {
		votes = append(votes, L3ReviewVote{
			TaskID: request.TaskID, PlanHash: request.PlanHash,
			Dimension: dimension, ReviewerKind: "INDEPENDENT_POLICY",
			ReviewerID: "L3-" + dimension,
			SessionID:  request.TaskID + ":" + dimension,
			ModelName:  "deterministic-independent", PromptVersion: dimension + ".v1",
			Decision: ReviewApproved, Reason: "dimension passed",
			ChecksJSON: `{"passed":true}`,
		})
	}
	return votes, nil
}

type approvingComplianceChecker struct{}

func (approvingComplianceChecker) CheckCompliance(
	_ context.Context, request L3ComplianceRequest,
) (L3ComplianceDecision, error) {
	return L3ComplianceDecision{
		ComplianceID: "COMP-1", Passed: true,
		Reason:       "external compliance passed",
		EvidenceHash: "compliance-evidence",
		CheckedAtMS:  request.AtMS,
	}, nil
}

func (c fixedCapabilityCatalog) ListAgentCapabilities(
	_ context.Context, _ string,
) ([]CapabilityCatalogItem, error) {
	if len(c.items) > 0 {
		return c.items, nil
	}
	return []CapabilityCatalogItem{
		{CapabilityID: CapabilityPatientRecordsRead, Version: 1, Enabled: true, RiskLevel: RiskL0},
		{CapabilityID: CapabilityDoctorClinicalRead, Version: 1, Enabled: true, RiskLevel: RiskL0},
		{CapabilityID: CapabilityCareOrderList, Version: 1, Enabled: true, RiskLevel: RiskL0},
		{CapabilityID: CapabilityCareTaskCreate, Version: 1, Enabled: true, RiskLevel: RiskL1},
		{CapabilityID: CapabilityNursingTaskGet, Version: 1, Enabled: true, RiskLevel: RiskL0},
	}, nil
}

func TestTaskPlanUsesCurrentCoreCatalogVersion(t *testing.T) {
	core := &fakeCapabilityGateway{t: t, secret: "agent-test-only-signing-secret"}
	deps := testDependencies(core, &fakeGenerator{}, ApprovingReviewer{})
	deps.Catalog = fixedCapabilityCatalog{items: []CapabilityCatalogItem{{
		CapabilityID: CapabilityPatientRecordsRead, Version: 7,
		Enabled: true, RiskLevel: RiskL0,
	}}}
	svc := NewService(deps)
	task, err := svc.CreateTask(t.Context(), CreateTaskInput{
		Actor: Actor{ID: "P10001", Role: "PATIENT"},
		Kind:  TaskKindPatientSummary, PatientID: "P10001",
		Goal: "总结住院资料", IdempotencyKey: "catalog-version",
		ExpiresAtMS: 70_000,
	})
	if err != nil {
		t.Fatal(err)
	}
	if task.Plan == nil || len(task.Plan.Steps) != 1 ||
		task.Plan.Steps[0].CapabilityVer != 7 {
		t.Fatalf("plan = %+v, want core catalog version 7", task.Plan)
	}
}

func TestCreatePatientTaskRejectsAnotherPatientBeforeAnyCapabilityRuns(t *testing.T) {
	core := &fakeCapabilityGateway{t: t, secret: "agent-test-only-signing-secret"}
	deps := testDependencies(core, &fakeGenerator{}, ApprovingReviewer{})
	svc := NewService(deps)

	_, err := svc.CreateTask(t.Context(), CreateTaskInput{
		Actor:          Actor{ID: "P10001", Role: "PATIENT"},
		Kind:           TaskKindPatientSummary,
		PatientID:      "P10002",
		Goal:           "读取另一位患者的住院资料",
		IdempotencyKey: "cross-patient-request",
		ExpiresAtMS:    70_000,
	})
	if !errors.Is(err, ErrForbidden) {
		t.Fatalf("cross-patient task error = %v, want ErrForbidden", err)
	}
	if len(core.calls) != 0 {
		t.Fatalf("capability calls = %d, want 0", len(core.calls))
	}
}

func TestPatientSummaryUsesPublishedReadAndReturnsOnlyVerifiedCitations(t *testing.T) {
	core := &fakeCapabilityGateway{
		t:      t,
		secret: "agent-test-only-signing-secret",
		results: map[string]CapabilityResult{
			CapabilityPatientRecordsRead: {
				Outcome:       CapabilitySucceeded,
				Authoritative: true,
				ResultJSON:    `{"records":[{"record_id":"REC-1","version":2,"title":"出院小结","status":"PUBLISHED"}]}`,
				Evidence: []EvidenceRef{{
					Type: "inpatient_record", ID: "REC-1", Version: 2, Field: "title",
				}},
			},
		},
	}
	generator := &fakeGenerator{result: GenerationResult{
		Content: "出院小结显示患者已完成住院。",
		Citations: []EvidenceRef{{
			Type: "inpatient_record", ID: "REC-1", Version: 2, Field: "title",
		}},
	}}
	svc := NewService(testDependencies(core, generator, ApprovingReviewer{}))

	task, err := svc.CreateTask(t.Context(), CreateTaskInput{
		Actor:          Actor{ID: "P10001", Role: "PATIENT"},
		Kind:           TaskKindPatientSummary,
		PatientID:      "P10001",
		Goal:           "用我目前能看到的资料总结这次住院",
		IdempotencyKey: "patient-summary-request",
		ExpiresAtMS:    70_000,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RunOnce(t.Context(), "worker-1"); err != nil {
		t.Fatal(err)
	}
	got, err := svc.GetTask(t.Context(), Actor{ID: "P10001", Role: "PATIENT"}, task.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	if got.State != TaskStateCompleted {
		t.Fatalf("state = %s, want %s; error=%s", got.State, TaskStateCompleted, got.ErrorCode)
	}
	if !strings.Contains(got.Result.Output, "已完成住院") ||
		len(got.Result.Citations) != 1 ||
		got.Result.Citations[0].ID != "REC-1" {
		t.Fatalf("unexpected result: %+v", got.Result)
	}
	if len(core.calls) != 1 || core.calls[0].capability != CapabilityPatientRecordsRead {
		t.Fatalf("capability calls = %+v, want one patient read", core.calls)
	}
	if core.calls[0].grant.ObjectID != "P10001" ||
		core.calls[0].grant.CapabilityID != CapabilityPatientRecordsRead {
		t.Fatalf("grant not bound to patient read: %+v", core.calls[0].grant)
	}
	if err := agentcapability.VerifyGrant(
		core.calls[0].grant, "agent-test-only-signing-secret", 10_000,
	); err != nil {
		t.Fatalf("signed grant did not verify: %v", err)
	}
}

func TestModelTokenBudgetFailsTaskBeforePersistingOversizedResult(t *testing.T) {
	core := &fakeCapabilityGateway{
		t:      t,
		secret: "agent-test-only-signing-secret",
		results: map[string]CapabilityResult{
			CapabilityPatientRecordsRead: {
				Outcome: CapabilitySucceeded, Authoritative: true,
				ResultJSON: `{"records":[{"record_id":"REC-1","version":1}]}`,
				Evidence:   []EvidenceRef{{Type: "inpatient_record", ID: "REC-1", Version: 1}},
			},
		},
	}
	store := newMemoryStore()
	deps := testDependencies(core, &fakeGenerator{result: GenerationResult{
		Content: "summary", TotalTokens: 101,
	}}, ApprovingReviewer{})
	deps.Store = store
	deps.Options.MaxModelTokensPerTask = 100
	svc := NewService(deps)
	task, err := svc.CreateTask(t.Context(), CreateTaskInput{
		Actor: Actor{ID: "P10001", Role: "PATIENT"},
		Kind:  TaskKindPatientSummary, PatientID: "P10001",
		Goal: "summary", IdempotencyKey: "token-budget",
		ExpiresAtMS: 70_000,
	})
	if err != nil {
		t.Fatal(err)
	}
	if worked, runErr := svc.RunOnce(t.Context(), "worker-token"); runErr != nil || !worked {
		t.Fatalf("RunOnce=%v,%v", worked, runErr)
	}
	got, _ := store.GetTask(t.Context(), task.TaskID)
	if got.State != TaskStateFailed || got.ErrorCode != "MODEL_TOKEN_BUDGET_EXCEEDED" {
		t.Fatalf("task = %+v", got)
	}
}

func TestModelCostBudgetFailsTaskBeforePersistingResult(t *testing.T) {
	core := &fakeCapabilityGateway{
		t: t, secret: "agent-test-only-signing-secret",
		results: map[string]CapabilityResult{
			CapabilityPatientRecordsRead: {
				Outcome: CapabilitySucceeded, Authoritative: true,
				ResultJSON: `{"records":[]}`, Evidence: []EvidenceRef{{Type: "record", ID: "R1", Version: 1}},
			},
		},
	}
	store := newMemoryStore()
	deps := testDependencies(core, &fakeGenerator{result: GenerationResult{
		Content: "summary", InputTokens: 100,
	}}, ApprovingReviewer{})
	deps.Store = store
	deps.Options.InputCostMicrosPerMillionTokens = 10_000_000
	deps.Options.MaxModelCostMicrosPerTask = 500
	svc := NewService(deps)
	task, err := svc.CreateTask(t.Context(), CreateTaskInput{
		Actor: Actor{ID: "P10001", Role: "PATIENT"},
		Kind:  TaskKindPatientSummary, PatientID: "P10001",
		Goal: "summary", IdempotencyKey: "cost-budget",
		ExpiresAtMS: 70_000,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RunOnce(t.Context(), "worker-cost"); err != nil {
		t.Fatal(err)
	}
	got, _ := store.GetTask(t.Context(), task.TaskID)
	if got.State != TaskStateFailed ||
		got.ErrorCode != "MODEL_COST_BUDGET_EXCEEDED" {
		t.Fatalf("task=%+v", got)
	}
}

func TestDoctorTaskBindsCapabilityGrantToTheCurrentEncounter(t *testing.T) {
	core := &fakeCapabilityGateway{
		t:      t,
		secret: "agent-test-only-signing-secret",
		results: map[string]CapabilityResult{
			CapabilityDoctorClinicalRead: {
				Outcome: CapabilitySucceeded, Authoritative: true,
				ResultJSON: `{"encounter":{"encounter_no":"ENC-1","version":4}}`,
			},
		},
	}
	svc := NewService(testDependencies(core, &fakeGenerator{}, ApprovingReviewer{}))
	task, err := svc.CreateTask(t.Context(), CreateTaskInput{
		Actor: Actor{ID: "DOC-1", Role: "DOCTOR"}, Kind: TaskKindDoctorSummary,
		PatientID: "P1", EncounterNo: "ENC-1", Goal: "总结当前住院",
		IdempotencyKey: "doctor-summary", ExpiresAtMS: 70_000,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RunOnce(t.Context(), "worker-1"); err != nil {
		t.Fatal(err)
	}
	got, err := svc.GetTask(t.Context(), Actor{ID: "DOC-1", Role: "DOCTOR"}, task.TaskID)
	if err != nil || got.State != TaskStateCompleted {
		t.Fatalf("doctor task=%+v err=%v", got, err)
	}
	if len(core.calls) != 1 ||
		core.calls[0].grant.ObjectType != "encounter" ||
		core.calls[0].grant.ObjectID != "ENC-1" {
		t.Fatalf("doctor grant = %+v", core.calls)
	}
}

func TestCareDispatchBatchAboveThresholdWaitsForIsolatedReviewAndThenCompletes(t *testing.T) {
	const secret = "agent-test-only-signing-secret"
	store := newMemoryStore()
	core := &fakeCapabilityGateway{
		t:      t,
		secret: secret,
		handlers: map[string]func(Invocation) (CapabilityResult, error){
			CapabilityCareOrderList: func(Invocation) (CapabilityResult, error) {
				return CapabilityResult{
					Outcome:       CapabilitySucceeded,
					Authoritative: true,
					ResultJSON: mustJSON(map[string]any{"orders": []map[string]any{
						{
							"record_id": "ORD-1", "version": 2, "encounter_no": "ENC-1",
							"patient_id": "P1", "ward_id": "WARD-1", "nurse_station_id": "NS-1",
							"title": "执行医嘱", "requirements": "QD", "priority": "NORMAL",
						},
						{
							"record_id": "ORD-2", "version": 3, "encounter_no": "ENC-2",
							"patient_id": "P2", "ward_id": "WARD-1", "nurse_station_id": "NS-1",
							"title": "执行医嘱", "requirements": "BID", "priority": "NORMAL",
						},
						{
							"record_id": "ORD-3", "version": 1, "encounter_no": "ENC-3",
							"patient_id": "P3", "ward_id": "WARD-1", "nurse_station_id": "NS-1",
							"title": "执行医嘱", "requirements": "TID", "priority": "NORMAL",
						},
					}}),
					Evidence: []EvidenceRef{
						{Type: "inpatient_order", ID: "ORD-1", Version: 2},
						{Type: "inpatient_order", ID: "ORD-2", Version: 3},
						{Type: "inpatient_order", ID: "ORD-3", Version: 1},
					},
				}, nil
			},
			CapabilityCareTaskCreate: func(inv Invocation) (CapabilityResult, error) {
				return CapabilityResult{
					Outcome:       CapabilitySucceeded,
					Authoritative: true,
					ObjectType:    "nursing_task",
					ObjectID:      inv.Input["order_record_id"].(string) + "-TASK",
					ObjectVersion: 1,
					ResultJSON:    mustJSON(map[string]any{"task_id": inv.Input["order_record_id"].(string) + "-TASK"}),
					Evidence: []EvidenceRef{{
						Type: "inpatient_order", ID: inv.Input["order_record_id"].(string),
						Version: 0,
					}},
				}, nil
			},
		},
	}
	reviewer := &capturingReviewer{decision: ReviewApproved}
	idSequence := 0
	svc := NewService(Dependencies{
		Store: store, Core: core, Generator: &fakeGenerator{}, Reviewer: reviewer,
		Catalog: fixedCapabilityCatalog{},
		Options: Options{
			CredentialSecret: secret,
			Now:              func() time.Time { return time.UnixMilli(10_000).UTC() },
			NewID: func(prefix string) string {
				idSequence++
				return prefix + string(rune('A'+idSequence))
			},
		},
	})

	auth, err := svc.CreateAuthorization(t.Context(), CreateAuthorizationInput{
		Actor:        Actor{ID: "ADMIN-1", Role: "ADMIN", HospitalID: "H1"},
		FunctionKind: FunctionNursingDispatch, HospitalID: "H1", DepartmentID: "D1",
		WardID: "WARD-1", NurseStationID: "NS-1", AssignedStaffID: "NURSE-1",
		ResponsibleDepartment: "D1", MaxActionsPerBatch: 2,
		ValidFromMS: 1_000, ValidUntilMS: 100_000, RequestID: "create-auth-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if auth.State != AuthorizationDraft {
		t.Fatalf("new authorization state = %s, want %s", auth.State, AuthorizationDraft)
	}
	auth, err = svc.SetAuthorizationState(t.Context(), SetAuthorizationStateInput{
		Actor:           Actor{ID: "ADMIN-1", Role: "ADMIN"},
		AuthorizationID: auth.AuthorizationID, ExpectedVersion: auth.Version,
		Action: "ACTIVATE", Reason: "启用普通护理任务分发", RequestID: "activate-auth-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if auth.State != AuthorizationActive {
		t.Fatalf("activated authorization state = %s, want %s", auth.State, AuthorizationActive)
	}

	if worked, err := svc.RunOnce(t.Context(), "worker-1"); err != nil || !worked {
		t.Fatalf("first RunOnce = %v, %v; want true, nil", worked, err)
	}
	tasks, err := store.ListTasks(t.Context(), TaskFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(tasks) != 1 || tasks[0].State != TaskStateWaitingReview {
		t.Fatalf("tasks after scheduling = %+v, want one WAITING_REVIEW", tasks)
	}
	if calls := core.count(CapabilityCareTaskCreate); calls != 0 {
		t.Fatalf("create capability calls before review = %d, want 0", calls)
	}

	if worked, err := svc.RunOnce(t.Context(), "worker-2"); err != nil || !worked {
		t.Fatalf("second RunOnce = %v, %v; want true, nil", worked, err)
	}
	final, err := store.GetTask(t.Context(), tasks[0].TaskID)
	if err != nil {
		t.Fatal(err)
	}
	if final.State != TaskStateCompleted {
		t.Fatalf("final task state = %s, error=%s", final.State, final.ErrorCode)
	}
	if len(reviewer.requests) != 1 ||
		reviewer.requests[0].PlanHash != final.PlanHash ||
		reviewer.requests[0].RiskLevel != RiskL2 {
		t.Fatalf("reviewer requests = %+v, final plan hash=%s", reviewer.requests, final.PlanHash)
	}
	if calls := core.count(CapabilityCareTaskCreate); calls != 3 {
		t.Fatalf("create capability calls after review = %d, want 3", calls)
	}
	grantIDs := make(map[string]struct{})
	for _, call := range core.calls {
		if call.capability == CapabilityCareTaskCreate {
			grantIDs[call.grant.GrantID] = struct{}{}
		}
	}
	for _, action := range store.actions {
		if action.CapabilityID == CapabilityCareTaskCreate {
			if _, exists := grantIDs[action.GrantID]; !exists {
				t.Fatalf("action %s recorded grant %s not issued by core invocation",
					action.ActionID, action.GrantID)
			}
		}
	}
}

func TestStoppingUnstartedTaskCancelsItWithoutCallingCore(t *testing.T) {
	core := &fakeCapabilityGateway{t: t, secret: "agent-test-only-signing-secret"}
	svc := NewService(testDependencies(core, &fakeGenerator{}, ApprovingReviewer{}))
	task, err := svc.CreateTask(t.Context(), CreateTaskInput{
		Actor: Actor{ID: "P10001", Role: "PATIENT"},
		Kind:  TaskKindPatientSummary, PatientID: "P10001",
		Goal: "生成住院总结", IdempotencyKey: "stop-before-start", ExpiresAtMS: 70_000,
	})
	if err != nil {
		t.Fatal(err)
	}
	stopped, err := svc.ControlTask(t.Context(), TaskControlInput{
		Actor: Actor{ID: "P10001", Role: "PATIENT"}, TaskID: task.TaskID,
		Action: "STOP", Reason: "患者取消", RequestID: "stop-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if stopped.State != TaskStateCancelled {
		t.Fatalf("stopped state = %s, want %s", stopped.State, TaskStateCancelled)
	}
	if worked, err := svc.RunOnce(t.Context(), "worker-1"); err != nil || worked {
		t.Fatalf("RunOnce after stop = %v, %v; want false, nil", worked, err)
	}
	if len(core.calls) != 0 {
		t.Fatalf("stopped task called core %d times", len(core.calls))
	}
}

func TestTransientCapabilityFailureRetriesBoundedTimesThenDeadLetters(t *testing.T) {
	core := &fakeCapabilityGateway{t: t, secret: "agent-test-only-signing-secret"}
	store := newMemoryStore()
	svc := NewService(Dependencies{
		Store: store, Core: core, Generator: &fakeGenerator{}, Reviewer: ApprovingReviewer{},
		Catalog: fixedCapabilityCatalog{},
		Options: Options{
			CredentialSecret: "agent-test-only-signing-secret",
			Now:              func() time.Time { return time.UnixMilli(10_000).UTC() },
			NewID:            func(prefix string) string { return prefix + "TEST" },
		},
	})
	task, err := svc.CreateTask(t.Context(), CreateTaskInput{
		Actor: Actor{ID: "P10001", Role: "PATIENT"},
		Kind:  TaskKindPatientSummary, PatientID: "P10001",
		Goal: "生成住院总结", IdempotencyKey: "retry-test", ExpiresAtMS: 70_000,
	})
	if err != nil {
		t.Fatal(err)
	}
	for attempt := 1; attempt <= 3; attempt++ {
		if worked, runErr := svc.RunOnce(t.Context(), "worker-1"); runErr != nil || !worked {
			t.Fatalf("RunOnce attempt %d = %v, %v", attempt, worked, runErr)
		}
	}
	got, err := store.GetTask(t.Context(), task.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	if got.State != TaskStateFailed || got.RetryCount != 3 {
		t.Fatalf("task after bounded retries=%+v", got)
	}
	if len(store.deadLetters) != 1 ||
		store.deadLetters[0].TaskID != task.TaskID ||
		store.deadLetters[0].ErrorCode == "" {
		t.Fatalf("dead letters=%+v", store.deadLetters)
	}
}

func TestStoppingContinuousAuthorizationCancelsWaitingReviewTask(t *testing.T) {
	store := newMemoryStore()
	svc := NewService(Dependencies{
		Store: store, Core: &fakeCapabilityGateway{
			t: t, secret: "agent-test-only-signing-secret",
		},
		Generator: &fakeGenerator{}, Reviewer: ApprovingReviewer{},
		Catalog: fixedCapabilityCatalog{},
		Options: Options{
			CredentialSecret: "agent-test-only-signing-secret",
			Now:              func() time.Time { return time.UnixMilli(10_000).UTC() },
			NewID:            func(prefix string) string { return prefix + "TEST" },
		},
	})
	auth, err := svc.CreateAuthorization(t.Context(), CreateAuthorizationInput{
		Actor:        Actor{ID: "ADMIN-1", Role: "ADMIN"},
		FunctionKind: FunctionNursingDispatch, HospitalID: "H1", DepartmentID: "D1",
		WardID: "WARD-1", NurseStationID: "NS-1", AssignedStaffID: "NURSE-1",
		ResponsibleDepartment: "D1", MaxActionsPerBatch: 2,
		ValidFromMS: 1_000, ValidUntilMS: 100_000, RequestID: "stop-auth-create",
	})
	if err != nil {
		t.Fatal(err)
	}
	auth, err = svc.SetAuthorizationState(t.Context(), SetAuthorizationStateInput{
		Actor:           Actor{ID: "ADMIN-1", Role: "ADMIN"},
		AuthorizationID: auth.AuthorizationID, ExpectedVersion: auth.Version,
		Action: "ACTIVATE", Reason: "启用", RequestID: "activate",
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = store.CreateTask(t.Context(), &Task{
		TaskID: "ATASK-1", Kind: TaskKindCareDispatch, State: TaskStateWaitingReview,
		AuthorizationID: auth.AuthorizationID, AuthorizationVersion: auth.Version,
		IdempotencyKey: "waiting-review", PlanHash: "plan", Version: 1,
		CreatedAtMS: 10_000, UpdatedAtMS: 10_000,
	}, &Delegation{DelegationID: "AUTHORIZATION:" + auth.AuthorizationID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SetAuthorizationState(t.Context(), SetAuthorizationStateInput{
		Actor:           Actor{ID: "ADMIN-1", Role: "ADMIN"},
		AuthorizationID: auth.AuthorizationID, ExpectedVersion: auth.Version,
		Action: "STOP", Reason: "停止接管", RequestID: "stop",
	}); err != nil {
		t.Fatal(err)
	}
	task, err := store.GetTask(t.Context(), "ATASK-1")
	if err != nil {
		t.Fatal(err)
	}
	if task.State != TaskStateCancelled || !task.StopRequested ||
		task.ErrorCode != "AUTHORIZATION_STOPPED" {
		t.Fatalf("task after authorization stop=%+v", task)
	}
}

func TestStopDuringCoreCallRecordsCompletedFactAndPreventsNextAction(t *testing.T) {
	store := newMemoryStore()
	auth := &ContinuousAuthorization{
		AuthorizationID: "AUTH-1", FunctionKind: FunctionNursingDispatch,
		State: AuthorizationActive, HospitalID: "H1", DepartmentID: "D1",
		WardID: "WARD-1", NurseStationID: "NS-1", AssignedStaffID: "NURSE-1",
		ResponsibleDepartment: "D1", ResponsibleActorID: "ADMIN-1",
		MaxActionsPerBatch: 5, ValidFromMS: 1, ValidUntilMS: 100_000,
		LastRunAtMS: 10_000, Version: 1,
	}
	store.authorizations[auth.AuthorizationID] = auth
	plan := &Plan{
		Version: 1, RiskLevel: RiskL1,
		Steps: []PlanStep{
			{
				ActionID: "create-1", CapabilityID: CapabilityCareTaskCreate,
				CapabilityVer: 1, ObjectType: "inpatient_order",
				ObjectID: "ORD-1", ExpectedVersion: 2,
				Input: map[string]any{"order_record_id": "ORD-1", "order_version": int64(2)},
			},
			{
				ActionID: "create-2", CapabilityID: CapabilityCareTaskCreate,
				CapabilityVer: 1, ObjectType: "inpatient_order",
				ObjectID: "ORD-2", ExpectedVersion: 1,
				Input: map[string]any{"order_record_id": "ORD-2", "order_version": int64(1)},
			},
		},
	}
	hash, _ := planHash(plan)
	store.tasks["ATASK-1"] = &Task{
		TaskID: "ATASK-1", Kind: TaskKindCareDispatch, State: TaskStateCreated,
		Actor:           Actor{ID: "AGENT:AUTH-1", Role: "AGENT"},
		AuthorizationID: "AUTH-1", AuthorizationVersion: 1,
		DelegationID: "AUTHORIZATION:AUTH-1", Plan: plan, PlanHash: hash,
		IdempotencyKey: "atask-1", Version: 1,
		CreatedAtMS: 10_000, UpdatedAtMS: 10_000,
	}
	var svc *Service
	core := &fakeCapabilityGateway{
		t: t, secret: "agent-test-only-signing-secret",
		handlers: map[string]func(Invocation) (CapabilityResult, error){
			CapabilityCareTaskCreate: func(inv Invocation) (CapabilityResult, error) {
				if inv.Input["order_record_id"] == "ORD-1" {
					if _, err := svc.ControlTask(t.Context(), TaskControlInput{
						Actor:  Actor{ID: "ADMIN-1", Role: "ADMIN"},
						TaskID: "ATASK-1", Action: "STOP", Reason: "停止接管",
						RequestID: "stop-in-flight",
					}); err != nil {
						t.Fatal(err)
					}
				}
				return CapabilityResult{
					Outcome: CapabilitySucceeded, Authoritative: true,
					ObjectType: "nursing_task", ObjectID: "NTASK-1", ObjectVersion: 1,
					ResultJSON: `{"task_id":"NTASK-1"}`,
				}, nil
			},
		},
	}
	svc = NewService(Dependencies{
		Store: store, Core: core, Generator: &fakeGenerator{}, Reviewer: ApprovingReviewer{},
		Catalog: fixedCapabilityCatalog{},
		Options: Options{
			CredentialSecret: "agent-test-only-signing-secret",
			Now:              func() time.Time { return time.UnixMilli(10_000).UTC() },
			NewID:            func(prefix string) string { return prefix + "TEST" },
		},
	})
	if worked, err := svc.RunOnce(t.Context(), "worker-1"); err != nil || !worked {
		t.Fatalf("RunOnce=%v,%v", worked, err)
	}
	got := store.tasks["ATASK-1"]
	if got.State != TaskStateCancelled || len(got.Steps) != 1 ||
		core.count(CapabilityCareTaskCreate) != 1 {
		t.Fatalf("task after in-flight stop=%+v calls=%d",
			got, core.count(CapabilityCareTaskCreate))
	}
}

func TestAuthorizationPausesWhenResponsibleAdministratorIsNoLongerActive(t *testing.T) {
	store := newMemoryStore()
	core := &fakeCapabilityGateway{t: t, secret: "agent-test-only-signing-secret"}
	authority := &switchingAuthority{active: true}
	svc := NewService(Dependencies{
		Store: store, Core: core, Generator: &fakeGenerator{}, Reviewer: ApprovingReviewer{},
		Authority: authority,
		Catalog:   fixedCapabilityCatalog{},
		Options: Options{
			CredentialSecret: "agent-test-only-signing-secret",
			Now:              func() time.Time { return time.UnixMilli(10_000).UTC() },
			NewID:            func(prefix string) string { return prefix + "TEST" },
		},
	})
	auth, err := svc.CreateAuthorization(t.Context(), CreateAuthorizationInput{
		Actor:        Actor{ID: "ADMIN-1", Role: "ADMIN"},
		FunctionKind: FunctionNursingDispatch, HospitalID: "H1", DepartmentID: "D1",
		WardID: "WARD-1", NurseStationID: "NS-1", AssignedStaffID: "NURSE-1",
		ResponsibleDepartment: "D1", MaxActionsPerBatch: 2,
		ValidFromMS: 1_000, ValidUntilMS: 100_000, RequestID: "authority-check-create",
	})
	if err != nil {
		t.Fatal(err)
	}
	auth, err = svc.SetAuthorizationState(t.Context(), SetAuthorizationStateInput{
		Actor:           Actor{ID: "ADMIN-1", Role: "ADMIN"},
		AuthorizationID: auth.AuthorizationID, ExpectedVersion: auth.Version,
		Action: "ACTIVATE", Reason: "启用", RequestID: "authority-check-activate",
	})
	if err != nil {
		t.Fatal(err)
	}
	authority.active = false
	if _, err := svc.RunOnce(t.Context(), "worker-1"); err != nil {
		t.Fatal(err)
	}
	stored, err := store.GetAuthorization(t.Context(), auth.AuthorizationID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.State != AuthorizationPaused || len(core.calls) != 0 {
		t.Fatalf("authorization=%+v core calls=%d", stored, len(core.calls))
	}
}

type switchingAuthority struct {
	active bool
}

func (a *switchingAuthority) IsActive(
	context.Context, string, string,
) (bool, error) {
	return a.active, nil
}

type inspectingScopedAuthority struct {
	active   bool
	err      error
	requests []AuthorityRequest
}

func (a *inspectingScopedAuthority) CheckAuthority(
	_ context.Context, request AuthorityRequest,
) (AuthorityDecision, error) {
	a.requests = append(a.requests, request)
	if a.err != nil {
		return AuthorityDecision{}, a.err
	}
	return AuthorityDecision{
		Active: a.active, Reason: "test", AuthorityVersion: "acct-rev-1",
		CheckedAtMS: request.AtMS,
	}, nil
}

func TestAuthorityFailureStopsCommercialActionBeforeCoreInvocation(t *testing.T) {
	store := newMemoryStore()
	core := &fakeCapabilityGateway{t: t, secret: "agent-test-only-signing-secret"}
	authority := &inspectingScopedAuthority{
		active: true,
		err:    errors.New("authority service unavailable"),
	}
	svc := NewService(Dependencies{
		Store: store, Core: core, Generator: &fakeGenerator{}, Reviewer: ApprovingReviewer{},
		ScopedAuthority: authority,
		Catalog:         fixedCapabilityCatalog{},
		Options: Options{
			CredentialSecret: "agent-test-only-signing-secret",
			Now:              func() time.Time { return time.UnixMilli(10_000).UTC() },
			NewID:            func(prefix string) string { return prefix + "TEST" },
		},
	})

	_, err := svc.CreateAuthorization(t.Context(), CreateAuthorizationInput{
		Actor: Actor{
			ID: "ADMIN-1", Role: "ADMIN", HospitalID: "H1", DepartmentID: "D1",
		},
		FunctionKind: FunctionNursingDispatch, HospitalID: "H1", DepartmentID: "D1",
		WardID: "WARD-1", NurseStationID: "NS-1", AssignedStaffID: "NURSE-1",
		ResponsibleDepartment: "NURSING", MaxActionsPerBatch: 2,
		ValidFromMS: 1_000, ValidUntilMS: 100_000, RequestID: "authority-outage",
	})
	if err == nil {
		t.Fatal("expected authority outage to reject new authorization")
	}
	if len(authority.requests) != 1 {
		t.Fatalf("authority checks = %d, want 1", len(authority.requests))
	}
	check := authority.requests[0]
	if check.ActorID != "ADMIN-1" || check.HospitalID != "H1" ||
		check.DepartmentID != "D1" ||
		check.Action != "CONTINUOUS_AUTHORIZATION_CREATE" ||
		check.AtMS != 10_000 {
		t.Fatalf("authority check = %+v", check)
	}
	if len(core.calls) != 0 {
		t.Fatalf("core calls = %d, want 0", len(core.calls))
	}
}

func TestInpatientOrderEventTriggersAuthorizationEvenBeforeCompensationScan(t *testing.T) {
	secret := "agent-test-only-signing-secret"
	store := newMemoryStore()
	auth := &ContinuousAuthorization{
		AuthorizationID: "AUTH-EVENT-1", FunctionKind: FunctionNursingDispatch,
		State: AuthorizationActive, HospitalID: "H1", DepartmentID: "D1",
		WardID: "WARD-1", NurseStationID: "NS-1", AssignedStaffID: "NURSE-1",
		ResponsibleDepartment: "D1", ResponsibleActorID: "ADMIN-1",
		MaxActionsPerBatch: 5, ValidFromMS: 1, ValidUntilMS: 100_000,
		LastRunAtMS: 10_000, Version: 1,
	}
	store.authorizations[auth.AuthorizationID] = auth
	core := &fakeCapabilityGateway{
		t: t, secret: secret,
		handlers: map[string]func(Invocation) (CapabilityResult, error){
			CapabilityCareOrderList: func(Invocation) (CapabilityResult, error) {
				return CapabilityResult{
					Outcome: CapabilitySucceeded, Authoritative: true,
					ResultJSON: mustJSON(map[string]any{"orders": []map[string]any{{
						"record_id": "ORD-EVENT-1", "version": 2,
						"encounter_no": "ENC-1", "patient_id": "P1",
						"ward_id": "WARD-1", "nurse_station_id": "NS-1",
						"title": "执行医嘱", "requirements": "QD", "priority": "NORMAL",
					}}}),
				}, nil
			},
		},
	}
	svc := NewService(Dependencies{
		Store: store, Core: core, Catalog: fixedCapabilityCatalog{},
		Generator: &fakeGenerator{}, Reviewer: ApprovingReviewer{},
		Options: Options{
			CredentialSecret: secret,
			Now:              func() time.Time { return time.UnixMilli(10_000).UTC() },
			NewID:            func(prefix string) string { return prefix + "EVENT" },
		},
	})
	envelope := contract.InpatientEventEnvelope{
		EventID: "OBX-EVENT-1", AggregateType: "ORDER", AggregateID: "ORD-EVENT-1",
		EventType: "INPATIENT_RECORD_CREATED", OccurredAtMs: 9_900,
		Payload: []byte(`{"resource_type":"ORDER","record_id":"ORD-EVENT-1","` +
			`encounter_no":"ENC-1","patient_id":"P1","ward_id":"WARD-1","version":2,"status":"SUBMITTED"}`),
	}
	if err := svc.HandleInpatientEvent(t.Context(), envelope); err != nil {
		t.Fatal(err)
	}
	if err := svc.HandleInpatientEvent(t.Context(), envelope); err != nil {
		t.Fatal(err)
	}
	tasks, err := store.ListTasks(t.Context(), TaskFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(tasks) != 1 || tasks[0].AuthorizationID != auth.AuthorizationID ||
		core.count(CapabilityCareOrderList) != 1 {
		t.Fatalf("event tasks=%+v order list calls=%d",
			tasks, core.count(CapabilityCareOrderList))
	}
	receipt, err := store.GetAgentEventReceipt(t.Context(), envelope.EventID)
	if err != nil || receipt.State != "PROCESSED" || receipt.AuthorizationCount != 1 {
		t.Fatalf("event receipt=%+v err=%v", receipt, err)
	}
}

func TestReconciliationUpgradesACompletedActionWithoutWritingBack(t *testing.T) {
	secret := "agent-test-only-signing-secret"
	store := newMemoryStore()
	auth := &ContinuousAuthorization{
		AuthorizationID: "AUTH-RECON-1", FunctionKind: FunctionNursingDispatch,
		State: AuthorizationActive, HospitalID: "H1", DepartmentID: "D1",
		WardID: "WARD-1", NurseStationID: "NS-1", AssignedStaffID: "NURSE-1",
		ResponsibleDepartment: "D1", ResponsibleActorID: "ADMIN-1",
		MaxActionsPerBatch: 5, ValidFromMS: 1, ValidUntilMS: 100_000,
		Version: 2,
	}
	store.authorizations[auth.AuthorizationID] = auth
	plan := &Plan{Version: 1, RiskLevel: RiskL1, Steps: []PlanStep{{
		ActionID: "create-1", CapabilityID: CapabilityCareTaskCreate,
		CapabilityVer: 1, ObjectType: "inpatient_order",
		ObjectID: "ORD-1", ExpectedVersion: 2,
	}}}
	hash, _ := planHash(plan)
	actionResult := mustJSON(map[string]any{"task": map[string]any{
		"task_id": "NTASK-RECON-1", "version": 2,
		"ward_id": "WARD-1", "nurse_station_id": "NS-1",
		"assigned_staff_id": "NURSE-1",
	}})
	store.tasks["ATASK-RECON-1"] = &Task{
		TaskID: "ATASK-RECON-1", Kind: TaskKindCareDispatch,
		State: TaskStateCompleted, Actor: Actor{
			ID: "AGENT:AUTH-RECON-1", Role: "AGENT",
		},
		AuthorizationID: auth.AuthorizationID, AuthorizationVersion: 2,
		DelegationID: "AUTHORIZATION:AUTH-RECON-1",
		Plan:         plan, PlanHash: hash, IdempotencyKey: "recon-task",
		Steps: []TaskStep{{
			ActionID: "create-1", CapabilityID: CapabilityCareTaskCreate,
			State: "COMPLETED", ResultJSON: actionResult,
		}},
		Version: 3, CreatedAtMS: 1_000, UpdatedAtMS: 2_000,
	}
	core := &fakeCapabilityGateway{
		t: t, secret: secret,
		handlers: map[string]func(Invocation) (CapabilityResult, error){
			CapabilityNursingTaskGet: func(inv Invocation) (CapabilityResult, error) {
				return CapabilityResult{
					Outcome: CapabilitySucceeded, Authoritative: true,
					ObjectType: "nursing_task", ObjectID: "NTASK-RECON-1",
					ObjectVersion: 3,
					ResultJSON: mustJSON(map[string]any{"task": map[string]any{
						"task_id": "NTASK-RECON-1", "version": 3,
						"ward_id": "WARD-1", "nurse_station_id": "NS-1",
						"assigned_staff_id": "NURSE-1",
					}}),
				}, nil
			},
		},
	}
	svc := NewService(Dependencies{
		Store: store, Core: core, Catalog: fixedCapabilityCatalog{},
		Generator: &fakeGenerator{}, Reviewer: ApprovingReviewer{},
		Options: Options{
			CredentialSecret: secret,
			Now:              func() time.Time { return time.UnixMilli(10_000).UTC() },
			NewID:            func(prefix string) string { return prefix + "RECON" },
		},
	})
	worked, err := svc.RunReconciliationOnce(t.Context(), 10)
	if err != nil || !worked {
		t.Fatalf("RunReconciliationOnce = %v, %v", worked, err)
	}
	task, err := store.GetTask(t.Context(), "ATASK-RECON-1")
	if err != nil {
		t.Fatal(err)
	}
	storedAuth, err := store.GetAuthorization(
		t.Context(), auth.AuthorizationID,
	)
	if err != nil {
		t.Fatal(err)
	}
	record, err := store.GetAgentReconciliation(
		t.Context(), "RECON:ATASK-RECON-1:create-1",
	)
	if err != nil {
		t.Fatal(err)
	}
	if task.State != TaskStateWaitingHuman ||
		task.ErrorCode != "AGENT_FACT_RECONCILIATION_DRIFT" ||
		storedAuth.State != AuthorizationPaused ||
		record.State != ReconciliationDrift ||
		core.count(CapabilityCareTaskCreate) != 0 {
		t.Fatalf("task=%+v auth=%+v record=%+v write calls=%d",
			task, storedAuth, record, core.count(CapabilityCareTaskCreate))
	}
}

func TestAdminRuntimeBriefRunsOnlyTheFourVersionedReadCapabilities(t *testing.T) {
	const secret = "agent-test-only-signing-secret"
	catalogItems := []CapabilityCatalogItem{
		{CapabilityID: CapabilityBedCandidatesRead, Version: 2, Enabled: true, RiskLevel: RiskL0},
		{CapabilityID: CapabilityNurseAvailabilityRead, Version: 3, Enabled: true, RiskLevel: RiskL0},
		{CapabilityID: CapabilityNursingTaskLoadRead, Version: 4, Enabled: true, RiskLevel: RiskL0},
		{CapabilityID: CapabilityWorkloadAggregateRead, Version: 5, Enabled: true, RiskLevel: RiskL0},
	}
	core := &fakeCapabilityGateway{
		t: t, secret: secret,
		handlers: map[string]func(Invocation) (CapabilityResult, error){
			CapabilityBedCandidatesRead: func(Invocation) (CapabilityResult, error) {
				return CapabilityResult{Outcome: CapabilitySucceeded, Authoritative: true,
					ResultJSON: `{"beds":[]}`, Evidence: []EvidenceRef{{
						Type: "ward", ID: "WARD-1", Version: 1, Field: "scope",
					}}}, nil
			},
			CapabilityNurseAvailabilityRead: func(Invocation) (CapabilityResult, error) {
				return CapabilityResult{Outcome: CapabilitySucceeded, Authoritative: true,
					ResultJSON: `{"staff":[]}`, Evidence: []EvidenceRef{{
						Type: "ward", ID: "WARD-1", Version: 1, Field: "scope",
					}}}, nil
			},
			CapabilityNursingTaskLoadRead: func(Invocation) (CapabilityResult, error) {
				return CapabilityResult{Outcome: CapabilitySucceeded, Authoritative: true,
					ResultJSON: `{"loads":[]}`, Evidence: []EvidenceRef{{
						Type: "ward", ID: "WARD-1", Version: 1, Field: "scope",
					}}}, nil
			},
			CapabilityWorkloadAggregateRead: func(Invocation) (CapabilityResult, error) {
				return CapabilityResult{Outcome: CapabilitySucceeded, Authoritative: true,
					ResultJSON: `{"rows":[]}`, Evidence: []EvidenceRef{{
						Type: "ward", ID: "WARD-1", Version: 1, Field: "scope",
					}}}, nil
			},
		},
	}
	deps := testDependencies(core, &fakeGenerator{}, ApprovingReviewer{})
	deps.Catalog = fixedCapabilityCatalog{items: catalogItems}
	svc := NewService(deps)
	task, err := svc.CreateTask(t.Context(), CreateTaskInput{
		Actor: Actor{ID: "ADMIN-1", Role: "ADMIN"},
		Kind:  TaskKindAdminRuntimeBrief, WardID: "WARD-1",
		NurseStationID: "NS-1", Goal: "生成授权病区运行态势摘要",
		IdempotencyKey: "admin-runtime-brief", FromMS: 1_000, ToMS: 10_000,
		ExpiresAtMS: 70_000,
	})
	if err != nil {
		t.Fatal(err)
	}
	if task.Plan == nil || len(task.Plan.Steps) != 4 {
		t.Fatalf("runtime plan = %+v", task.Plan)
	}
	for index, capability := range []string{
		CapabilityBedCandidatesRead, CapabilityNurseAvailabilityRead,
		CapabilityNursingTaskLoadRead, CapabilityWorkloadAggregateRead,
	} {
		if task.Plan.Steps[index].CapabilityID != capability ||
			task.Plan.Steps[index].CapabilityVer != catalogItems[index].Version {
			t.Fatalf("step %d = %+v", index, task.Plan.Steps[index])
		}
	}
	if worked, err := svc.RunOnce(t.Context(), "worker-1"); err != nil || !worked {
		t.Fatalf("RunOnce = %v, %v", worked, err)
	}
	final, err := svc.GetTask(
		t.Context(), Actor{ID: "ADMIN-1", Role: "ADMIN"}, task.TaskID,
	)
	if err != nil || final.State != TaskStateCompleted {
		t.Fatalf("final task = %+v, err = %v", final, err)
	}
	for _, capability := range []string{
		CapabilityBedCandidatesRead, CapabilityNurseAvailabilityRead,
		CapabilityNursingTaskLoadRead, CapabilityWorkloadAggregateRead,
	} {
		if core.count(capability) != 1 {
			t.Fatalf("%s calls = %d, want 1", capability, core.count(capability))
		}
	}
}

func TestAuthorizedActionUsesCatalogVersionAndRoutesL2ToIndependentReview(t *testing.T) {
	const secret = "agent-test-only-signing-secret"
	store := newMemoryStore()
	auth := &ContinuousAuthorization{
		AuthorizationID: "AUTH-R3-1", FunctionKind: FunctionNursingCoordination,
		State: AuthorizationActive, HospitalID: "H1", DepartmentID: "D1",
		WardID: "WARD-1", NurseStationID: "NS-1", AssignedStaffID: "NURSE-1",
		ResponsibleDepartment: "D1", ResponsibleActorID: "ADMIN-1",
		MaxActionsPerBatch: 1, ValidFromMS: 1, ValidUntilMS: 100_000,
		Version: 2, CreatedAtMS: 1_000, UpdatedAtMS: 1_000,
	}
	store.authorizations[auth.AuthorizationID] = auth
	catalog := fixedCapabilityCatalog{items: []CapabilityCatalogItem{{
		CapabilityID: CapabilityCareTaskCancel, Version: 4,
		RiskLevel: RiskL2, Enabled: true,
	}}}
	core := &fakeCapabilityGateway{
		t: t, secret: secret,
		handlers: map[string]func(Invocation) (CapabilityResult, error){
			CapabilityCareTaskCancel: func(Invocation) (CapabilityResult, error) {
				return CapabilityResult{
					Outcome: CapabilitySucceeded, Authoritative: true,
					ObjectType: "nursing_task", ObjectID: "NTASK-1",
					ObjectVersion: 3,
					ResultJSON: mustJSON(map[string]any{"task": map[string]any{
						"task_id": "NTASK-1", "version": 3, "status": "CANCELLED",
					}}),
				}, nil
			},
		},
	}
	svc := NewService(Dependencies{
		Store: store, Core: core, Catalog: catalog,
		Generator: &fakeGenerator{}, Reviewer: ApprovingReviewer{},
		Options: Options{
			CredentialSecret: secret,
			Now:              func() time.Time { return time.UnixMilli(10_000).UTC() },
			NewID:            func(prefix string) string { return prefix + "R3" },
		},
	})
	task, err := svc.CreateAuthorizedAction(t.Context(), AuthorizedActionInput{
		Actor:           Actor{ID: "ADMIN-1", Role: "ADMIN"},
		AuthorizationID: auth.AuthorizationID, ExpectedAuthorizationVersion: 2,
		CapabilityID: CapabilityCareTaskCancel, TargetType: "nursing_task",
		TargetID: "NTASK-1", ExpectedVersion: 2,
		InputJSON: `{"task_id":"NTASK-1","expected_version":2,` +
			`"ward_id":"WARD-1","nurse_station_id":"NS-1",` +
			`"reason":"医生取消未开始任务"}`,
		Goal: "取消未开始的普通护理任务", IdempotencyKey: "cancel-r3-task",
		RequestID: "cancel-r3-request",
	})
	if err != nil {
		t.Fatal(err)
	}
	if task.Plan == nil || task.Plan.RiskLevel != RiskL2 ||
		task.Plan.Steps[0].CapabilityVer != 4 {
		t.Fatalf("authorized action plan = %+v", task.Plan)
	}
	if worked, runErr := svc.RunOnce(t.Context(), "worker-r3"); runErr != nil || !worked {
		t.Fatalf("first RunOnce = %v, %v", worked, runErr)
	}
	stored, err := store.GetTask(t.Context(), task.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.State != TaskStateWaitingReview ||
		core.count(CapabilityCareTaskCancel) != 0 {
		t.Fatalf("stored task=%+v core calls=%d",
			stored, core.count(CapabilityCareTaskCancel))
	}
	if worked, runErr := svc.RunOnce(t.Context(), "worker-r3-review"); runErr != nil || !worked {
		t.Fatalf("review RunOnce = %v, %v", worked, runErr)
	}
	stored, err = store.GetTask(t.Context(), task.TaskID)
	if err != nil || stored.State != TaskStateCompleted ||
		core.count(CapabilityCareTaskCancel) != 1 {
		t.Fatalf("completed task=%+v err=%v calls=%d",
			stored, err, core.count(CapabilityCareTaskCancel))
	}
}

func TestR6AuthorizedActionRequiresCoreGovernanceBinding(t *testing.T) {
	store := newMemoryStore()
	auth := &ContinuousAuthorization{
		AuthorizationID: "AUTH-GOV-1", FunctionKind: FunctionHighRiskClinical,
		State: AuthorizationActive, HospitalID: "H1", DepartmentID: "D1",
		WardID: "WARD-1", NurseStationID: "NS-1", AssignedStaffID: "NURSE-1",
		ResponsibleDepartment: "D1", ResponsibleActorID: "LEAD-1",
		MaxActionsPerBatch: 1, ValidFromMS: 1, ValidUntilMS: 100_000,
		Version: 1,
	}
	store.authorizations[auth.AuthorizationID] = auth
	catalog := &fixedGovernedCapabilityCatalog{
		fixedCapabilityCatalog: fixedCapabilityCatalog{items: []CapabilityCatalogItem{{
			CapabilityID: "inpatient.cpoe.order.create", Version: 1,
			RiskLevel: RiskL3, Enabled: false,
			UnavailableReason: "GOVERNANCE_APPROVAL_REQUIRED",
		}}},
		item: CapabilityCatalogItem{
			CapabilityID: "inpatient.cpoe.order.create", Version: 1,
			RiskLevel: RiskL3, Enabled: true,
			GovernanceID: "GOV-1", GovernanceVersion: 7,
			ModelName: "deterministic-workflow", PromptVersion: "governed.cpoe.v1",
			PolicyVersion: "AGENT_L3_POLICY_V1",
		},
	}
	svc := NewService(Dependencies{
		Store: store, Core: &fakeCapabilityGateway{
			t: t, secret: "agent-test-only-signing-secret",
		},
		Catalog: catalog,
		Options: Options{
			CredentialSecret: "agent-test-only-signing-secret",
			Now:              func() time.Time { return time.UnixMilli(10_000).UTC() },
			NewID:            func(prefix string) string { return prefix + "GOV" },
		},
	})
	task, err := svc.CreateAuthorizedAction(t.Context(), AuthorizedActionInput{
		Actor:           Actor{ID: "ADMIN-GOV-1", Role: "ADMIN"},
		AuthorizationID: auth.AuthorizationID, ExpectedAuthorizationVersion: 1,
		CapabilityID: "inpatient.cpoe.order.create",
		TargetType:   "encounter", TargetID: "ENC-GOV-1", ExpectedVersion: 3,
		InputJSON: `{"encounter_no":"ENC-GOV-1","expected_version":3,` +
			`"ward_id":"WARD-1","nurse_station_id":"NS-1",` +
			`"order_type":"ORDER","items":[{"code":"LAB_CBC"}],"reason":"常规复查"}`,
		ModelName:      "deterministic-workflow",
		PromptVersion:  "governed.cpoe.v1",
		PolicyVersion:  "AGENT_L3_POLICY_V1",
		Goal:           "医生确认后的常规检验医嘱",
		IdempotencyKey: "cpoe-governed-task", RequestID: "cpoe-governed-request",
	})
	if err != nil {
		t.Fatal(err)
	}
	if task.Plan == nil || task.Plan.Governance == nil ||
		task.Plan.Governance.GovernanceID != "GOV-1" ||
		task.Plan.Governance.Version != 7 ||
		len(catalog.resolved) != 1 ||
		catalog.resolved[0].HospitalID != "H1" ||
		catalog.resolved[0].ModelName != "deterministic-workflow" {
		t.Fatalf("task plan=%+v resolved=%+v", task.Plan, catalog.resolved)
	}
}

func TestAuthorizationTaskCapacityQuotaStopsRunawaySubmission(t *testing.T) {
	store := newMemoryStore()
	auth := &ContinuousAuthorization{
		AuthorizationID: "AUTH-QUOTA", FunctionKind: FunctionNursingCoordination,
		State: AuthorizationActive, HospitalID: "H1", DepartmentID: "D1",
		WardID: "WARD-1", NurseStationID: "NS-1", AssignedStaffID: "NURSE-1",
		ResponsibleDepartment: "D1", ResponsibleActorID: "LEAD-1",
		MaxActionsPerBatch: 2, ValidFromMS: 1, ValidUntilMS: 100_000, Version: 1,
	}
	store.authorizations[auth.AuthorizationID] = auth
	svc := NewService(Dependencies{
		Store: store, Core: &fakeCapabilityGateway{
			t: t, secret: "agent-test-only-signing-secret",
		},
		Catalog: fixedCapabilityCatalog{items: []CapabilityCatalogItem{{
			CapabilityID: CapabilityCareTaskReassign, Version: 1,
			RiskLevel: RiskL1, Enabled: true,
		}}},
		Options: Options{
			CredentialSecret:               "agent-test-only-signing-secret",
			Now:                            func() time.Time { return time.UnixMilli(10_000).UTC() },
			NewID:                          func(prefix string) string { return prefix + "QUOTA" },
			MaxActiveTasksPerAuthorization: 1,
		},
	})
	newInput := func(suffix string) AuthorizedActionInput {
		return AuthorizedActionInput{
			Actor:           Actor{ID: "LEAD-1", Role: "ADMIN"},
			AuthorizationID: auth.AuthorizationID, ExpectedAuthorizationVersion: 1,
			CapabilityID: CapabilityCareTaskReassign,
			TargetType:   "nursing_task", TargetID: "NTASK-" + suffix,
			ExpectedVersion: 1,
			InputJSON: `{"task_id":"NTASK-` + suffix + `","expected_version":1,` +
				`"assigned_staff_id":"NURSE-2","ward_id":"WARD-1",` +
				`"nurse_station_id":"NS-1","reason":"quota"}`,
			Goal: "quota", IdempotencyKey: "quota-" + suffix,
			RequestID: "quota-request-" + suffix,
		}
	}
	if _, err := svc.CreateAuthorizedAction(
		t.Context(), newInput("1"),
	); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateAuthorizedAction(
		t.Context(), newInput("2"),
	); !errors.Is(err, ErrCapabilityUnavailable) {
		t.Fatalf("second action error=%v, want capacity denial", err)
	}
}

func TestGovernanceStopCancelsPlannedActionBeforeReviewOrExecution(t *testing.T) {
	store := newMemoryStore()
	auth := &ContinuousAuthorization{
		AuthorizationID: "AUTH-GOV-STOP", FunctionKind: FunctionHighRiskClinical,
		State: AuthorizationActive, HospitalID: "H1", DepartmentID: "D1",
		WardID: "WARD-1", NurseStationID: "NS-1", AssignedStaffID: "NURSE-1",
		ResponsibleDepartment: "D1", ResponsibleActorID: "LEAD-1",
		MaxActionsPerBatch: 1, ValidFromMS: 1, ValidUntilMS: 100_000, Version: 1,
	}
	store.authorizations[auth.AuthorizationID] = auth
	plan := &Plan{
		Version: 1, RiskLevel: RiskL3,
		Steps: []PlanStep{{
			ActionID: "action-1", CapabilityID: "inpatient.cpoe.order.create",
			CapabilityVer: 1, ObjectType: "encounter", ObjectID: "ENC-1",
		}},
		Governance: &GovernanceBinding{
			GovernanceID: "GOV-STOP", Version: 2,
			ModelName:      "deterministic-workflow",
			PromptVersion:  "governed.cpoe.v1",
			CatalogVersion: "1", PolicyVersion: "AGENT_L3_POLICY_V1",
		},
	}
	hash, _ := planHash(plan)
	store.tasks["TASK-GOV-STOP"] = &Task{
		TaskID: "TASK-GOV-STOP", Kind: TaskKindAuthorizedAction,
		State: TaskStateCreated, Actor: Actor{
			ID: "AGENT:" + auth.AuthorizationID, Role: "AGENT",
			HospitalID: "H1", DepartmentID: "D1", WardID: "WARD-1",
			NurseStationID: "NS-1",
		},
		AuthorizationID: auth.AuthorizationID, AuthorizationVersion: 1,
		DelegationID: "AUTHORIZATION:" + auth.AuthorizationID,
		Plan:         plan, PlanHash: hash, IdempotencyKey: "gov-stop-task",
		Version: 1, CreatedAtMS: 1_000, UpdatedAtMS: 1_000,
	}
	catalog := &fixedGovernedCapabilityCatalog{
		err: ErrCapabilityUnavailable,
	}
	core := &fakeCapabilityGateway{
		t: t, secret: "agent-test-only-signing-secret",
	}
	svc := NewService(Dependencies{
		Store: store, Core: core, Catalog: catalog,
		Generator: &fakeGenerator{}, Reviewer: ApprovingReviewer{},
		Options: Options{
			CredentialSecret: "agent-test-only-signing-secret",
			Now:              func() time.Time { return time.UnixMilli(10_000).UTC() },
			NewID:            func(prefix string) string { return prefix + "GUARD" },
		},
	})
	if worked, err := svc.RunOnce(t.Context(), "worker-guard"); err != nil || !worked {
		t.Fatalf("RunOnce=%v,%v", worked, err)
	}
	task, _ := store.GetTask(t.Context(), "TASK-GOV-STOP")
	if task.State != TaskStateCancelled || !task.StopRequested ||
		task.ErrorCode != "GOVERNANCE_STOPPED_OR_CHANGED" ||
		len(core.calls) != 0 {
		t.Fatalf("task=%+v core calls=%d", task, len(core.calls))
	}
}

func TestSeparateReviewWorkerProducesL3VotesWithoutExecutingCapability(t *testing.T) {
	store := newMemoryStore()
	auth := &ContinuousAuthorization{
		AuthorizationID: "AUTH-REVIEWER", FunctionKind: FunctionHighRiskClinical,
		State: AuthorizationActive, HospitalID: "H1", DepartmentID: "D1",
		WardID: "WARD-1", NurseStationID: "NS-1",
		ResponsibleDepartment: "D1", ResponsibleActorID: "LEAD-1",
		ValidFromMS: 1, ValidUntilMS: 100_000, Version: 1,
	}
	store.authorizations[auth.AuthorizationID] = auth
	plan := &Plan{
		Version: 1, RiskLevel: RiskL3,
		Steps: []PlanStep{{
			ActionID: "action-1", CapabilityID: "inpatient.cpoe.order.create",
			CapabilityVer: 1, ExpectedVersion: 3,
			ObjectType: "encounter", ObjectID: "ENC-R1",
		}},
		Governance: &GovernanceBinding{
			GovernanceID: "GOV-R1", Version: 1,
			ModelName:      "deterministic-workflow",
			PromptVersion:  "governed.cpoe.v1",
			CatalogVersion: "1", PolicyVersion: "AGENT_L3_POLICY_V1",
		},
	}
	hash, _ := planHash(plan)
	store.tasks["TASK-REVIEWER"] = &Task{
		TaskID: "TASK-REVIEWER", Kind: TaskKindAuthorizedAction,
		State: TaskStateCreated, Actor: Actor{
			ID: "AGENT:" + auth.AuthorizationID, Role: "AGENT",
			HospitalID: "H1", DepartmentID: "D1", WardID: "WARD-1",
			NurseStationID: "NS-1",
		},
		AuthorizationID: auth.AuthorizationID, AuthorizationVersion: 1,
		DelegationID: "AUTHORIZATION:" + auth.AuthorizationID,
		Plan:         plan, PlanHash: hash, IdempotencyKey: "reviewer-task",
		Version: 1, CreatedAtMS: 1_000, UpdatedAtMS: 1_000,
	}
	catalog := &fixedGovernedCapabilityCatalog{
		item: CapabilityCatalogItem{
			CapabilityID: "inpatient.cpoe.order.create", Version: 1,
			RiskLevel: RiskL3, Enabled: true,
			GovernanceID: "GOV-R1", GovernanceVersion: 1,
		},
	}
	core := &fakeCapabilityGateway{
		t: t, secret: "agent-test-only-signing-secret",
	}
	reviewer := &approvingL3Reviewer{}
	svc := NewService(Dependencies{
		Store: store, Core: core, Catalog: catalog,
		L3Reviewer: reviewer,
		Options: Options{
			CredentialSecret: "agent-test-only-signing-secret",
			Now:              func() time.Time { return time.UnixMilli(10_000).UTC() },
			NewID:            func(prefix string) string { return prefix + "REV" },
		},
	})
	if worked, err := svc.RunReviewOnce(
		t.Context(), "review-worker-1",
	); err != nil || !worked {
		t.Fatalf("RunReviewOnce=%v,%v", worked, err)
	}
	task, _ := store.GetTask(t.Context(), "TASK-REVIEWER")
	votes, _ := store.ListL3ReviewVotes(t.Context(), task.TaskID, task.PlanHash)
	if len(votes) != 4 || reviewer.calls != 1 ||
		task.ErrorCode != "L3_REVIEW_APPROVED_AWAITING_HUMAN_CONFIRMATION" ||
		len(core.calls) != 0 {
		t.Fatalf("task=%+v votes=%d reviewer=%d core=%d",
			task, len(votes), reviewer.calls, len(core.calls))
	}
}

func TestCrossStationCoordinationRequiresExplicitAuthorizationScope(t *testing.T) {
	store := newMemoryStore()
	auth := &ContinuousAuthorization{
		AuthorizationID: "AUTH-CROSS-1", FunctionKind: FunctionNursingCoordination,
		State: AuthorizationActive, HospitalID: "H1", DepartmentID: "D1",
		WardID: "WARD-1", NurseStationID: "NS-1",
		AllowedNurseStationIDs: []string{"NS-1", "NS-2"},
		AssignedStaffID:        "NURSE-1", ResponsibleDepartment: "D1",
		ResponsibleActorID: "ADMIN-1", MaxActionsPerBatch: 2,
		ValidFromMS: 1, ValidUntilMS: 100_000, Version: 1,
	}
	store.authorizations[auth.AuthorizationID] = auth
	svc := NewService(Dependencies{
		Store: store, Core: &fakeCapabilityGateway{
			t: t, secret: "agent-test-only-signing-secret",
		},
		Catalog: fixedCapabilityCatalog{items: []CapabilityCatalogItem{{
			CapabilityID: CapabilityCareTaskReassign, Version: 2,
			RiskLevel: RiskL1, Enabled: true,
		}}},
		Options: Options{
			CredentialSecret: "agent-test-only-signing-secret",
			Now:              func() time.Time { return time.UnixMilli(10_000).UTC() },
			NewID:            func(prefix string) string { return prefix + "CROSS" },
		},
	})
	task, err := svc.CreateAuthorizedAction(t.Context(), AuthorizedActionInput{
		Actor:           Actor{ID: "ADMIN-1", Role: "ADMIN"},
		AuthorizationID: auth.AuthorizationID, ExpectedAuthorizationVersion: 1,
		CapabilityID: CapabilityCareTaskReassign,
		TargetType:   "nursing_task", TargetID: "NTASK-CROSS", ExpectedVersion: 2,
		InputJSON: `{"task_id":"NTASK-CROSS","expected_version":2,` +
			`"assigned_staff_id":"NURSE-2","ward_id":"WARD-1",` +
			`"nurse_station_id":"NS-2","reason":"跨站负荷协调"}`,
		Goal: "跨护士站改派", IdempotencyKey: "cross-station-task",
		RequestID: "cross-station-request",
	})
	if err != nil {
		t.Fatal(err)
	}
	if task.Actor.NurseStationID != "NS-2" {
		t.Fatalf("cross-station task actor scope = %+v", task.Actor)
	}
	auth.AllowedNurseStationIDs = []string{"NS-1"}
	if _, err := svc.CreateAuthorizedAction(
		t.Context(), AuthorizedActionInput{
			Actor:           Actor{ID: "ADMIN-1", Role: "ADMIN"},
			AuthorizationID: auth.AuthorizationID, ExpectedAuthorizationVersion: 1,
			CapabilityID: CapabilityCareTaskReassign,
			TargetType:   "nursing_task", TargetID: "NTASK-CROSS-2", ExpectedVersion: 2,
			InputJSON: `{"task_id":"NTASK-CROSS-2","expected_version":2,` +
				`"assigned_staff_id":"NURSE-2","ward_id":"WARD-1",` +
				`"nurse_station_id":"NS-2","reason":"未授权跨站"}`,
			Goal: "未授权跨站改派", IdempotencyKey: "cross-station-denied",
			RequestID: "cross-station-denied-request",
		},
	); err == nil {
		t.Fatal("cross-station action bypassed explicit authorization scope")
	}
}

func TestL3ActionWaitsForIndependentVotesComplianceAndHumanConfirmation(t *testing.T) {
	const secret = "agent-test-only-signing-secret"
	currentMS := int64(10_000)
	store := newMemoryStore()
	auth := &ContinuousAuthorization{
		AuthorizationID: "AUTH-L3-1", FunctionKind: FunctionNursingCoordination,
		State: AuthorizationActive, HospitalID: "H1", DepartmentID: "D1",
		WardID: "WARD-1", NurseStationID: "NS-1", AssignedStaffID: "NURSE-1",
		ResponsibleDepartment: "D1", ResponsibleActorID: "ADMIN-LEAD-1",
		MaxActionsPerBatch: 20, ValidFromMS: 1, ValidUntilMS: 100_000,
		Version: 2, CreatedAtMS: 1_000, UpdatedAtMS: 1_000,
	}
	store.authorizations[auth.AuthorizationID] = auth
	l3Reviewer := &approvingL3Reviewer{}
	core := &fakeCapabilityGateway{
		t: t, secret: secret, nowMS: 16_000,
		handlers: map[string]func(Invocation) (CapabilityResult, error){
			CapabilityCareTaskReschedule: func(Invocation) (CapabilityResult, error) {
				return CapabilityResult{
					Outcome: CapabilitySucceeded, Authoritative: true,
					ObjectType: "nurse_station", ObjectID: "NS-1",
					ObjectVersion: 9,
					ResultJSON:    `{"plan_hash":"l3-plan","applied":true}`,
				}, nil
			},
		},
	}
	svc := NewService(Dependencies{
		Store: store, Core: core, Catalog: fixedCapabilityCatalog{items: []CapabilityCatalogItem{{
			CapabilityID: CapabilityCareTaskReschedule, Version: 1,
			RiskLevel: RiskL3, Enabled: true,
		}}},
		Generator: &fakeGenerator{}, Reviewer: ApprovingReviewer{},
		L3Reviewer: l3Reviewer, Compliance: approvingComplianceChecker{},
		Options: Options{
			CredentialSecret: secret,
			Now:              func() time.Time { return time.UnixMilli(currentMS).UTC() },
			NewID:            func(prefix string) string { return prefix + "L3" },
		},
	})
	task, err := svc.CreateAuthorizedAction(t.Context(), AuthorizedActionInput{
		Actor:           Actor{ID: "ADMIN-LEAD-1", Role: "ADMIN"},
		AuthorizationID: auth.AuthorizationID, ExpectedAuthorizationVersion: 2,
		CapabilityID: CapabilityCareTaskReschedule, TargetType: "nurse_station",
		TargetID: "NS-1", ExpectedVersion: 3,
		InputJSON: `{"ward_id":"WARD-1","nurse_station_id":"NS-1",` +
			`"plan_hash":"l3-plan","tasks":[],"reason":"整站重排"}`,
		Goal: "整站重排", IdempotencyKey: "l3-task", RequestID: "l3-request",
	})
	if err != nil {
		t.Fatal(err)
	}
	if worked, runErr := svc.RunOnce(t.Context(), "worker-l3"); runErr != nil || !worked {
		t.Fatalf("gate RunOnce=%v,%v", worked, runErr)
	}
	waiting, err := store.GetTask(t.Context(), task.TaskID)
	if err != nil || waiting.State != TaskStateWaitingReview ||
		waiting.ErrorCode != "L3_HUMAN_CONFIRMATION_REQUIRED" ||
		l3Reviewer.calls != 1 ||
		core.count(CapabilityCareTaskReschedule) != 0 {
		t.Fatalf("waiting task=%+v err=%v votes=%d action calls=%d",
			waiting, err, l3Reviewer.calls,
			core.count(CapabilityCareTaskReschedule))
	}
	if err := store.SaveHumanConfirmation(t.Context(), &HumanConfirmation{
		RequestID: "confirm-1", TaskID: task.TaskID, PlanHash: task.PlanHash,
		ConfirmerID: "INSTITUTION-LEAD-1", ConfirmerRole: "INSTITUTION_LEAD",
		HospitalID: "H1", DepartmentID: "D1", Decision: "CONFIRMED",
		Reason: "已核对固定方案", EvidenceHash: "approval-evidence",
		AuthorityVersion: "acct-rev-9", AuthorityCheckedAtMS: 9_999,
		ConfirmedAtMS: 10_000,
	}); err != nil {
		t.Fatal(err)
	}
	currentMS = 16_000
	if worked, runErr := svc.RunOnce(t.Context(), "worker-l3-confirm"); runErr != nil || !worked {
		t.Fatalf("confirmed RunOnce=%v,%v", worked, runErr)
	}
	completed, err := store.GetTask(t.Context(), task.TaskID)
	if err != nil || completed.State != TaskStateCompleted ||
		core.count(CapabilityCareTaskReschedule) != 1 {
		t.Fatalf("completed task=%+v err=%v action calls=%d",
			completed, err, core.count(CapabilityCareTaskReschedule))
	}
}

func TestControlledCPOEWaitsForOrderingDoctorConfirmationNotInstitutionOnly(t *testing.T) {
	const secret = "agent-test-only-signing-secret"
	store := newMemoryStore()
	nowMS := int64(10_000)
	auth := &ContinuousAuthorization{
		AuthorizationID: "AUTH-CPOE-1", FunctionKind: FunctionHighRiskClinical,
		State: AuthorizationActive, HospitalID: "H1", DepartmentID: "D1",
		WardID: "WARD-1", NurseStationID: "NS-1", AssignedStaffID: "NURSE-1",
		ResponsibleDepartment: "D1", ResponsibleActorID: "LEAD-1",
		MaxActionsPerBatch: 1, ValidFromMS: 1, ValidUntilMS: 100_000, Version: 1,
	}
	store.authorizations[auth.AuthorizationID] = auth
	plan := &Plan{
		Version: 1, RiskLevel: RiskL3,
		Steps: []PlanStep{{
			ActionID: "action-1", CapabilityID: "inpatient.cpoe.order.create",
			CapabilityVer: 1, ExpectedVersion: 3,
			ObjectType: "encounter", ObjectID: "ENC-CPOE-1",
			Input: map[string]any{
				"encounter_no": "ENC-CPOE-1", "doctor_id": "DOC-CPOE-1",
				"doctor_confirmation_id": "CONFIRM-CPOE-1",
				"ward_id":                "WARD-1", "nurse_station_id": "NS-1",
			},
		}},
		Governance: &GovernanceBinding{
			GovernanceID: "GOV-CPOE-1", Version: 3,
			ModelName:      "deterministic-workflow",
			PromptVersion:  "governed.cpoe.v1",
			CatalogVersion: "1", PolicyVersion: "AGENT_L3_POLICY_V1",
		},
	}
	hash, _ := planHash(plan)
	store.tasks["TASK-CPOE-1"] = &Task{
		TaskID: "TASK-CPOE-1", Kind: TaskKindAuthorizedAction,
		State: TaskStateWaitingReview, Goal: "confirmed cpoe order",
		Actor: Actor{
			ID: "AGENT:" + auth.AuthorizationID, Role: "AGENT",
			HospitalID: "H1", DepartmentID: "D1", WardID: "WARD-1",
			NurseStationID: "NS-1",
		},
		AuthorizationID: auth.AuthorizationID, AuthorizationVersion: 1,
		DelegationID: "AUTHORIZATION:" + auth.AuthorizationID,
		Plan:         plan, PlanHash: hash, IdempotencyKey: "cpoe-confirm-task",
		Version: 1, CreatedAtMS: 1_000, UpdatedAtMS: 2_000,
	}
	votes := []*L3ReviewVote{
		{TaskID: "TASK-CPOE-1", PlanHash: hash, Dimension: L3DimensionPermission,
			ReviewerID: "R1", SessionID: "S1", PromptVersion: "p1", Decision: ReviewApproved},
		{TaskID: "TASK-CPOE-1", PlanHash: hash, Dimension: L3DimensionSafety,
			ReviewerID: "R2", SessionID: "S2", PromptVersion: "p2", Decision: ReviewApproved},
		{TaskID: "TASK-CPOE-1", PlanHash: hash, Dimension: L3DimensionResource,
			ReviewerID: "R3", SessionID: "S3", PromptVersion: "p3", Decision: ReviewApproved},
		{TaskID: "TASK-CPOE-1", PlanHash: hash, Dimension: L3DimensionRecovery,
			ReviewerID: "R4", SessionID: "S4", PromptVersion: "p4", Decision: ReviewApproved},
	}
	if _, err := store.SaveL3ReviewVotes(t.Context(), votes); err != nil {
		t.Fatal(err)
	}
	core := &fakeCapabilityGateway{
		t: t, secret: secret,
		handlers: map[string]func(Invocation) (CapabilityResult, error){
			"inpatient.cpoe.order.create": func(Invocation) (CapabilityResult, error) {
				return CapabilityResult{
					Outcome: CapabilitySucceeded, Authoritative: true,
					ObjectType: "inpatient_order", ObjectID: "ORDER-CPOE-1",
					ObjectVersion: 1, ResultJSON: `{"order":{"record_id":"ORDER-CPOE-1"}}`,
				}, nil
			},
		},
	}
	core.nowMS = nowMS
	catalog := &fixedGovernedCapabilityCatalog{
		item: CapabilityCatalogItem{
			CapabilityID: "inpatient.cpoe.order.create", Version: 1,
			RiskLevel: RiskL3, Enabled: true,
			GovernanceID: "GOV-CPOE-1", GovernanceVersion: 3,
		},
	}
	svc := NewService(Dependencies{
		Store: store, Core: core, Catalog: catalog,
		Generator: &fakeGenerator{}, Reviewer: ApprovingReviewer{},
		L3Reviewer: &approvingL3Reviewer{}, Compliance: approvingComplianceChecker{},
		Options: Options{
			CredentialSecret: secret,
			Now:              func() time.Time { return time.UnixMilli(nowMS).UTC() },
			NewID:            func(prefix string) string { return prefix + "CPOE" },
		},
	})
	if err := store.SaveHumanConfirmation(t.Context(), &HumanConfirmation{
		RequestID: "lead-only", TaskID: "TASK-CPOE-1", PlanHash: hash,
		ConfirmerID: "LEAD-1", ConfirmerRole: "INSTITUTION_LEAD",
		HospitalID: "H1", Decision: "CONFIRMED", Reason: "lead",
		EvidenceHash: "e1", AuthorityVersion: "a1", AuthorityCheckedAtMS: nowMS,
		ConfirmedAtMS: nowMS,
	}); err != nil {
		t.Fatal(err)
	}
	core.nowMS = 16_000
	nowMS = 16_000
	if worked, err := svc.RunOnce(t.Context(), "worker-cpoe"); err != nil || !worked {
		t.Fatalf("lead-only RunOnce=%v,%v", worked, err)
	}
	waiting, _ := store.GetTask(t.Context(), "TASK-CPOE-1")
	if waiting.State != TaskStateWaitingReview ||
		waiting.ErrorCode != "L3_REQUIRED_HUMAN_CONFIRMATION_MISSING" ||
		core.count("inpatient.cpoe.order.create") != 0 {
		t.Fatalf("lead-only task=%+v calls=%d",
			waiting, core.count("inpatient.cpoe.order.create"))
	}
	if err := store.SaveHumanConfirmation(t.Context(), &HumanConfirmation{
		RequestID: "doctor-confirm", TaskID: "TASK-CPOE-1", PlanHash: hash,
		ConfirmerID: "DOC-CPOE-1", ConfirmerRole: "ORDERING_DOCTOR",
		HospitalID: "H1", Decision: "CONFIRMED", Reason: "doctor confirmed",
		EvidenceHash: "e2", AuthorityVersion: "doctor-access-verified",
		AuthorityCheckedAtMS: nowMS, ConfirmedAtMS: nowMS,
	}); err != nil {
		t.Fatal(err)
	}
	nowMS = 22_000
	core.nowMS = 22_000
	if worked, err := svc.RunOnce(t.Context(), "worker-cpoe-confirm"); err != nil || !worked {
		t.Fatalf("doctor RunOnce=%v,%v", worked, err)
	}
	completed, _ := store.GetTask(t.Context(), "TASK-CPOE-1")
	if completed.State != TaskStateCompleted ||
		core.count("inpatient.cpoe.order.create") != 1 {
		t.Fatalf("completed task=%+v calls=%d",
			completed, core.count("inpatient.cpoe.order.create"))
	}
}

func TestL3HumanConfirmationRequiresCurrentAuthorityAndBindsPlanHash(t *testing.T) {
	store := newMemoryStore()
	store.authorizations["AUTH-CONFIRM"] = &ContinuousAuthorization{
		AuthorizationID: "AUTH-CONFIRM", State: AuthorizationActive,
		HospitalID: "H1", DepartmentID: "D1", WardID: "WARD-1",
		NurseStationID: "NS-1", ResponsibleDepartment: "D1",
		ResponsibleActorID: "LEAD-1", Version: 1,
	}
	plan := &Plan{Version: 1, RiskLevel: RiskL3}
	hash, _ := planHash(plan)
	store.tasks["TASK-CONFIRM"] = &Task{
		TaskID: "TASK-CONFIRM", State: TaskStateWaitingReview,
		AuthorizationID: "AUTH-CONFIRM", Plan: plan, PlanHash: hash,
		Version: 2, Actor: Actor{
			ID: "AGENT:AUTH-CONFIRM", Role: "AGENT",
			HospitalID: "H1", DepartmentID: "D1",
		}, CreatedAtMS: 1_000, UpdatedAtMS: 2_000,
	}
	authority := &inspectingScopedAuthority{
		active: false,
	}
	svc := NewService(Dependencies{
		Store: store, ScopedAuthority: authority, Catalog: fixedCapabilityCatalog{},
		Options: Options{
			CredentialSecret: "agent-test-only-signing-secret",
			Now:              func() time.Time { return time.UnixMilli(10_000).UTC() },
			NewID:            func(prefix string) string { return prefix + "CONFIRM" },
		},
	})
	if _, err := svc.ConfirmL3Action(t.Context(), ConfirmL3ActionInput{
		Actor:  Actor{ID: "LEAD-1", Role: "ADMIN"},
		TaskID: "TASK-CONFIRM", ExpectedVersion: 2,
		PlanHash: hash, Decision: "CONFIRMED",
		Reason: "已核对", EvidenceHash: "evidence-1",
		RequestID: "confirm-request-1",
	}); err == nil {
		t.Fatal("inactive institutional lead confirmed an L3 plan")
	}
	authority.active = true
	task, err := svc.ConfirmL3Action(t.Context(), ConfirmL3ActionInput{
		Actor:  Actor{ID: "LEAD-1", Role: "ADMIN"},
		TaskID: "TASK-CONFIRM", ExpectedVersion: 2,
		PlanHash: hash, Decision: "CONFIRMED",
		Reason: "已核对", EvidenceHash: "evidence-1",
		RequestID: "confirm-request-1",
	})
	if err != nil || task.State != TaskStateWaitingReview ||
		task.ErrorCode != "" {
		t.Fatalf("confirmed task=%+v err=%v", task, err)
	}
	confirmation, err := store.GetHumanConfirmation(
		t.Context(), "TASK-CONFIRM", hash,
	)
	if err != nil || confirmation.ConfirmerID != "LEAD-1" ||
		confirmation.AuthorityVersion == "" {
		t.Fatalf("confirmation=%+v err=%v", confirmation, err)
	}
}

func TestCapabilityEmergencyStopCancelsPilotTasksBeforeCoreAction(t *testing.T) {
	store := newMemoryStore()
	plan := &Plan{
		Version: 1, RiskLevel: RiskL3,
		Steps: []PlanStep{{
			ActionID: "action-1", CapabilityID: "inpatient.cpoe.order.create",
			CapabilityVer: 1, ObjectType: "encounter", ObjectID: "ENC-1",
		}},
		Governance: &GovernanceBinding{
			GovernanceID: "GOV-1", Version: 1,
		},
	}
	hash, _ := planHash(plan)
	store.tasks["TASK-STOP-1"] = &Task{
		TaskID: "TASK-STOP-1", Kind: TaskKindAuthorizedAction,
		State: TaskStateCreated, Actor: Actor{
			ID: "AGENT:AUTH-1", Role: "AGENT", HospitalID: "H1",
		},
		AuthorizationID: "AUTH-1", Plan: plan, PlanHash: hash,
		IdempotencyKey: "stop-task-1", Version: 1,
		CreatedAtMS: 1_000, UpdatedAtMS: 1_000,
	}
	core := &fakeCapabilityGateway{
		t: t, secret: "agent-test-only-signing-secret",
	}
	authority := &inspectingScopedAuthority{active: true}
	svc := NewService(Dependencies{
		Store: store, Core: core, Catalog: fixedCapabilityCatalog{},
		ScopedAuthority: authority,
		Options: Options{
			CredentialSecret: "agent-test-only-signing-secret",
			Now:              func() time.Time { return time.UnixMilli(10_000).UTC() },
			NewID:            func(prefix string) string { return prefix + "STOP" },
		},
	})
	result, err := svc.SetEmergencyStop(t.Context(), EmergencyStopInput{
		Actor:     Actor{ID: "LEAD-1", Role: "ADMIN"},
		ScopeType: EmergencyStopCapability, ScopeID: "inpatient.cpoe.order.create",
		HospitalID: "H1", CapabilityID: "inpatient.cpoe.order.create",
		Action: "STOP", Reason: "clinical safety", RequestID: "stop-pilot-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	task, _ := store.GetTask(t.Context(), "TASK-STOP-1")
	if len(result.AffectedTasks) != 1 ||
		task.State != TaskStateCancelled || !task.StopRequested ||
		task.ErrorCode != "EMERGENCY_STOPPED_CAPABILITY" ||
		len(core.calls) != 0 {
		t.Fatalf("result=%+v task=%+v core calls=%d",
			result, task, len(core.calls))
	}
}

func TestPilotThresholdAutoStopsCapabilityAtConfiguredLimit(t *testing.T) {
	store := newMemoryStore()
	plan := &Plan{
		Version: 1, RiskLevel: RiskL3,
		Steps: []PlanStep{{
			ActionID: "action-1", CapabilityID: "inpatient.cpoe.order.create",
			CapabilityVer: 1, ObjectType: "encounter", ObjectID: "ENC-1",
		}},
		Governance: &GovernanceBinding{
			GovernanceID: "GOV-THRESHOLD", Version: 1,
			StopThresholdsJSON: `{"manual_overrides":1}`,
		},
	}
	store.tasks["TASK-THRESHOLD"] = &Task{
		TaskID: "TASK-THRESHOLD", Kind: TaskKindAuthorizedAction,
		State: TaskStateRunning, Actor: Actor{
			ID: "AGENT:AUTH-T", Role: "AGENT", HospitalID: "H1",
		},
		AuthorizationID: "AUTH-T", Plan: plan, IdempotencyKey: "threshold-task",
		Version: 1, CreatedAtMS: 1_000, UpdatedAtMS: 1_000,
	}
	svc := NewService(Dependencies{
		Store: store, Core: &fakeCapabilityGateway{
			t: t, secret: "agent-test-only-signing-secret",
		},
		Catalog: fixedCapabilityCatalog{},
		Options: Options{
			CredentialSecret: "agent-test-only-signing-secret",
			Now:              func() time.Time { return time.UnixMilli(10_000).UTC() },
			NewID:            func(prefix string) string { return prefix + "AUTO" },
		},
	})
	if _, err := svc.ControlTask(t.Context(), TaskControlInput{
		Actor:  Actor{ID: "LEAD-1", Role: "ADMIN"},
		TaskID: "TASK-THRESHOLD", Action: "TAKE_OVER",
		Reason: "manual override", RequestID: "takeover-threshold",
	}); err != nil {
		t.Fatal(err)
	}
	stops, err := store.GetActiveEmergencyStops(
		t.Context(), EmergencyStopContext{
			HospitalID: "H1", CapabilityID: "inpatient.cpoe.order.create",
		},
	)
	if err != nil || len(stops) != 1 ||
		stops[0].SetBy != "SYSTEM_PILOT_THRESHOLD" ||
		stops[0].Reason != "AUTO_THRESHOLD:manual_overrides=1" {
		t.Fatalf("auto stops=%+v err=%v", stops, err)
	}
}

func TestPilotAuditExportFiltersGovernanceAndDeterministicallySamples(t *testing.T) {
	store := newMemoryStore()
	store.tasks["TASK-PILOT-1"] = &Task{
		TaskID: "TASK-PILOT-1", Kind: TaskKindAuthorizedAction,
		State: TaskStateCompleted, Actor: Actor{
			ID: "AGENT:1", Role: "AGENT", HospitalID: "H1", WardID: "WARD-1",
		},
		Plan: &Plan{Version: 1, RiskLevel: RiskL3,
			Steps:      []PlanStep{{CapabilityID: "inpatient.cpoe.order.create"}},
			Governance: &GovernanceBinding{GovernanceID: "GOV-PILOT"}},
		Steps:       []TaskStep{{State: "COMPLETED", CapabilityID: "inpatient.cpoe.order.create"}},
		CreatedAtMS: 2_000, UpdatedAtMS: 3_000, Version: 1,
	}
	store.tasks["TASK-PILOT-2"] = &Task{
		TaskID: "TASK-PILOT-2", Kind: TaskKindAuthorizedAction,
		State: TaskStateWaitingHuman, Actor: Actor{
			ID: "AGENT:1", Role: "AGENT", HospitalID: "H1", WardID: "WARD-1",
		},
		Plan: &Plan{Version: 1, RiskLevel: RiskL3,
			Steps:      []PlanStep{{CapabilityID: "inpatient.cpoe.order.create"}},
			Governance: &GovernanceBinding{GovernanceID: "GOV-PILOT"}},
		CreatedAtMS: 4_000, UpdatedAtMS: 5_000, Version: 1,
	}
	store.tasks["TASK-OTHER"] = &Task{
		TaskID: "TASK-OTHER", State: TaskStateCompleted,
		Plan:        &Plan{Governance: &GovernanceBinding{GovernanceID: "GOV-OTHER"}},
		CreatedAtMS: 2_000, UpdatedAtMS: 2_000, Version: 1,
	}
	svc := NewService(Dependencies{
		Store: store, Core: &fakeCapabilityGateway{
			t: t, secret: "agent-test-only-signing-secret",
		},
		Catalog: fixedCapabilityCatalog{},
		Options: Options{
			CredentialSecret: "agent-test-only-signing-secret",
			Now:              func() time.Time { return time.UnixMilli(10_000).UTC() },
			NewID:            func(prefix string) string { return prefix + "EXPORT" },
		},
	})
	result, err := svc.ExportPilotAudit(
		t.Context(), Actor{ID: "LEAD-1", Role: "ADMIN"},
		PilotAuditFilter{
			GovernanceID: "GOV-PILOT", HospitalID: "H1",
			WardID: "WARD-1", CapabilityID: "inpatient.cpoe.order.create",
			FromMS: 1_000, ToMS: 6_000, SampleSize: 1,
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Tasks) != 2 || len(result.SampledTaskIDs) != 1 ||
		result.SampledTaskIDs[0] == "" || result.WritesAuthorized {
		t.Fatalf("pilot audit export=%+v", result)
	}
	if len(store.audits) != 1 ||
		store.audits[0].Action != "PILOT_AUDIT_EXPORTED" {
		t.Fatalf("export audits=%+v", store.audits)
	}
}

func TestShadowComparisonPersistsHumanOutcomeWithoutCoreWrite(t *testing.T) {
	store := newMemoryStore()
	store.tasks["TASK-SHADOW-COMPARE"] = &Task{
		TaskID: "TASK-SHADOW-COMPARE", Kind: TaskKindAuthorizedAction,
		State: TaskStateCompleted, Actor: Actor{
			ID: "AGENT:1", Role: "AGENT", HospitalID: "H1",
		},
		Plan: &Plan{
			Version: 1, RiskLevel: RiskL0,
			Steps:      []PlanStep{{CapabilityID: "shadow.inpatient.cpoe.precheck"}},
			Governance: &GovernanceBinding{GovernanceID: "GOV-SHADOW"},
		},
		Result:  Result{Output: `{"eligible":true,"blockers":[]}`},
		Version: 1, CreatedAtMS: 1_000, UpdatedAtMS: 2_000,
	}
	svc := NewService(Dependencies{
		Store: store, Core: &fakeCapabilityGateway{
			t: t, secret: "agent-test-only-signing-secret",
		},
		Catalog: fixedCapabilityCatalog{},
		Options: Options{
			CredentialSecret: "agent-test-only-signing-secret",
			Now:              func() time.Time { return time.UnixMilli(10_000).UTC() },
			NewID:            func(prefix string) string { return prefix + "COMPARE" },
		},
	})
	result, err := svc.CompareAgentShadow(
		t.Context(), ShadowComparisonInput{
			Actor:  Actor{ID: "QUALITY-1", Role: "ADMIN"},
			TaskID: "TASK-SHADOW-COMPARE", HumanEligible: false,
			HumanFactHash: "human-fact-hash", Reason: "医生人工拒绝",
			RequestID: "shadow-compare-1",
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if result.Matched || len(store.audits) != 1 ||
		store.audits[0].Action != "PILOT_SHADOW_COMPARED" {
		t.Fatalf("comparison=%+v audits=%+v", result, store.audits)
	}
	count, _ := store.GetPilotMetric(
		t.Context(), "GOV-SHADOW", "shadow_comparisons",
	)
	if count != 1 {
		t.Fatalf("shadow comparison count=%d", count)
	}
}

func TestExpiredOneOffDelegationFailsBeforeCapabilityCall(t *testing.T) {
	currentMS := int64(10_000)
	store := newMemoryStore()
	core := &fakeCapabilityGateway{t: t, secret: "agent-test-only-signing-secret"}
	svc := NewService(Dependencies{
		Store: store, Core: core, Generator: &fakeGenerator{}, Reviewer: ApprovingReviewer{},
		Catalog: fixedCapabilityCatalog{},
		Options: Options{
			CredentialSecret: "agent-test-only-signing-secret",
			Now:              func() time.Time { return time.UnixMilli(currentMS).UTC() },
			NewID:            func(prefix string) string { return prefix + "TEST" },
		},
	})
	task, err := svc.CreateTask(t.Context(), CreateTaskInput{
		Actor: Actor{ID: "P10001", Role: "PATIENT"},
		Kind:  TaskKindPatientSummary, PatientID: "P10001",
		Goal: "生成住院总结", IdempotencyKey: "expired-delegation", ExpiresAtMS: 15_000,
	})
	if err != nil {
		t.Fatal(err)
	}
	currentMS = 15_000
	if worked, runErr := svc.RunOnce(t.Context(), "worker-1"); runErr != nil || !worked {
		t.Fatalf("RunOnce after delegation expiry=%v,%v", worked, runErr)
	}
	got, err := store.GetTask(t.Context(), task.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	if got.State != TaskStateFailed || got.ErrorCode != "DELEGATION_EXPIRED" ||
		len(core.calls) != 0 {
		t.Fatalf("expired task=%+v core calls=%d", got, len(core.calls))
	}
}

type memoryStore struct {
	mu              sync.Mutex
	tasks           map[string]*Task
	authorizations  map[string]*ContinuousAuthorization
	reviews         map[string]*ReviewRecord
	actions         map[string]*ActionRecord
	audits          []AuditEvent
	deadLetters     []DeadLetter
	delegations     map[string]*Delegation
	eventReceipts   map[string]*AgentEventReceipt
	reconciliations map[string]*AgentReconciliation
	l3Votes         map[string]*L3ReviewVote
	confirmations   map[string]*HumanConfirmation
	emergencyStops  map[string]*EmergencyStop
	pilotMetrics    map[string]int64
}

func newMemoryStore() *memoryStore {
	return &memoryStore{
		tasks:           map[string]*Task{},
		authorizations:  map[string]*ContinuousAuthorization{},
		reviews:         map[string]*ReviewRecord{},
		actions:         map[string]*ActionRecord{},
		delegations:     map[string]*Delegation{},
		eventReceipts:   map[string]*AgentEventReceipt{},
		reconciliations: map[string]*AgentReconciliation{},
		l3Votes:         map[string]*L3ReviewVote{},
		confirmations:   map[string]*HumanConfirmation{},
		emergencyStops:  map[string]*EmergencyStop{},
		pilotMetrics:    map[string]int64{},
	}
}

func (s *memoryStore) CreateTask(
	_ context.Context, task *Task, delegation *Delegation,
) (*Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, existing := range s.tasks {
		if existing.IdempotencyKey == task.IdempotencyKey {
			return cloneTask(existing), nil
		}
	}
	s.tasks[task.TaskID] = cloneTask(task)
	copy := *delegation
	s.delegations[delegation.DelegationID] = &copy
	return cloneTask(task), nil
}

func (s *memoryStore) GetDelegation(
	_ context.Context, id string,
) (*Delegation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delegation := s.delegations[id]
	if delegation == nil {
		return nil, ErrNotFound
	}
	copy := *delegation
	return &copy, nil
}

func (s *memoryStore) GetTask(_ context.Context, id string) (*Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	task := s.tasks[id]
	if task == nil {
		return nil, ErrNotFound
	}
	return cloneTask(task), nil
}

func (s *memoryStore) ListTasks(
	_ context.Context, filter TaskFilter,
) ([]*Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*Task, 0)
	for _, task := range s.tasks {
		if filter.State != "" && task.State != filter.State {
			continue
		}
		if filter.ActorID != "" && task.Actor.ID != filter.ActorID {
			continue
		}
		out = append(out, cloneTask(task))
	}
	return out, nil
}

func (s *memoryStore) ClaimTask(
	_ context.Context, worker string, nowMS, leaseUntilMS int64,
) (*Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, task := range s.tasks {
		claimable := !task.StopRequested &&
			(task.State == TaskStateCreated ||
				task.State == TaskStateWaitingReview ||
				task.State == TaskStateRunning)
		if !claimable && task.State != TaskStateRunning {
			continue
		}
		if task.LeaseUntilMS > nowMS {
			continue
		}
		task.LeaseOwner = worker
		task.LeaseUntilMS = leaseUntilMS
		task.Version++
		task.UpdatedAtMS = nowMS
		return cloneTask(task), nil
	}
	return nil, ErrNoWork
}

func (s *memoryStore) RenewTaskLease(
	_ context.Context, taskID, worker string, nowMS, leaseUntilMS int64,
) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	task := s.tasks[taskID]
	if task == nil || task.StopRequested || task.LeaseOwner != worker ||
		(task.State != TaskStateCreated &&
			task.State != TaskStateWaitingReview &&
			task.State != TaskStateRunning) {
		return false, nil
	}
	task.LeaseUntilMS = leaseUntilMS
	task.UpdatedAtMS = nowMS
	return true, nil
}

func (s *memoryStore) ClaimL3ReviewTask(
	_ context.Context, worker string, nowMS, leaseUntilMS int64,
) (*Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, task := range s.tasks {
		if task.StopRequested || task.Plan == nil ||
			task.Plan.RiskLevel != RiskL3 ||
			task.ErrorCode == "L3_REVIEW_APPROVED_AWAITING_HUMAN_CONFIRMATION" ||
			(task.State != TaskStateCreated &&
				task.State != TaskStateWaitingReview) ||
			task.LeaseUntilMS > nowMS {
			continue
		}
		reviewCount := 0
		for _, vote := range s.l3Votes {
			if vote.TaskID == task.TaskID &&
				vote.PlanHash == task.PlanHash {
				reviewCount++
			}
		}
		if reviewCount >= 4 {
			continue
		}
		task.LeaseOwner = worker
		task.LeaseUntilMS = leaseUntilMS
		task.Version++
		task.UpdatedAtMS = nowMS
		return cloneTask(task), nil
	}
	return nil, ErrNoWork
}

func (s *memoryStore) SaveTask(
	_ context.Context, task *Task, expectedVersion int64,
) (*Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	current := s.tasks[task.TaskID]
	if current == nil {
		return nil, ErrNotFound
	}
	if current.Version != expectedVersion {
		return nil, ErrVersionConflict
	}
	task.Version = expectedVersion + 1
	s.tasks[task.TaskID] = cloneTask(task)
	return cloneTask(task), nil
}

func (s *memoryStore) CreateAuthorization(
	_ context.Context, auth *ContinuousAuthorization,
) (*ContinuousAuthorization, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, existing := range s.authorizations {
		if existing.RequestID == auth.RequestID {
			return cloneAuthorization(existing), nil
		}
	}
	s.authorizations[auth.AuthorizationID] = cloneAuthorization(auth)
	return cloneAuthorization(auth), nil
}

func (s *memoryStore) GetAuthorization(
	_ context.Context, id string,
) (*ContinuousAuthorization, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	auth := s.authorizations[id]
	if auth == nil {
		return nil, ErrNotFound
	}
	return cloneAuthorization(auth), nil
}

func (s *memoryStore) ListAuthorizations(
	_ context.Context, filter AuthorizationFilter,
) ([]*ContinuousAuthorization, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*ContinuousAuthorization, 0)
	for _, auth := range s.authorizations {
		if filter.State != "" && auth.State != filter.State {
			continue
		}
		out = append(out, cloneAuthorization(auth))
	}
	return out, nil
}

func (s *memoryStore) SaveAuthorization(
	_ context.Context, auth *ContinuousAuthorization, expectedVersion int64,
) (*ContinuousAuthorization, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	current := s.authorizations[auth.AuthorizationID]
	if current == nil {
		return nil, ErrNotFound
	}
	if current.Version != expectedVersion {
		return nil, ErrVersionConflict
	}
	auth.Version = expectedVersion + 1
	s.authorizations[auth.AuthorizationID] = cloneAuthorization(auth)
	return cloneAuthorization(auth), nil
}

func (s *memoryStore) SaveReview(
	_ context.Context, review *ReviewRecord,
) (*ReviewRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := review.TaskID + ":" + review.PlanHash
	s.reviews[key] = cloneReview(review)
	return cloneReview(review), nil
}

func (s *memoryStore) GetReview(
	_ context.Context, taskID, planHash string,
) (*ReviewRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	review := s.reviews[taskID+":"+planHash]
	if review == nil {
		return nil, ErrNotFound
	}
	return cloneReview(review), nil
}

func (s *memoryStore) GetAction(
	_ context.Context, idempotencyKey string,
) (*ActionRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	action := s.actions[idempotencyKey]
	if action == nil {
		return nil, ErrNotFound
	}
	copy := *action
	return &copy, nil
}

func (s *memoryStore) SaveAction(
	_ context.Context, action *ActionRecord,
) (*ActionRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if existing := s.actions[action.IdempotencyKey]; existing != nil {
		copy := *existing
		return &copy, nil
	}
	copy := *action
	s.actions[action.IdempotencyKey] = &copy
	return action, nil
}

func (s *memoryStore) AppendAudit(_ context.Context, event AuditEvent) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.audits = append(s.audits, event)
	return nil
}

func (s *memoryStore) AppendDeadLetter(_ context.Context, item DeadLetter) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.deadLetters = append(s.deadLetters, item)
	return nil
}

func (s *memoryStore) ClaimAgentEvent(
	_ context.Context, receipt *AgentEventReceipt,
) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	existing := s.eventReceipts[receipt.EventID]
	if existing != nil {
		if existing.State == AgentEventProcessed {
			return false, nil
		}
		receipt.Attempts = existing.Attempts + 1
		receipt.ReceivedAtMS = existing.ReceivedAtMS
	}
	copy := *receipt
	s.eventReceipts[receipt.EventID] = &copy
	return true, nil
}

func (s *memoryStore) CompleteAgentEvent(
	_ context.Context, eventID string, authorizationCount int, processedAtMS int64,
) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	receipt := s.eventReceipts[eventID]
	if receipt == nil {
		return ErrNotFound
	}
	receipt.State = AgentEventProcessed
	receipt.AuthorizationCount = authorizationCount
	receipt.ProcessedAtMS = processedAtMS
	receipt.LastError = ""
	return nil
}

func (s *memoryStore) GetAgentEventReceipt(
	_ context.Context, eventID string,
) (*AgentEventReceipt, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	receipt := s.eventReceipts[eventID]
	if receipt == nil {
		return nil, ErrNotFound
	}
	copy := *receipt
	return &copy, nil
}

func (s *memoryStore) ClaimAgentReconciliation(
	_ context.Context, record *AgentReconciliation,
) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	existing := s.reconciliations[record.RequestID]
	if existing != nil {
		return existing.State == ReconciliationRunning, nil
	}
	copy := *record
	s.reconciliations[record.RequestID] = &copy
	return true, nil
}

func (s *memoryStore) CompleteAgentReconciliation(
	_ context.Context, requestID, state, observedHash, driftCode, evidenceJSON string,
	completedAtMS int64,
) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	record := s.reconciliations[requestID]
	if record == nil {
		return ErrNotFound
	}
	record.State = state
	record.ObservedFactHash = observedHash
	record.DriftCode = driftCode
	record.EvidenceJSON = evidenceJSON
	record.CompletedAtMS = completedAtMS
	return nil
}

func (s *memoryStore) GetAgentReconciliation(
	_ context.Context, requestID string,
) (*AgentReconciliation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	record := s.reconciliations[requestID]
	if record == nil {
		return nil, ErrNotFound
	}
	copy := *record
	return &copy, nil
}

func (s *memoryStore) SaveL3ReviewVotes(
	_ context.Context, votes []*L3ReviewVote,
) ([]*L3ReviewVote, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, vote := range votes {
		key := vote.TaskID + ":" + vote.PlanHash + ":" + vote.Dimension
		copy := *vote
		s.l3Votes[key] = &copy
	}
	return votes, nil
}

func (s *memoryStore) ListL3ReviewVotes(
	_ context.Context, taskID, planHash string,
) ([]*L3ReviewVote, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*L3ReviewVote, 0, 4)
	for _, vote := range s.l3Votes {
		if vote.TaskID == taskID && vote.PlanHash == planHash {
			copy := *vote
			out = append(out, &copy)
		}
	}
	return out, nil
}

func (s *memoryStore) SaveHumanConfirmation(
	_ context.Context, confirmation *HumanConfirmation,
) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	copy := *confirmation
	s.confirmations[confirmation.RequestID] = &copy
	return nil
}

func (s *memoryStore) GetHumanConfirmation(
	_ context.Context, taskID, planHash string,
) (*HumanConfirmation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var latest *HumanConfirmation
	for _, confirmation := range s.confirmations {
		if confirmation.TaskID == taskID &&
			confirmation.PlanHash == planHash &&
			(latest == nil ||
				confirmation.ConfirmedAtMS > latest.ConfirmedAtMS) {
			latest = confirmation
		}
	}
	if latest == nil {
		return nil, ErrNotFound
	}
	copy := *latest
	return &copy, nil
}

func (s *memoryStore) SaveEmergencyStop(
	_ context.Context, item *EmergencyStop,
) (*EmergencyStop, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if existing := s.emergencyStops[item.StopID]; existing != nil {
		copy := *item
		copy.Version = existing.Version + 1
		s.emergencyStops[item.StopID] = &copy
		out := copy
		return &out, nil
	}
	copy := *item
	if copy.Version == 0 {
		copy.Version = 1
	}
	s.emergencyStops[item.StopID] = &copy
	out := copy
	return &out, nil
}

func (s *memoryStore) GetActiveEmergencyStops(
	_ context.Context, scope EmergencyStopContext,
) ([]*EmergencyStop, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*EmergencyStop, 0)
	for _, item := range s.emergencyStops {
		if item.State != EmergencyStopActive ||
			item.HospitalID != scope.HospitalID {
			continue
		}
		matches := item.ScopeType == EmergencyStopHospital ||
			item.ScopeType == EmergencyStopCapability &&
				item.CapabilityID == scope.CapabilityID ||
			item.ScopeType == EmergencyStopAuthorization &&
				item.AuthorizationID == scope.AuthorizationID ||
			item.ScopeType == EmergencyStopTask &&
				item.TaskID == scope.TaskID
		if matches {
			copy := *item
			out = append(out, &copy)
		}
	}
	return out, nil
}

func (s *memoryStore) IncrementPilotMetric(
	_ context.Context, governanceID, metric string, _ int64,
) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pilotMetrics[governanceID+":"+metric]++
	return nil
}

func (s *memoryStore) GetPilotMetric(
	_ context.Context, governanceID, metric string,
) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pilotMetrics[governanceID+":"+metric], nil
}

func cloneTask(task *Task) *Task {
	copy := *task
	copy.Steps = append([]TaskStep(nil), task.Steps...)
	copy.Result.Citations = append([]EvidenceRef(nil), task.Result.Citations...)
	return &copy
}

func cloneAuthorization(auth *ContinuousAuthorization) *ContinuousAuthorization {
	copy := *auth
	return &copy
}

func cloneReview(review *ReviewRecord) *ReviewRecord {
	copy := *review
	return &copy
}

type capabilityCall struct {
	grant      agentcapability.Grant
	capability string
	input      map[string]any
}

type fakeCapabilityGateway struct {
	t        *testing.T
	secret   string
	nowMS    int64
	calls    []capabilityCall
	results  map[string]CapabilityResult
	handlers map[string]func(Invocation) (CapabilityResult, error)
}

func (f *fakeCapabilityGateway) Invoke(
	_ context.Context, invocation Invocation,
) (CapabilityResult, error) {
	f.t.Helper()
	nowMS := f.nowMS
	if nowMS == 0 {
		nowMS = 10_000
	}
	if err := agentcapability.VerifyGrant(invocation.Grant, f.secret, nowMS); err != nil {
		return CapabilityResult{}, err
	}
	f.calls = append(f.calls, capabilityCall{
		grant: invocation.Grant, capability: invocation.Grant.CapabilityID, input: invocation.Input,
	})
	if handler := f.handlers[invocation.Grant.CapabilityID]; handler != nil {
		return handler(invocation)
	}
	result, ok := f.results[invocation.Grant.CapabilityID]
	if !ok {
		return CapabilityResult{}, ErrCapabilityUnavailable
	}
	return result, nil
}

func (f *fakeCapabilityGateway) count(capabilityID string) int {
	f.t.Helper()
	count := 0
	for _, call := range f.calls {
		if call.capability == capabilityID {
			count++
		}
	}
	return count
}

type fakeGenerator struct {
	result GenerationResult
}

func (f *fakeGenerator) Generate(
	_ context.Context, _ GenerationInput,
) (GenerationResult, error) {
	if f.result.Content == "" {
		return GenerationResult{Content: "test summary"}, nil
	}
	return f.result, nil
}

type ApprovingReviewer struct{}

func (ApprovingReviewer) Review(
	_ context.Context, _ ReviewRequest,
) (ReviewRecord, error) {
	return ReviewRecord{Decision: ReviewApproved, Reason: "policy checks passed"}, nil
}

type capturingReviewer struct {
	decision string
	requests []ReviewRequest
}

func (r *capturingReviewer) Review(
	_ context.Context, request ReviewRequest,
) (ReviewRecord, error) {
	r.requests = append(r.requests, request)
	return ReviewRecord{Decision: r.decision, Reason: "captured policy review"}, nil
}
