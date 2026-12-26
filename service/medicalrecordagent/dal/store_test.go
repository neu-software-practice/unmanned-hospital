package dal

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/jmoiron/sqlx"
	_ "github.com/mattn/go-sqlite3"
	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordagent/biz"
)

func openAgentTestDB(t *testing.T) *sqlx.DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "medicalrecordagent.db")
	raw, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = raw.Close() })
	raw.SetMaxOpenConns(1)
	fixture, err := os.ReadFile("../../../test/fixtures/sqlite/medicalrecordagent.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(string(fixture)); err != nil {
		t.Fatalf("apply medicalrecordagent fixture: %v", err)
	}
	return sqlx.NewDb(raw, "sqlite3")
}

func TestSQLStoreLeaseCanBeTakenOverAfterExpiryButNotBefore(t *testing.T) {
	db := openAgentTestDB(t)
	first := New(db)
	task := &biz.Task{
		TaskID: "TASK-1", Kind: biz.TaskKindPatientSummary, State: biz.TaskStateCreated,
		Goal: "总结住院资料", Actor: biz.Actor{ID: "P1", Role: "PATIENT"},
		PatientID: "P1", DelegationID: "DELEG-1",
		Plan:     &biz.Plan{Version: 1, RiskLevel: biz.RiskL0},
		PlanHash: "plan-hash", IdempotencyKey: "idem-1",
		CreatedAtMS: 1_000, UpdatedAtMS: 1_000, Version: 1,
	}
	if _, err := first.CreateTask(t.Context(), task, &biz.Delegation{
		DelegationID: "DELEG-1", TaskID: "TASK-1", Actor: task.Actor,
		Capabilities: []string{biz.CapabilityPatientRecordsRead},
		ScopeJSON:    `{"patient_id":"P1"}`, ExpiresAtMS: 20_000, CreatedAtMS: 1_000,
	}); err != nil {
		t.Fatal(err)
	}

	claimed, err := first.ClaimTask(t.Context(), "worker-a", 2_000, 3_000)
	if err != nil {
		t.Fatal(err)
	}
	if claimed.LeaseOwner != "worker-a" || claimed.Version != 2 {
		t.Fatalf("claimed task = %+v", claimed)
	}

	restarted := New(db)
	if _, err := restarted.ClaimTask(t.Context(), "worker-b", 2_999, 4_000); !errors.Is(err, biz.ErrNoWork) {
		t.Fatalf("claim before expiry error = %v, want ErrNoWork", err)
	}
	taken, err := restarted.ClaimTask(t.Context(), "worker-b", 3_000, 4_000)
	if err != nil {
		t.Fatal(err)
	}
	if taken.LeaseOwner != "worker-b" || taken.Version != 3 {
		t.Fatalf("takeover task = %+v", taken)
	}
	claimed.State = biz.TaskStateCompleted
	if _, err := first.SaveTask(t.Context(), claimed, claimed.Version); !errors.Is(err, biz.ErrVersionConflict) {
		t.Fatalf("stale save error = %v, want ErrVersionConflict", err)
	}
}

func TestSQLStoreReclaimsExpiredRunningTaskAfterCrash(t *testing.T) {
	db := openAgentTestDB(t)
	store := New(db)
	task := &biz.Task{
		TaskID: "TASK-CRASH", Kind: biz.TaskKindPatientSummary,
		State: biz.TaskStateCreated, Goal: "总结住院资料",
		Actor: biz.Actor{ID: "P1", Role: "PATIENT"}, PatientID: "P1",
		DelegationID: "DELEG-CRASH",
		Plan:         &biz.Plan{Version: 1, RiskLevel: biz.RiskL0}, PlanHash: "plan-hash",
		IdempotencyKey: "idem-crash", CreatedAtMS: 1_000, UpdatedAtMS: 1_000, Version: 1,
	}
	if _, err := store.CreateTask(t.Context(), task, &biz.Delegation{
		DelegationID: "DELEG-CRASH", TaskID: task.TaskID, Actor: task.Actor,
		Capabilities: []string{biz.CapabilityPatientRecordsRead},
		ScopeJSON:    `{"patient_id":"P1"}`, ExpiresAtMS: 20_000, CreatedAtMS: 1_000,
	}); err != nil {
		t.Fatal(err)
	}
	claimed, err := store.ClaimTask(t.Context(), "worker-a", 2_000, 3_000)
	if err != nil {
		t.Fatal(err)
	}
	claimed.State = biz.TaskStateRunning
	if _, err := store.SaveTask(t.Context(), claimed, claimed.Version); err != nil {
		t.Fatal(err)
	}
	reclaimed, err := store.ClaimTask(t.Context(), "worker-b", 3_000, 4_000)
	if err != nil {
		t.Fatalf("claim expired running task: %v", err)
	}
	if reclaimed.LeaseOwner != "worker-b" || reclaimed.State != biz.TaskStateRunning {
		t.Fatalf("reclaimed task=%+v", reclaimed)
	}
}

func TestSQLStoreRenewsTaskLeaseOnlyForCurrentActiveOwner(t *testing.T) {
	db := openAgentTestDB(t)
	store := New(db)
	task := &biz.Task{
		TaskID: "TASK-RENEW", Kind: biz.TaskKindPatientSummary,
		State: biz.TaskStateCreated, Goal: "总结住院资料",
		Actor: biz.Actor{ID: "P-RENEW", Role: "PATIENT"}, PatientID: "P-RENEW",
		DelegationID: "DELEG-RENEW",
		Plan:         &biz.Plan{Version: 1, RiskLevel: biz.RiskL0}, PlanHash: "plan-hash",
		IdempotencyKey: "idem-renew", CreatedAtMS: 1_000, UpdatedAtMS: 1_000,
		Version: 1,
	}
	if _, err := store.CreateTask(t.Context(), task, &biz.Delegation{
		DelegationID: "DELEG-RENEW", TaskID: task.TaskID, Actor: task.Actor,
		Capabilities: []string{biz.CapabilityPatientRecordsRead},
		ScopeJSON:    `{"patient_id":"P-RENEW"}`, ExpiresAtMS: 20_000, CreatedAtMS: 1_000,
	}); err != nil {
		t.Fatal(err)
	}
	claimed, err := store.ClaimTask(t.Context(), "worker-a", 2_000, 3_000)
	if err != nil {
		t.Fatal(err)
	}
	if renewed, err := store.RenewTaskLease(
		t.Context(), task.TaskID, "worker-b", 2_500, 5_000,
	); err != nil || renewed {
		t.Fatalf("wrong owner renewal=%v err=%v, want false/nil", renewed, err)
	}
	if renewed, err := store.RenewTaskLease(
		t.Context(), task.TaskID, "worker-a", 2_500, 5_000,
	); err != nil || !renewed {
		t.Fatalf("current owner renewal=%v err=%v, want true/nil", renewed, err)
	}
	renewed, err := store.GetTask(t.Context(), task.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	if renewed.LeaseOwner != "worker-a" || renewed.LeaseUntilMS != 5_000 ||
		renewed.Version != claimed.Version {
		t.Fatalf("task after renewal=%+v claimed version=%d", renewed, claimed.Version)
	}
	renewed.StopRequested = true
	stopped, err := store.SaveTask(t.Context(), renewed, renewed.Version)
	if err != nil {
		t.Fatal(err)
	}
	if alive, err := store.RenewTaskLease(
		t.Context(), task.TaskID, "worker-a", 3_500, 7_000,
	); err != nil || alive {
		t.Fatalf("stopped task renewal=%v err=%v, want false/nil", alive, err)
	}
	afterStop, err := store.GetTask(t.Context(), task.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	if afterStop.Version != stopped.Version {
		t.Fatalf("stopped task version=%d, want %d", afterStop.Version, stopped.Version)
	}
}

func TestSQLStoreClaimsStoppedRunningTaskForCancellation(t *testing.T) {
	db := openAgentTestDB(t)
	store := New(db)
	task := &biz.Task{
		TaskID: "TASK-STOP", Kind: biz.TaskKindPatientSummary,
		State: biz.TaskStateCreated, Goal: "总结住院资料",
		Actor: biz.Actor{ID: "P2", Role: "PATIENT"}, PatientID: "P2",
		DelegationID: "DELEG-STOP",
		Plan:         &biz.Plan{Version: 1, RiskLevel: biz.RiskL0}, PlanHash: "plan-hash",
		IdempotencyKey: "idem-stop", CreatedAtMS: 1_000, UpdatedAtMS: 1_000, Version: 1,
	}
	if _, err := store.CreateTask(t.Context(), task, &biz.Delegation{
		DelegationID: "DELEG-STOP", TaskID: task.TaskID, Actor: task.Actor,
		Capabilities: []string{biz.CapabilityPatientRecordsRead},
		ScopeJSON:    `{"patient_id":"P2"}`, ExpiresAtMS: 20_000, CreatedAtMS: 1_000,
	}); err != nil {
		t.Fatal(err)
	}
	claimed, err := store.ClaimTask(t.Context(), "worker-a", 2_000, 3_000)
	if err != nil {
		t.Fatal(err)
	}
	claimed.State = biz.TaskStateRunning
	saved, err := store.SaveTask(t.Context(), claimed, claimed.Version)
	if err != nil {
		t.Fatal(err)
	}
	saved.StopRequested = true
	if _, err := store.SaveTask(t.Context(), saved, saved.Version); err != nil {
		t.Fatal(err)
	}
	reclaimed, err := store.ClaimTask(t.Context(), "worker-b", 3_000, 4_000)
	if err != nil {
		t.Fatalf("claim stopped running task: %v", err)
	}
	if reclaimed.LeaseOwner != "worker-b" || !reclaimed.StopRequested {
		t.Fatalf("reclaimed stopped task=%+v", reclaimed)
	}
}

func TestSQLStoreClaimsInpatientEventOnceAndAllowsCrashRetry(t *testing.T) {
	db := openAgentTestDB(t)
	store := New(db)
	first := &biz.AgentEventReceipt{
		EventID: "EVENT-1", Topic: "inpatient.events",
		AggregateType: "ORDER", AggregateID: "ORD-1",
		EventType: "INPATIENT_RECORD_CREATED", State: biz.AgentEventProcessing,
		Attempts: 1, ReceivedAtMS: 1_000,
	}
	claimed, err := store.ClaimAgentEvent(t.Context(), first)
	if err != nil || !claimed {
		t.Fatalf("first claim = %v, %v", claimed, err)
	}
	claimed, err = store.ClaimAgentEvent(t.Context(), first)
	if err != nil || !claimed {
		t.Fatalf("processing retry claim = %v, %v", claimed, err)
	}
	if err := store.CompleteAgentEvent(t.Context(), "EVENT-1", 2, 2_000); err != nil {
		t.Fatal(err)
	}
	claimed, err = store.ClaimAgentEvent(t.Context(), first)
	if err != nil || claimed {
		t.Fatalf("processed duplicate claim = %v, %v", claimed, err)
	}
	receipt, err := store.GetAgentEventReceipt(t.Context(), "EVENT-1")
	if err != nil || receipt.State != biz.AgentEventProcessed ||
		receipt.Attempts != 2 || receipt.AuthorizationCount != 2 {
		t.Fatalf("receipt = %+v, err = %v", receipt, err)
	}
}

func TestSQLStoreQueriesContinuouslyAuthorizedTasksByResponsibleActorAndWard(t *testing.T) {
	db := openAgentTestDB(t)
	store := New(db)
	auth := &biz.ContinuousAuthorization{
		AuthorizationID: "AUTH-FILTER-1", FunctionKind: biz.FunctionNursingDispatch,
		State: biz.AuthorizationActive, HospitalID: "H1", DepartmentID: "D1",
		WardID: "WARD-FILTER-1", NurseStationID: "NS-1",
		AssignedStaffID: "NURSE-1", ResponsibleDepartment: "D1",
		ResponsibleActorID: "ADMIN-FILTER-1", CreatedBy: "ADMIN-FILTER-1",
		MaxActionsPerBatch: 2, ValidFromMS: 1, ValidUntilMS: 100_000,
		RequestID: "auth-filter-request", CreatedAtMS: 1_000,
		UpdatedAtMS: 1_000, Version: 1,
	}
	if _, err := store.CreateAuthorization(t.Context(), auth); err != nil {
		t.Fatal(err)
	}
	task := &biz.Task{
		TaskID: "TASK-FILTER-1", Kind: biz.TaskKindCareDispatch,
		State: biz.TaskStateCreated, Goal: "filter",
		Actor: biz.Actor{
			ID: "AGENT:AUTH-FILTER-1", Role: "AGENT", WardID: auth.WardID,
		},
		AuthorizationID: auth.AuthorizationID, AuthorizationVersion: 1,
		DelegationID: "DELEGATION:AUTH-FILTER-1",
		Plan:         &biz.Plan{Version: 1, RiskLevel: biz.RiskL1},
		PlanHash:     "plan-filter", IdempotencyKey: "task-filter",
		CreatedAtMS: 1_000, UpdatedAtMS: 1_000, Version: 1,
	}
	if _, err := store.CreateTask(t.Context(), task, &biz.Delegation{
		DelegationID: task.DelegationID, TaskID: task.TaskID, Actor: task.Actor,
		ExpiresAtMS: 100_000, CreatedAtMS: 1_000,
	}); err != nil {
		t.Fatal(err)
	}
	tasks, err := store.ListTasks(t.Context(), biz.TaskFilter{
		AuthorizationID: auth.AuthorizationID, WardID: auth.WardID,
		ResponsibleActorID: auth.ResponsibleActorID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(tasks) != 1 || tasks[0].TaskID != task.TaskID {
		t.Fatalf("filtered tasks = %+v", tasks)
	}
	authorizations, err := store.ListAuthorizations(
		t.Context(), biz.AuthorizationFilter{
			WardID: auth.WardID, ResponsibleActorID: auth.ResponsibleActorID,
		},
	)
	if err != nil || len(authorizations) != 1 ||
		authorizations[0].AuthorizationID != auth.AuthorizationID {
		t.Fatalf("filtered authorizations = %+v, err = %v", authorizations, err)
	}
}

func TestSQLStorePersistsReconciliationDriftWithoutTouchingCoreFacts(t *testing.T) {
	db := openAgentTestDB(t)
	store := New(db)
	record := &biz.AgentReconciliation{
		ReconciliationID: "RECON-1", TaskID: "TASK-1", ActionID: "create-1",
		CapabilityID:     biz.CapabilityCareTaskCreate,
		ExpectedFactHash: "expected-hash", State: biz.ReconciliationRunning,
		StartedAtMS: 1_000, RequestID: "reconcile-request-1",
	}
	claimed, err := store.ClaimAgentReconciliation(t.Context(), record)
	if err != nil || !claimed {
		t.Fatalf("claim reconciliation = %v, %v", claimed, err)
	}
	claimed, err = store.ClaimAgentReconciliation(t.Context(), record)
	if err != nil || !claimed {
		t.Fatalf("retry running reconciliation = %v, %v", claimed, err)
	}
	evidence := `{"expected":"v2","observed":"v3"}`
	if err := store.CompleteAgentReconciliation(
		t.Context(), record.RequestID, biz.ReconciliationDrift,
		"observed-hash", "AUTHORITATIVE_FACT_CHANGED", evidence, 2_000,
	); err != nil {
		t.Fatal(err)
	}
	claimed, err = store.ClaimAgentReconciliation(t.Context(), record)
	if err != nil || claimed {
		t.Fatalf("terminal reconciliation claim = %v, %v", claimed, err)
	}
	stored, err := store.GetAgentReconciliation(
		t.Context(), record.RequestID,
	)
	if err != nil || stored.State != biz.ReconciliationDrift ||
		stored.ObservedFactHash != "observed-hash" ||
		stored.DriftCode != "AUTHORITATIVE_FACT_CHANGED" ||
		stored.EvidenceJSON != evidence {
		t.Fatalf("stored reconciliation = %+v, err = %v", stored, err)
	}
}

func TestSQLStorePersistsIsolatedL3VotesAndHumanConfirmation(t *testing.T) {
	db := openAgentTestDB(t)
	store := New(db)
	votes := []*biz.L3ReviewVote{
		{
			TaskID: "TASK-L3", PlanHash: "plan-l3",
			Dimension: biz.L3DimensionPermission, ReviewerKind: "INDEPENDENT_POLICY",
			ReviewerID: "REVIEWER-1", SessionID: "SESSION-1",
			PromptVersion: "permission.v1", Decision: biz.ReviewApproved,
			Reason: "permission passed", ChecksJSON: `{"ok":true}`,
			CreatedAtMS: 1_000,
		},
		{
			TaskID: "TASK-L3", PlanHash: "plan-l3",
			Dimension: biz.L3DimensionSafety, ReviewerKind: "INDEPENDENT_POLICY",
			ReviewerID: "REVIEWER-2", SessionID: "SESSION-2",
			PromptVersion: "safety.v1", Decision: biz.ReviewApproved,
			Reason: "safety passed", ChecksJSON: `{"ok":true}`,
			CreatedAtMS: 1_000,
		},
	}
	if _, err := store.SaveL3ReviewVotes(t.Context(), votes); err != nil {
		t.Fatal(err)
	}
	storedVotes, err := store.ListL3ReviewVotes(t.Context(), "TASK-L3", "plan-l3")
	if err != nil || len(storedVotes) != 2 ||
		storedVotes[0].SessionID == storedVotes[1].SessionID {
		t.Fatalf("stored votes=%+v err=%v", storedVotes, err)
	}
	confirmation := &biz.HumanConfirmation{
		RequestID: "CONFIRM-L3", TaskID: "TASK-L3", PlanHash: "plan-l3",
		ConfirmerID: "LEAD-1", ConfirmerRole: "INSTITUTION_LEAD",
		HospitalID: "H1", DepartmentID: "D1", Decision: "CONFIRMED",
		Reason: "fixed plan checked", EvidenceHash: "evidence-hash",
		AuthorityVersion: "acct-rev-9", AuthorityCheckedAtMS: 2_000,
		ConfirmedAtMS: 2_000,
	}
	if err := store.SaveHumanConfirmation(t.Context(), confirmation); err != nil {
		t.Fatal(err)
	}
	stored, err := store.GetHumanConfirmation(
		t.Context(), "TASK-L3", "plan-l3",
	)
	if err != nil || stored.RequestID != "CONFIRM-L3" ||
		stored.AuthorityVersion != "acct-rev-9" {
		t.Fatalf("confirmation=%+v err=%v", stored, err)
	}
}

func TestSQLStoreEnforcesFourLevelEmergencyStopsAndPilotCounters(t *testing.T) {
	db := openAgentTestDB(t)
	store := New(db)
	stop := &biz.EmergencyStop{
		StopID: "STOP-HOSPITAL", ScopeType: biz.EmergencyStopHospital,
		ScopeID: "H1", HospitalID: "H1", State: biz.EmergencyStopActive,
		Reason: "institution stop", SetBy: "LEAD-1", SetAtMS: 1_000,
		RequestID: "stop-request-1", Version: 1,
	}
	if _, err := store.SaveEmergencyStop(t.Context(), stop); err != nil {
		t.Fatal(err)
	}
	stops, err := store.GetActiveEmergencyStops(t.Context(), biz.EmergencyStopContext{
		HospitalID: "H1", CapabilityID: "inpatient.cpoe.order.create",
		AuthorizationID: "AUTH-1", TaskID: "TASK-1",
	})
	if err != nil || len(stops) != 1 ||
		stops[0].ScopeType != biz.EmergencyStopHospital {
		t.Fatalf("active stops=%+v err=%v", stops, err)
	}
	cleared := *stop
	cleared.State = biz.EmergencyStopCleared
	cleared.ClearedBy = "LEAD-2"
	cleared.ClearedAtMS = 2_000
	if _, err := store.SaveEmergencyStop(t.Context(), &cleared); err != nil {
		t.Fatal(err)
	}
	stops, err = store.GetActiveEmergencyStops(
		t.Context(), biz.EmergencyStopContext{HospitalID: "H1"},
	)
	if err != nil || len(stops) != 0 {
		t.Fatalf("cleared stops=%+v err=%v", stops, err)
	}
	if err := store.IncrementPilotMetric(
		t.Context(), "GOV-1", "manual_overrides", 3_000,
	); err != nil {
		t.Fatal(err)
	}
	count, err := store.GetPilotMetric(t.Context(), "GOV-1", "manual_overrides")
	if err != nil || count != 1 {
		t.Fatalf("pilot metric=%d err=%v", count, err)
	}
}
