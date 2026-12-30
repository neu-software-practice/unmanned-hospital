package biz

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/neu-software-practice/unmanned-hospital/pkg/agentcapability"
	"github.com/neu-software-practice/unmanned-hospital/pkg/idgen"
	"github.com/neu-software-practice/unmanned-hospital/pkg/obs"
)

type Service struct {
	store             Store
	core              CapabilityGateway
	generator         Generator
	toolCaller        ToolCaller
	reviewer          Reviewer
	authority         Authority
	scopedAuthority   ScopedAuthority
	catalog           CapabilityCatalog
	l3Reviewer        L3Reviewer
	compliance        ComplianceChecker
	secret            string
	now               func() time.Time
	newID             func(string) string
	maxActivePerAuth  int
	maxTaskRetries    int
	maxModelTokens    int64
	inputCostPerMTok  int64
	outputCostPerMTok int64
	maxModelCost      int64
	leaseDuration     time.Duration
	leaseRenew        time.Duration
}

func NewService(deps Dependencies) *Service {
	now := deps.Options.Now
	if now == nil {
		now = time.Now
	}
	newID := deps.Options.NewID
	if newID == nil {
		newID = func(prefix string) string { return prefix + idgen.NewEventID() }
	}
	maxActive := deps.Options.MaxActiveTasksPerAuthorization
	if maxActive <= 0 {
		maxActive = 20
	}
	if maxActive > 100 {
		maxActive = 100
	}
	maxRetries := deps.Options.MaxTaskRetries
	if maxRetries <= 0 {
		maxRetries = 3
	}
	maxModelTokens := deps.Options.MaxModelTokensPerTask
	if maxModelTokens <= 0 {
		maxModelTokens = 16_000
	}
	maxModelCost := deps.Options.MaxModelCostMicrosPerTask
	if maxModelCost <= 0 {
		maxModelCost = 1_000_000
	}
	leaseDuration := deps.Options.LeaseDuration
	if leaseDuration <= 0 {
		leaseDuration = 30 * time.Second
	}
	leaseRenew := deps.Options.LeaseRenewInterval
	if leaseRenew <= 0 || leaseRenew >= leaseDuration {
		leaseRenew = leaseDuration / 3
	}
	return &Service{
		store:             deps.Store,
		core:              deps.Core,
		generator:         deps.Generator,
		toolCaller:        deps.ToolCaller,
		reviewer:          deps.Reviewer,
		authority:         deps.Authority,
		scopedAuthority:   deps.ScopedAuthority,
		catalog:           deps.Catalog,
		l3Reviewer:        deps.L3Reviewer,
		compliance:        deps.Compliance,
		secret:            deps.Options.CredentialSecret,
		now:               now,
		newID:             newID,
		maxActivePerAuth:  maxActive,
		maxTaskRetries:    maxRetries,
		maxModelTokens:    maxModelTokens,
		inputCostPerMTok:  deps.Options.InputCostMicrosPerMillionTokens,
		outputCostPerMTok: deps.Options.OutputCostMicrosPerMillionTokens,
		maxModelCost:      maxModelCost,
		leaseDuration:     leaseDuration,
		leaseRenew:        leaseRenew,
	}
}

func (s *Service) CreateTask(
	ctx context.Context, input CreateTaskInput,
) (*Task, error) {
	if s.store == nil || s.core == nil || strings.TrimSpace(input.IdempotencyKey) == "" ||
		strings.TrimSpace(input.Goal) == "" {
		return nil, ErrForbidden
	}
	if input.Kind == TaskKindTreatmentWorkflow {
		return s.createTreatmentWorkflowTask(ctx, input)
	}
	if input.Kind == TaskKindAdminRuntimeBrief {
		return s.createAdminRuntimeBriefTask(ctx, input)
	}
	capabilityID, draft, err := taskCapability(input.Kind, input.Actor.Role)
	if err != nil {
		return nil, err
	}
	definition, err := s.resolveCatalogCapability(
		ctx, capabilityID, input.Actor.Role,
	)
	if err != nil {
		return nil, err
	}
	if input.Actor.Role == "PATIENT" && input.PatientID != input.Actor.ID {
		return nil, ErrForbidden
	}
	if input.PatientID == "" &&
		input.Kind != TaskKindPatientRecordResponse &&
		input.Kind != TaskKindPatientRequestSubmit &&
		input.Kind != TaskKindDoctorDraftSave {
		return nil, ErrForbidden
	}
	nowMS := s.now().UnixMilli()
	expiresAt := input.ExpiresAtMS
	if expiresAt == 0 {
		expiresAt = nowMS + int64((15*time.Minute)/time.Millisecond)
	}
	if expiresAt <= nowMS {
		return nil, ErrForbidden
	}
	taskID := s.newID("TASK_")
	task := &Task{
		TaskID:         taskID,
		Kind:           input.Kind,
		State:          TaskStateCreated,
		Goal:           strings.TrimSpace(input.Goal),
		Actor:          input.Actor,
		PatientID:      input.PatientID,
		EncounterNo:    input.EncounterNo,
		DelegationID:   s.newID("DELEG_"),
		IdempotencyKey: input.IdempotencyKey,
		CreatedAtMS:    nowMS,
		UpdatedAtMS:    nowMS,
		Version:        1,
	}
	planInput := defaultCapabilityInput(task)
	if strings.TrimSpace(input.InputJSON) != "" {
		if err := json.Unmarshal([]byte(input.InputJSON), &planInput); err != nil {
			return nil, ErrForbidden
		}
	}
	if input.Kind == TaskKindDoctorDraftSave {
		encounterNo, _ := planInput["encounter_no"].(string)
		encounterNo = strings.TrimSpace(encounterNo)
		taskEncounterNo := strings.TrimSpace(task.EncounterNo)
		if encounterNo == "" ||
			(taskEncounterNo != "" && taskEncounterNo != encounterNo) {
			return nil, ErrForbidden
		}
		task.EncounterNo = encounterNo
		planInput["encounter_no"] = encounterNo
	}
	task.Plan, err = singleCapabilityPlan(
		task, capabilityID, definition.Version, definition.RiskLevel,
		draft, planInput,
	)
	if err != nil {
		return nil, err
	}
	hash, err := planHash(task.Plan)
	if err != nil {
		return nil, err
	}
	task.PlanHash = hash
	delegation := &Delegation{
		DelegationID: task.DelegationID,
		TaskID:       task.TaskID,
		Actor:        input.Actor,
		Capabilities: []string{capabilityID},
		ScopeJSON:    mustJSON(taskScope(task)),
		ExpiresAtMS:  expiresAt,
		CreatedAtMS:  nowMS,
	}
	created, err := s.store.CreateTask(ctx, task, delegation)
	if err != nil {
		return nil, err
	}
	_ = s.store.AppendAudit(ctx, AuditEvent{
		EntityType: "task", EntityID: created.TaskID, Action: "TASK_CREATED",
		ActorID: input.Actor.ID, DelegationID: created.DelegationID,
		PayloadJSON: mustJSON(map[string]any{
			"kind": created.Kind, "patient_id": created.PatientID,
			"capabilities": []string{capabilityID},
		}),
		CreatedAtMS: nowMS,
	})
	obs.AddMedicalRecordAgentTask(created.Kind, created.State)
	return created, nil
}

func (s *Service) createAdminRuntimeBriefTask(
	ctx context.Context, input CreateTaskInput,
) (*Task, error) {
	if input.Actor.Role != "ADMIN" ||
		strings.TrimSpace(input.WardID) == "" ||
		strings.TrimSpace(input.NurseStationID) == "" ||
		input.FromMS <= 0 || input.ToMS <= input.FromMS {
		return nil, ErrForbidden
	}
	nowMS := s.now().UnixMilli()
	expiresAt := input.ExpiresAtMS
	if expiresAt == 0 {
		expiresAt = nowMS + int64((15*time.Minute)/time.Millisecond)
	}
	if expiresAt <= nowMS {
		return nil, ErrForbidden
	}
	capabilityIDs := []string{
		CapabilityBedCandidatesRead, CapabilityNurseAvailabilityRead,
		CapabilityNursingTaskLoadRead, CapabilityWorkloadAggregateRead,
	}
	definitions := make([]CapabilityCatalogItem, 0, len(capabilityIDs))
	for _, capabilityID := range capabilityIDs {
		definition, err := s.resolveCatalogCapability(
			ctx, capabilityID, input.Actor.Role,
		)
		if err != nil {
			return nil, err
		}
		definitions = append(definitions, definition)
	}
	actor := input.Actor
	actor.WardID = input.WardID
	actor.NurseStationID = input.NurseStationID
	steps := []PlanStep{
		{
			ActionID: "beds", CapabilityID: CapabilityBedCandidatesRead,
			CapabilityVer: definitions[0].Version,
			Input: map[string]any{
				"ward_id": input.WardID, "nurse_station_id": input.NurseStationID,
				"limit": 100,
			},
			ObjectType: "ward", ObjectID: input.WardID,
		},
		{
			ActionID: "staff", CapabilityID: CapabilityNurseAvailabilityRead,
			CapabilityVer: definitions[1].Version,
			Input: map[string]any{
				"ward_id": input.WardID, "nurse_station_id": input.NurseStationID,
				"at_ms": nowMS, "limit": 100,
			},
			ObjectType: "ward", ObjectID: input.WardID,
		},
		{
			ActionID: "load", CapabilityID: CapabilityNursingTaskLoadRead,
			CapabilityVer: definitions[2].Version,
			Input: map[string]any{
				"ward_id": input.WardID, "nurse_station_id": input.NurseStationID,
				"at_ms": nowMS, "limit": 100,
			},
			ObjectType: "ward", ObjectID: input.WardID,
		},
		{
			ActionID: "workload", CapabilityID: CapabilityWorkloadAggregateRead,
			CapabilityVer: definitions[3].Version,
			Input: map[string]any{
				"ward_id": input.WardID, "nurse_station_id": input.NurseStationID,
				"from_ms": input.FromMS, "to_ms": input.ToMS,
				"dataset": "REAL", "limit": 100,
			},
			ObjectType: "ward", ObjectID: input.WardID,
		},
	}
	plan := &Plan{Version: 1, RiskLevel: RiskL0, Steps: steps}
	hash, err := planHash(plan)
	if err != nil {
		return nil, err
	}
	task := &Task{
		TaskID: s.newID("TASK_"), Kind: TaskKindAdminRuntimeBrief,
		State: TaskStateCreated, Goal: strings.TrimSpace(input.Goal),
		Actor: actor, DelegationID: s.newID("DELEG_"),
		IdempotencyKey: input.IdempotencyKey, Plan: plan, PlanHash: hash,
		CreatedAtMS: nowMS, UpdatedAtMS: nowMS, Version: 1,
	}
	created, err := s.store.CreateTask(ctx, task, &Delegation{
		DelegationID: task.DelegationID, TaskID: task.TaskID, Actor: actor,
		Capabilities: capabilityIDs, ScopeJSON: mustJSON(map[string]any{
			"ward_id": input.WardID, "nurse_station_id": input.NurseStationID,
			"from_ms": input.FromMS, "to_ms": input.ToMS,
		}), ExpiresAtMS: expiresAt, CreatedAtMS: nowMS,
	})
	if err != nil {
		return nil, err
	}
	_ = s.store.AppendAudit(ctx, AuditEvent{
		EntityType: "task", EntityID: created.TaskID, Action: "TASK_CREATED",
		ActorID: actor.ID, DelegationID: created.DelegationID,
		PayloadJSON: mustJSON(map[string]any{
			"kind": created.Kind, "ward_id": input.WardID,
			"nurse_station_id": input.NurseStationID,
			"capabilities":     capabilityIDs,
		}), CreatedAtMS: nowMS,
	})
	obs.AddMedicalRecordAgentTask(created.Kind, created.State)
	return created, nil
}

func taskCapability(kind, role string) (string, bool, error) {
	switch kind {
	case TaskKindPatientSummary:
		if role != "PATIENT" {
			return "", false, ErrForbidden
		}
		return CapabilityPatientRecordsRead, false, nil
	case TaskKindDoctorSummary:
		if role != "DOCTOR" {
			return "", false, ErrForbidden
		}
		return CapabilityDoctorClinicalRead, false, nil
	case TaskKindDoctorDraft:
		if role != "DOCTOR" {
			return "", false, ErrForbidden
		}
		return CapabilityDoctorClinicalRead, true, nil
	case TaskKindPatientRecordResponse:
		if role != "PATIENT" {
			return "", false, ErrForbidden
		}
		return CapabilityPatientRecordResponse, false, nil
	case TaskKindPatientRequestSubmit:
		if role != "PATIENT" {
			return "", false, ErrForbidden
		}
		return CapabilityPatientRequestSubmit, false, nil
	case TaskKindDoctorDraftSave:
		if role != "DOCTOR" {
			return "", false, ErrForbidden
		}
		return CapabilityDoctorDraftSave, false, nil
	default:
		return "", false, ErrForbidden
	}
}

func singleCapabilityPlan(
	task *Task, capabilityID string, capabilityVersion int32,
	riskLevel string, _ bool, input map[string]any,
) (*Plan, error) {
	objectType, objectID := "patient", task.PatientID
	expectedVersion := int64(0)
	switch capabilityID {
	case CapabilityDoctorClinicalRead:
		if task.EncounterNo != "" {
			objectType, objectID = "encounter", task.EncounterNo
		}
	case CapabilityPatientRecordResponse:
		objectType = "inpatient_record"
		objectID, _ = input["record_id"].(string)
		expectedVersion, _ = numberToInt64(input["expected_version"])
	case CapabilityDoctorDraftSave:
		objectType = "encounter"
		objectID = strings.TrimSpace(task.EncounterNo)
		encounterNo, _ := input["encounter_no"].(string)
		parsedVersion, ok := numberToInt64(input["expected_version"])
		if objectID == "" || strings.TrimSpace(encounterNo) != objectID ||
			!ok || parsedVersion <= 0 {
			return nil, ErrForbidden
		}
		expectedVersion = parsedVersion
	case CapabilityPatientRequestSubmit:
		objectType, objectID = "patient", task.PatientID
	}
	if riskLevel == "" {
		riskLevel = RiskL0
	}
	return &Plan{
		Version:   1,
		RiskLevel: riskLevel,
		Steps: []PlanStep{{
			ActionID:        "read-1",
			CapabilityID:    capabilityID,
			CapabilityVer:   capabilityVersion,
			Input:           input,
			ObjectType:      objectType,
			ObjectID:        objectID,
			ExpectedVersion: expectedVersion,
		}},
	}, nil
}

func defaultCapabilityInput(task *Task) map[string]any {
	return map[string]any{
		"patient_id": task.PatientID, "encounter_no": task.EncounterNo,
		"limit": 50,
	}
}

func numberToInt64(value any) (int64, bool) {
	switch current := value.(type) {
	case float64:
		return int64(current), current == float64(int64(current))
	case int64:
		return current, true
	case int:
		return int64(current), true
	case json.Number:
		parsed, err := current.Int64()
		return parsed, err == nil
	default:
		return 0, false
	}
}

func (s *Service) resolveCatalogCapability(
	ctx context.Context, capabilityID, actorRole string,
) (CapabilityCatalogItem, error) {
	if s.catalog == nil {
		return CapabilityCatalogItem{}, ErrCapabilityUnavailable
	}
	items, err := s.catalog.ListAgentCapabilities(ctx, actorRole)
	if err != nil {
		return CapabilityCatalogItem{}, err
	}
	var selected *CapabilityCatalogItem
	for i := range items {
		item := items[i]
		if item.CapabilityID != capabilityID {
			continue
		}
		if selected == nil || item.Version > selected.Version {
			selected = &item
		}
	}
	if selected == nil || selected.Version <= 0 || !selected.Enabled {
		return CapabilityCatalogItem{}, ErrCapabilityUnavailable
	}
	return *selected, nil
}

func (s *Service) resolveCatalogCapabilityVersion(
	ctx context.Context, capabilityID, actorRole string,
) (CapabilityCatalogItem, error) {
	if s.catalog == nil {
		return CapabilityCatalogItem{}, ErrCapabilityUnavailable
	}
	items, err := s.catalog.ListAgentCapabilities(ctx, actorRole)
	if err != nil {
		return CapabilityCatalogItem{}, err
	}
	var selected *CapabilityCatalogItem
	for i := range items {
		item := items[i]
		if item.CapabilityID != capabilityID {
			continue
		}
		if selected == nil || item.Version > selected.Version {
			selected = &item
		}
	}
	if selected == nil || selected.Version <= 0 {
		return CapabilityCatalogItem{}, ErrCapabilityUnavailable
	}
	return *selected, nil
}

func taskScope(task *Task) map[string]any {
	return map[string]any{
		"patient_id": task.PatientID, "encounter_no": task.EncounterNo,
	}
}

func planEvidence(plan *Plan) []EvidenceRef {
	if plan == nil {
		return nil
	}
	evidence := make([]EvidenceRef, 0, len(plan.Steps))
	for _, step := range plan.Steps {
		evidence = append(evidence, EvidenceRef{
			Type: step.ObjectType, ID: step.ObjectID,
			Version: step.ExpectedVersion, Field: "fixed_plan_object",
		})
	}
	return evidence
}

func (s *Service) GetTask(
	ctx context.Context, actor Actor, taskID string,
) (*Task, error) {
	task, err := s.store.GetTask(ctx, taskID)
	if err != nil {
		return nil, err
	}
	if actor.Role == "PATIENT" && task.PatientID != actor.ID {
		return nil, ErrForbidden
	}
	if actor.Role == "DOCTOR" && task.Actor.ID != actor.ID {
		return nil, ErrForbidden
	}
	if actor.Role != "PATIENT" && actor.Role != "DOCTOR" && actor.Role != "ADMIN" {
		return nil, ErrForbidden
	}
	return task, nil
}

func (s *Service) ListTasks(
	ctx context.Context, actor Actor, filter TaskFilter,
) ([]*Task, error) {
	if s.store == nil || (actor.Role != "PATIENT" && actor.Role != "DOCTOR" &&
		actor.Role != "ADMIN") || filter.Offset < 0 {
		return nil, ErrForbidden
	}
	if actor.Role != "ADMIN" {
		filter.ActorID = actor.ID
	}
	return s.store.ListTasks(ctx, filter)
}

func (s *Service) ControlTask(
	ctx context.Context, input TaskControlInput,
) (*Task, error) {
	if s.store == nil || strings.TrimSpace(input.TaskID) == "" ||
		strings.TrimSpace(input.Reason) == "" ||
		strings.TrimSpace(input.RequestID) == "" ||
		(input.Action != "STOP" && input.Action != "TAKE_OVER") {
		return nil, ErrForbidden
	}
	task, err := s.store.GetTask(ctx, input.TaskID)
	if err != nil {
		return nil, err
	}
	if input.Actor.Role != "ADMIN" && input.Actor.ID != task.Actor.ID {
		return nil, ErrForbidden
	}
	switch task.State {
	case TaskStateCompleted, TaskStateFailed, TaskStateCancelled, TaskStateHumanTakeover:
		return task, nil
	}
	nowMS := s.now().UnixMilli()
	task.StopRequested = true
	if input.Action == "TAKE_OVER" {
		task.State = TaskStateHumanTakeover
		task.LeaseOwner = ""
		task.LeaseUntilMS = 0
	} else if task.State != TaskStateRunning {
		task.State = TaskStateCancelled
		task.LeaseUntilMS = 0
	}
	task.UpdatedAtMS = nowMS
	saved, err := s.store.SaveTask(ctx, task, task.Version)
	if err != nil {
		return nil, err
	}
	obs.AddMedicalRecordAgentTask(saved.Kind, saved.State)
	obs.AddMedicalRecordAgentOperation(
		strings.ToLower(input.Action), saved.State,
	)
	s.recordPilotMetric(ctx, saved, "manual_overrides")
	if input.Action == "TAKE_OVER" {
		s.recordPilotMetric(ctx, saved, "takeovers")
	}
	_ = s.store.AppendAudit(ctx, AuditEvent{
		EntityType: "task", EntityID: task.TaskID, Action: "TASK_" + input.Action,
		ActorID: input.Actor.ID, AuthorizationID: task.AuthorizationID,
		PayloadJSON: mustJSON(map[string]any{
			"reason": strings.TrimSpace(input.Reason), "request_id": input.RequestID,
			"state": saved.State,
		}),
		CreatedAtMS: nowMS,
	})
	return saved, nil
}

func (s *Service) RunOnce(ctx context.Context, workerID string) (bool, error) {
	if s.store == nil || s.core == nil {
		return false, nil
	}
	nowMS := s.now().UnixMilli()
	scheduled := false
	authorizations, err := s.store.ListAuthorizations(
		ctx, AuthorizationFilter{State: AuthorizationActive},
	)
	if err != nil {
		return false, err
	}
	for _, auth := range authorizations {
		if auth.FunctionKind != FunctionNursingDispatch {
			continue
		}
		worked, scheduleErr := s.scheduleAuthorization(ctx, auth, nowMS, true)
		if scheduleErr != nil {
			return scheduled, scheduleErr
		}
		scheduled = scheduled || worked
	}
	task, err := s.store.ClaimTask(
		ctx, workerID, nowMS, nowMS+s.leaseDuration.Milliseconds(),
	)
	if errors.Is(err, ErrNoWork) {
		return scheduled, nil
	}
	if err != nil {
		return false, err
	}
	stopHeartbeat := s.startTaskLeaseHeartbeat(ctx, task.TaskID, workerID)
	defer stopHeartbeat()
	if task.StopRequested {
		task.State = TaskStateCancelled
		task.LeaseOwner = ""
		task.LeaseUntilMS = 0
		task.UpdatedAtMS = nowMS
		_, saveErr := s.store.SaveTask(ctx, task, task.Version)
		if saveErr == nil {
			obs.AddMedicalRecordAgentTask(task.Kind, task.State)
		}
		return true, saveErr
	}
	if stopped, stopErr := s.applyTaskEmergencyStop(
		ctx, task, nowMS,
	); stopErr != nil || stopped {
		return true, stopErr
	}
	if task.AuthorizationID == "" {
		delegation, getErr := s.store.GetDelegation(ctx, task.DelegationID)
		if getErr != nil || delegation.TaskID != task.TaskID ||
			delegation.ExpiresAtMS <= nowMS {
			if failErr := s.failTask(
				ctx, task, "DELEGATION_EXPIRED", nowMS,
			); failErr != nil {
				return true, failErr
			}
			return true, nil
		}
	}
	switch task.Kind {
	case TaskKindPatientSummary, TaskKindDoctorSummary, TaskKindDoctorDraft:
		return true, s.runReadAndGenerate(ctx, task, nowMS)
	case TaskKindAdminRuntimeBrief:
		return true, s.runAdminRuntimeBrief(ctx, task, nowMS)
	case TaskKindCareDispatch:
		return true, s.runCareDispatch(ctx, task, nowMS)
	case TaskKindAuthorizedAction:
		return true, s.runCareDispatch(ctx, task, nowMS)
	case TaskKindPatientRecordResponse, TaskKindPatientRequestSubmit,
		TaskKindDoctorDraftSave:
		return true, s.runSingleAuthorizedCapability(ctx, task, nowMS)
	case TaskKindTreatmentWorkflow:
		return true, s.runTreatmentWorkflow(ctx, task, nowMS)
	default:
		task.State = TaskStateFailed
		task.ErrorCode = "TASK_KIND_NOT_AVAILABLE"
		task.LeaseOwner = ""
		task.LeaseUntilMS = 0
		task.UpdatedAtMS = nowMS
		_, err := s.store.SaveTask(ctx, task, task.Version)
		if err == nil {
			obs.AddMedicalRecordAgentTask(task.Kind, task.State)
		}
		return true, err
	}
}

func (s *Service) startTaskLeaseHeartbeat(
	ctx context.Context, taskID, workerID string,
) func() {
	heartbeatCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(s.leaseRenew)
		defer ticker.Stop()
		for {
			select {
			case <-heartbeatCtx.Done():
				return
			case <-ticker.C:
				nowMS := s.now().UnixMilli()
				renewed, err := s.store.RenewTaskLease(
					heartbeatCtx, taskID, workerID, nowMS,
					nowMS+s.leaseDuration.Milliseconds(),
				)
				if err != nil {
					log.Printf(
						"medicalrecordagent lease renewal failed task=%s worker=%s: %v",
						taskID, workerID, err,
					)
					continue
				}
				if !renewed {
					return
				}
			}
		}
	}()
	return func() {
		cancel()
		<-done
	}
}

func (s *Service) runCareDispatch(
	ctx context.Context, task *Task, nowMS int64,
) error {
	auth, err := s.store.GetAuthorization(ctx, task.AuthorizationID)
	if err != nil {
		return s.failTask(ctx, task, "AUTHORIZATION_UNAVAILABLE", nowMS)
	}
	if _, pauseErr := s.pauseIfResponsibleInactive(ctx, auth, nowMS); pauseErr != nil {
		return pauseErr
	}
	if auth.State != AuthorizationActive ||
		auth.ValidFromMS > nowMS ||
		(auth.ValidUntilMS > 0 && auth.ValidUntilMS <= nowMS) {
		task.State = TaskStateCancelled
		task.ErrorCode = "AUTHORIZATION_NOT_ACTIVE"
		task.LeaseOwner = ""
		task.LeaseUntilMS = 0
		task.UpdatedAtMS = nowMS
		_, err := s.store.SaveTask(ctx, task, task.Version)
		return err
	}
	if task.Plan == nil {
		return s.failTask(ctx, task, "INVALID_PLAN", nowMS)
	}
	if s.cancelTaskIfGovernanceChanged(ctx, task, nowMS) {
		return nil
	}
	if task.Plan.RiskLevel == RiskL2 {
		if task.State == TaskStateCreated {
			review, getErr := s.store.GetReview(ctx, task.TaskID, task.PlanHash)
			if errors.Is(getErr, ErrNotFound) {
				task.State = TaskStateWaitingReview
				task.LeaseOwner = ""
				task.LeaseUntilMS = 0
				task.UpdatedAtMS = nowMS
				_, saveErr := s.store.SaveTask(ctx, task, task.Version)
				return saveErr
			}
			if getErr != nil {
				return getErr
			}
			if review.Decision != ReviewApproved {
				return s.waitForHuman(ctx, task, "REVIEW_NOT_APPROVED", nowMS)
			}
		} else if task.State == TaskStateWaitingReview {
			review, getErr := s.store.GetReview(ctx, task.TaskID, task.PlanHash)
			if errors.Is(getErr, ErrNotFound) {
				decision, reviewErr := s.reviewer.Review(ctx, ReviewRequest{
					TaskID: task.TaskID, PlanHash: task.PlanHash,
					RiskLevel: task.Plan.RiskLevel, PlanJSON: mustJSON(task.Plan),
					EvidenceJSON:  mustJSON(planEvidence(task.Plan)),
					PolicyVersion: "AGENT_POLICY_V1",
				})
				if reviewErr != nil {
					return s.waitForHuman(ctx, task, "REVIEW_UNAVAILABLE", nowMS)
				}
				if decision.ReviewerID != "" &&
					decision.ReviewerID == task.Actor.ID {
					return s.failTask(ctx, task, "SELF_REVIEW_FORBIDDEN", nowMS)
				}
				if decision.ReviewerID == "" {
					decision.ReviewerID = "POLICY_REVIEWER_V1"
				}
				if decision.ReviewerKind == "" {
					decision.ReviewerKind = "DETERMINISTIC_POLICY"
				}
				if decision.SessionID == "" {
					decision.SessionID = s.newID("REVIEW_")
				}
				if decision.ReviewID == "" {
					decision.ReviewID = s.newID("REVIEW_")
				}
				decision.TaskID = task.TaskID
				decision.PlanHash = task.PlanHash
				decision.RiskLevel = task.Plan.RiskLevel
				decision.CreatedAtMS = nowMS
				review, saveErr := s.store.SaveReview(ctx, &decision)
				if saveErr != nil {
					return saveErr
				}
				obs.AddMedicalRecordAgentReview(review.RiskLevel, review.Decision)
				obs.AddMedicalRecordAgentOperation("review", review.Decision)
				if review.Decision != ReviewApproved {
					return s.waitForHuman(ctx, task, "REVIEW_NOT_APPROVED", nowMS)
				}
			} else if getErr != nil {
				return getErr
			} else if review.Decision != ReviewApproved {
				return s.waitForHuman(ctx, task, "REVIEW_NOT_APPROVED", nowMS)
			}
		}
	}
	if task.Plan.RiskLevel == RiskL3 {
		var ready bool
		task, ready, err = s.gateL3(
			ctx, task, s.now().UnixMilli(),
		)
		if err != nil {
			return err
		}
		if !ready {
			return nil
		}
	}
	task.State = TaskStateRunning
	task.UpdatedAtMS = nowMS
	task, err = s.store.SaveTask(ctx, task, task.Version)
	if err != nil {
		return err
	}
	for index, step := range task.Plan.Steps {
		latest, getErr := s.store.GetTask(ctx, task.TaskID)
		if getErr != nil {
			return getErr
		}
		task = latest
		currentAuth, getErr := s.store.GetAuthorization(ctx, task.AuthorizationID)
		if getErr == nil {
			_, getErr = s.pauseIfResponsibleInactive(
				ctx, currentAuth, s.now().UnixMilli(),
			)
		}
		if getErr != nil || currentAuth.State != AuthorizationActive ||
			currentAuth.Version != task.AuthorizationVersion {
			task.State = TaskStateCancelled
			task.ErrorCode = "AUTHORIZATION_CHANGED"
			task.LeaseOwner = ""
			task.LeaseUntilMS = 0
			task.UpdatedAtMS = s.now().UnixMilli()
			_, saveErr := s.store.SaveTask(ctx, task, task.Version)
			return saveErr
		}
		if task.StopRequested {
			return s.finishStoppedTask(ctx, task, "STOP_REQUESTED")
		}
		if stopped, stopErr := s.applyTaskEmergencyStop(
			ctx, task, s.now().UnixMilli(),
		); stopErr != nil || stopped {
			return stopErr
		}
		if s.cancelTaskIfGovernanceChanged(
			ctx, task, s.now().UnixMilli(),
		) {
			return nil
		}
		result, grant, invokeErr := s.invoke(
			ctx, task, step, step.ActionID, currentAuth,
		)
		if invokeErr != nil {
			return s.retryOrFailTask(
				ctx, task, careFailureCode(index, "CAPABILITY_UNAVAILABLE"),
				s.now().UnixMilli(), true,
			)
		}
		if result.Outcome != CapabilitySucceeded {
			if result.Outcome == "DENIED" {
				s.recordPilotMetric(ctx, task, "unauthorized_attempts")
			}
			if result.Authoritative && result.ResultJSON != "" {
				latestTask, latestErr := s.store.GetTask(ctx, task.TaskID)
				if latestErr != nil {
					return latestErr
				}
				partialStep := TaskStep{
					ActionID:     step.ActionID,
					CapabilityID: step.CapabilityID,
					State:        "PARTIAL",
					ResultJSON:   result.ResultJSON,
				}
				latestTask.Steps = append(latestTask.Steps, partialStep)
				if _, saveErr := s.store.SaveAction(ctx, &ActionRecord{
					TaskID: latestTask.TaskID, ActionID: step.ActionID,
					CapabilityID:   step.CapabilityID,
					IdempotencyKey: latestTask.TaskID + ":" + step.ActionID,
					GrantID:        grant.GrantID, State: "PARTIAL",
					ResultJSON:  result.ResultJSON,
					CreatedAtMS: nowMS, UpdatedAtMS: s.now().UnixMilli(),
				}); saveErr != nil {
					return saveErr
				}
				latestTask.UpdatedAtMS = s.now().UnixMilli()
				task, err = s.store.SaveTask(
					ctx, latestTask, latestTask.Version,
				)
				if err != nil {
					return err
				}
				return s.retryOrFailTask(
					ctx, task, "CAPABILITY_PARTIAL_FAILURE",
					s.now().UnixMilli(), false,
				)
			}
			return s.retryOrFailTask(
				ctx, task, careFailureCode(index, "CAPABILITY_FAILED"),
				s.now().UnixMilli(), result.Retryable,
			)
		}
		if !result.Authoritative {
			return s.failTask(
				ctx, task, careFailureCode(index, "NON_AUTHORITATIVE_RESULT"),
				s.now().UnixMilli(),
			)
		}
		latest, getErr = s.store.GetTask(ctx, task.TaskID)
		if getErr != nil {
			return getErr
		}
		task = latest
		stepRecord := TaskStep{
			ActionID: step.ActionID, CapabilityID: step.CapabilityID,
			State: "COMPLETED", ResultJSON: result.ResultJSON,
		}
		task.Steps = append(task.Steps, stepRecord)
		action := &ActionRecord{
			TaskID: task.TaskID, ActionID: step.ActionID,
			CapabilityID:   step.CapabilityID,
			IdempotencyKey: task.TaskID + ":" + step.ActionID,
			GrantID:        grant.GrantID, State: "COMPLETED",
			ResultJSON: result.ResultJSON, CreatedAtMS: nowMS,
			UpdatedAtMS: s.now().UnixMilli(),
		}
		if _, saveErr := s.store.SaveAction(ctx, action); saveErr != nil {
			return saveErr
		}
		task.UpdatedAtMS = s.now().UnixMilli()
		task, err = s.store.SaveTask(ctx, task, task.Version)
		if err != nil {
			return err
		}
		if task.StopRequested {
			return s.finishStoppedTask(ctx, task, "STOP_REQUESTED")
		}
	}
	if task.State == TaskStateHumanTakeover {
		return nil
	}
	task.State = TaskStateCompleted
	task.ResultStatus = "AUTHORITATIVE_READBACK"
	task.LeaseOwner = ""
	task.LeaseUntilMS = 0
	task.UpdatedAtMS = s.now().UnixMilli()
	_, err = s.store.SaveTask(ctx, task, task.Version)
	if err == nil {
		obs.AddMedicalRecordAgentTask(task.Kind, task.State)
	}
	return err
}

func (s *Service) finishStoppedTask(
	ctx context.Context, task *Task, code string,
) error {
	if task.State != TaskStateHumanTakeover {
		task.State = TaskStateCancelled
	}
	task.ErrorCode = code
	task.LeaseOwner = ""
	task.LeaseUntilMS = 0
	task.UpdatedAtMS = s.now().UnixMilli()
	_, err := s.store.SaveTask(ctx, task, task.Version)
	if err == nil {
		obs.AddMedicalRecordAgentOperation("stop", code)
	}
	return err
}

func careFailureCode(stepIndex int, code string) string {
	if stepIndex > 0 {
		return code + "_AFTER_PRIOR_FACTS"
	}
	return code
}

func (s *Service) waitForHuman(
	ctx context.Context, task *Task, code string, nowMS int64,
) error {
	task.State = TaskStateWaitingHuman
	task.ErrorCode = code
	task.LeaseOwner = ""
	task.LeaseUntilMS = 0
	task.UpdatedAtMS = nowMS
	_, err := s.store.SaveTask(ctx, task, task.Version)
	if err == nil {
		obs.AddMedicalRecordAgentOperation("escalation", code)
	}
	return err
}

func (s *Service) runReadAndGenerate(
	ctx context.Context, task *Task, nowMS int64,
) error {
	if task.Plan == nil || len(task.Plan.Steps) != 1 {
		return s.failTask(ctx, task, "INVALID_PLAN", nowMS)
	}
	step := task.Plan.Steps[0]
	result, _, err := s.invoke(ctx, task, step, "read-1", nil)
	if err != nil {
		return s.retryOrFailTask(ctx, task, "CAPABILITY_UNAVAILABLE", nowMS, true)
	}
	if result.Outcome != CapabilitySucceeded {
		return s.retryOrFailTask(
			ctx, task, "CAPABILITY_FAILED", nowMS, result.Retryable,
		)
	}
	if !result.Authoritative {
		return s.failTask(ctx, task, "NON_AUTHORITATIVE_RESULT", nowMS)
	}
	generated, err := s.generator.Generate(ctx, GenerationInput{
		TaskID:   task.TaskID,
		Goal:     task.Goal,
		DataJSON: result.ResultJSON,
		Evidence: result.Evidence,
		Draft:    task.Kind == TaskKindDoctorDraft,
	})
	if err != nil {
		return s.failTask(ctx, task, "GENERATION_FAILED", nowMS)
	}
	if generated.TotalTokens > s.maxModelTokens {
		return s.failTask(
			ctx, task, "MODEL_TOKEN_BUDGET_EXCEEDED", nowMS,
		)
	}
	estimatedCost := modelTokenCost(
		generated.InputTokens, generated.OutputTokens,
		s.inputCostPerMTok, s.outputCostPerMTok,
	)
	if estimatedCost > s.maxModelCost {
		return s.failTask(
			ctx, task, "MODEL_COST_BUDGET_EXCEEDED", nowMS,
		)
	}
	if !citationsAreGrounded(generated.Citations, result.Evidence) {
		return s.failTask(ctx, task, "UNGROUNDED_CITATION", nowMS)
	}
	task.Result = Result{
		Output: generated.Content, Citations: generated.Citations,
		Draft:    task.Kind == TaskKindDoctorDraft,
		Provider: generated.Provider, Model: generated.Model,
		PromptVersion: generated.PromptVersion,
		InputTokens:   generated.InputTokens, OutputTokens: generated.OutputTokens,
		TotalTokens:         generated.TotalTokens,
		EstimatedCostMicros: estimatedCost,
	}
	task.ResultStatus = "AUTHORITATIVE_SOURCE"
	task.State = TaskStateCompleted
	task.Steps = []TaskStep{{
		ActionID: "read-1", CapabilityID: step.CapabilityID,
		State: "COMPLETED", ResultJSON: result.ResultJSON,
	}}
	task.LeaseOwner = ""
	task.LeaseUntilMS = 0
	task.UpdatedAtMS = nowMS
	_, err = s.store.SaveTask(ctx, task, task.Version)
	if err != nil {
		return err
	}
	obs.AddMedicalRecordAgentTask(task.Kind, task.State)
	_ = s.store.AppendAudit(ctx, AuditEvent{
		EntityType: "task", EntityID: task.TaskID, Action: "TASK_COMPLETED",
		ActorID: task.Actor.ID, DelegationID: task.DelegationID,
		PayloadJSON: mustJSON(map[string]any{
			"plan_hash": task.PlanHash, "result_status": task.ResultStatus,
			"citations": len(task.Result.Citations),
		}),
		CreatedAtMS: nowMS,
	})
	return nil
}

func (s *Service) runAdminRuntimeBrief(
	ctx context.Context, task *Task, nowMS int64,
) error {
	if task.Plan == nil || len(task.Plan.Steps) != 4 {
		return s.failTask(ctx, task, "INVALID_PLAN", nowMS)
	}
	allowed := map[string]struct{}{
		CapabilityBedCandidatesRead:     {},
		CapabilityNurseAvailabilityRead: {},
		CapabilityNursingTaskLoadRead:   {},
		CapabilityWorkloadAggregateRead: {},
	}
	data := make(map[string]json.RawMessage, len(task.Plan.Steps))
	evidence := make([]EvidenceRef, 0)
	steps := make([]TaskStep, 0, len(task.Plan.Steps))
	for _, step := range task.Plan.Steps {
		if _, ok := allowed[step.CapabilityID]; !ok {
			return s.failTask(ctx, task, "NON_READ_CAPABILITY_IN_RUNTIME_BRIEF", nowMS)
		}
		result, _, err := s.invoke(
			ctx, task, step, step.ActionID, nil,
		)
		if err != nil {
			return s.retryOrFailTask(
				ctx, task, "CAPABILITY_UNAVAILABLE", nowMS, true,
			)
		}
		if result.Outcome != CapabilitySucceeded {
			return s.retryOrFailTask(
				ctx, task, "CAPABILITY_FAILED", nowMS, result.Retryable,
			)
		}
		if !result.Authoritative {
			return s.failTask(ctx, task, "NON_AUTHORITATIVE_RESULT", nowMS)
		}
		data[step.ActionID] = json.RawMessage(result.ResultJSON)
		evidence = append(evidence, result.Evidence...)
		steps = append(steps, TaskStep{
			ActionID: step.ActionID, CapabilityID: step.CapabilityID,
			State: "COMPLETED", ResultJSON: result.ResultJSON,
		})
	}
	rawData, err := json.Marshal(data)
	if err != nil {
		return s.failTask(ctx, task, "RESULT_ENCODING_FAILED", nowMS)
	}
	generated, err := s.generator.Generate(ctx, GenerationInput{
		TaskID: task.TaskID, Goal: task.Goal,
		DataJSON: string(rawData), Evidence: evidence, Draft: false,
	})
	if err != nil {
		return s.failTask(ctx, task, "GENERATION_FAILED", nowMS)
	}
	if !citationsAreGrounded(generated.Citations, evidence) {
		return s.failTask(ctx, task, "UNGROUNDED_CITATION", nowMS)
	}
	task.Result = Result{
		Output: generated.Content, Citations: generated.Citations,
		Provider: generated.Provider, Model: generated.Model,
		PromptVersion: generated.PromptVersion,
	}
	task.ResultStatus = "AUTHORITATIVE_READ_ONLY"
	task.State = TaskStateCompleted
	task.Steps = steps
	task.LeaseOwner = ""
	task.LeaseUntilMS = 0
	task.UpdatedAtMS = nowMS
	if _, err := s.store.SaveTask(ctx, task, task.Version); err != nil {
		return err
	}
	obs.AddMedicalRecordAgentTask(task.Kind, task.State)
	_ = s.store.AppendAudit(ctx, AuditEvent{
		EntityType: "task", EntityID: task.TaskID, Action: "TASK_COMPLETED",
		ActorID: task.Actor.ID, DelegationID: task.DelegationID,
		PayloadJSON: mustJSON(map[string]any{
			"plan_hash": task.PlanHash, "result_status": task.ResultStatus,
			"citations": len(task.Result.Citations), "read_only": true,
		}), CreatedAtMS: nowMS,
	})
	return nil
}

func (s *Service) runSingleAuthorizedCapability(
	ctx context.Context, task *Task, nowMS int64,
) error {
	if task.Plan == nil || len(task.Plan.Steps) != 1 {
		return s.failTask(ctx, task, "INVALID_PLAN", nowMS)
	}
	if task.Plan.RiskLevel != RiskL0 && task.Plan.RiskLevel != RiskL1 {
		return s.failTask(ctx, task, "RISK_REVIEW_PATH_REQUIRED", nowMS)
	}
	step := task.Plan.Steps[0]
	result, _, err := s.invoke(ctx, task, step, step.ActionID, nil)
	if err != nil {
		return s.retryOrFailTask(
			ctx, task, "CAPABILITY_UNAVAILABLE", nowMS, true,
		)
	}
	if result.Outcome != CapabilitySucceeded {
		return s.retryOrFailTask(
			ctx, task, "CAPABILITY_FAILED", nowMS, result.Retryable,
		)
	}
	if !result.Authoritative {
		return s.failTask(ctx, task, "NON_AUTHORITATIVE_RESULT", nowMS)
	}
	task.Result = Result{
		Output: result.ResultJSON, Citations: result.Evidence,
		Draft:    task.Kind == TaskKindDoctorDraftSave,
		Provider: "medicalrecordagent", Model: "authorized-capability",
		PromptVersion: "capability." + step.CapabilityID,
	}
	task.ResultStatus = "AUTHORITATIVE_READBACK"
	task.State = TaskStateCompleted
	task.Steps = []TaskStep{{
		ActionID: step.ActionID, CapabilityID: step.CapabilityID,
		State: "COMPLETED", ResultJSON: result.ResultJSON,
	}}
	task.LeaseOwner = ""
	task.LeaseUntilMS = 0
	task.UpdatedAtMS = nowMS
	if _, err := s.store.SaveTask(ctx, task, task.Version); err != nil {
		return err
	}
	obs.AddMedicalRecordAgentTask(task.Kind, task.State)
	_ = s.store.AppendAudit(ctx, AuditEvent{
		EntityType: "task", EntityID: task.TaskID, Action: "TASK_COMPLETED",
		ActorID: task.Actor.ID, DelegationID: task.DelegationID,
		PayloadJSON: mustJSON(map[string]any{
			"capability_id":      step.CapabilityID,
			"capability_version": step.CapabilityVer,
			"draft":              task.Result.Draft, "evidence": len(result.Evidence),
		}), CreatedAtMS: nowMS,
	})
	return nil
}

func (s *Service) invoke(
	ctx context.Context, task *Task, step PlanStep, actionID string,
	authorization *ContinuousAuthorization,
) (CapabilityResult, agentcapability.Grant, error) {
	nowMS := s.now().UnixMilli()
	signed := agentcapability.Grant{
		GrantID:          s.newID("GRANT_"),
		TaskID:           task.TaskID,
		DelegationID:     task.DelegationID,
		AuthorizationID:  task.AuthorizationID,
		AuthorizationVer: task.AuthorizationVersion,
		CapabilityID:     step.CapabilityID,
		CapabilityVer:    step.CapabilityVer,
		ActorID:          task.Actor.ID,
		ActorRole:        task.Actor.Role,
		HospitalID:       task.Actor.HospitalID,
		DepartmentID:     task.Actor.DepartmentID,
		WardID:           task.Actor.WardID,
		NurseStationID:   task.Actor.NurseStationID,
		AssignedStaffID:  task.Actor.AssignedStaffID,
		ResponsibleDept:  task.Actor.ResponsibleDepartment,
		ObjectType:       step.ObjectType,
		ObjectID:         step.ObjectID,
		ExpectedVersion:  step.ExpectedVersion,
		PlanHash:         task.PlanHash,
		IdempotencyKey:   task.TaskID + ":" + actionID,
		IssuedAtMS:       nowMS,
		ExpiresAtMS:      nowMS + 5_000,
	}
	if authorization != nil {
		signed.AuthorizationVer = authorization.Version
		signed.HospitalID = authorization.HospitalID
		signed.DepartmentID = authorization.DepartmentID
		signed.WardID = authorization.WardID
		signed.NurseStationID = task.Actor.NurseStationID
		if signed.NurseStationID == "" {
			signed.NurseStationID = authorization.NurseStationID
		}
		if !authorizationAllowsStation(
			authorization, signed.NurseStationID,
		) {
			return CapabilityResult{}, agentcapability.Grant{}, ErrForbidden
		}
		signed.AssignedStaffID = authorization.AssignedStaffID
		signed.ResponsibleDept = authorization.ResponsibleDepartment
	}
	if task.Plan != nil && task.Plan.Governance != nil {
		binding := task.Plan.Governance
		signed.GovernanceID = binding.GovernanceID
		signed.GovernanceVer = binding.Version
		signed.CampusID = binding.CampusID
		signed.ShiftID = binding.ShiftID
		signed.ModelName = binding.ModelName
		signed.PromptVersion = binding.PromptVersion
		signed.CatalogVersion = binding.CatalogVersion
		signed.PolicyVersion = binding.PolicyVersion
	}
	grant, err := agentcapability.SignGrant(signed, s.secret)
	if err != nil {
		return CapabilityResult{}, agentcapability.Grant{}, err
	}
	result, err := s.core.Invoke(ctx, Invocation{
		Grant: grant, CapabilityID: step.CapabilityID,
		CapabilityVer: step.CapabilityVer, Input: step.Input,
	})
	return result, grant, err
}

func (s *Service) failTask(
	ctx context.Context, task *Task, code string, nowMS int64,
) error {
	task.State = TaskStateFailed
	task.ErrorCode = code
	task.LeaseOwner = ""
	task.LeaseUntilMS = 0
	task.UpdatedAtMS = nowMS
	saved, err := s.store.SaveTask(ctx, task, task.Version)
	if err != nil {
		return err
	}
	_ = s.store.AppendDeadLetter(ctx, DeadLetter{
		TaskID: saved.TaskID, ErrorCode: code,
		PayloadJSON: mustJSON(map[string]any{
			"kind": saved.Kind, "plan_hash": saved.PlanHash,
			"retry_count": saved.RetryCount,
		}),
		CreatedAtMS: nowMS,
	})
	obs.AddMedicalRecordAgentTask(saved.Kind, saved.State)
	obs.AddMedicalRecordAgentDeadLetter(code)
	return nil
}

func (s *Service) retryOrFailTask(
	ctx context.Context, task *Task, code string, nowMS int64, retryable bool,
) error {
	task.RetryCount++
	if retryable && task.RetryCount < s.maxTaskRetries {
		task.State = TaskStateCreated
		task.ErrorCode = code
		task.LeaseOwner = ""
		task.LeaseUntilMS = 0
		task.UpdatedAtMS = nowMS
		_, err := s.store.SaveTask(ctx, task, task.Version)
		if err == nil {
			obs.AddMedicalRecordAgentTask(task.Kind, "RETRY_SCHEDULED")
			obs.AddMedicalRecordAgentOperation("retry", "SCHEDULED")
		}
		return err
	}
	return s.failTask(ctx, task, code, nowMS)
}

func citationsAreGrounded(
	citations []EvidenceRef, evidence []EvidenceRef,
) bool {
	allowed := make(map[string]struct{}, len(evidence))
	for _, ref := range evidence {
		allowed[citationKey(ref)] = struct{}{}
	}
	for _, ref := range citations {
		if _, ok := allowed[citationKey(ref)]; !ok {
			return false
		}
	}
	return true
}

func citationKey(ref EvidenceRef) string {
	return fmt.Sprintf("%s\x00%s\x00%d\x00%s", ref.Type, ref.ID, ref.Version, ref.Field)
}

func planHash(plan *Plan) (string, error) {
	raw, err := json.Marshal(plan)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

func mustJSON(value any) string {
	raw, _ := json.Marshal(value)
	return string(raw)
}

func modelTokenCost(
	inputTokens, outputTokens, inputPerMTok, outputPerMTok int64,
) int64 {
	inputCost, ok := scaledTokenCost(inputTokens, inputPerMTok)
	if !ok {
		return 1<<63 - 1
	}
	outputCost, ok := scaledTokenCost(outputTokens, outputPerMTok)
	if !ok || outputCost > (1<<63-1)-inputCost {
		return 1<<63 - 1
	}
	return inputCost + outputCost
}

func scaledTokenCost(tokens, microsPerMillion int64) (int64, bool) {
	if tokens <= 0 || microsPerMillion <= 0 {
		return 0, true
	}
	if tokens > (1<<63-1)/microsPerMillion {
		return 0, false
	}
	return tokens * microsPerMillion / 1_000_000, true
}
