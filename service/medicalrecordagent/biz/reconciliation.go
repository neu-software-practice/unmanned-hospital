package biz

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"

	"github.com/neu-software-practice/unmanned-hospital/pkg/agentcapability"
	"github.com/neu-software-practice/unmanned-hospital/pkg/obs"
)

type nursingTaskFact struct {
	TaskID          string `json:"task_id"`
	Version         int64  `json:"version"`
	WardID          string `json:"ward_id"`
	NurseStationID  string `json:"nurse_station_id"`
	AssignedStaffID string `json:"assigned_staff_id"`
}

func (s *Service) RunReconciliationOnce(
	ctx context.Context, limit int,
) (bool, error) {
	if s.store == nil || s.core == nil || s.catalog == nil {
		return false, nil
	}
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	tasks, err := s.store.ListTasks(
		ctx, TaskFilter{State: TaskStateCompleted, Limit: limit},
	)
	if err != nil {
		return false, err
	}
	worked := false
	for _, task := range tasks {
		if task == nil || task.Kind != TaskKindCareDispatch ||
			task.AuthorizationID == "" {
			continue
		}
		for _, step := range task.Steps {
			if step.CapabilityID != CapabilityCareTaskCreate ||
				step.State != "COMPLETED" {
				continue
			}
			actionWorked, reconcileErr := s.reconcileCareTaskAction(
				ctx, task, step,
			)
			if reconcileErr != nil {
				return worked, reconcileErr
			}
			worked = worked || actionWorked
		}
	}
	return worked, nil
}

func (s *Service) reconcileCareTaskAction(
	ctx context.Context, task *Task, step TaskStep,
) (bool, error) {
	expected, ok := nursingTaskFactFromJSON(step.ResultJSON)
	if !ok {
		return false, nil
	}
	requestID := "RECON:" + task.TaskID + ":" + step.ActionID
	nowMS := s.now().UnixMilli()
	record := &AgentReconciliation{
		ReconciliationID: requestID,
		TaskID:           task.TaskID, ActionID: step.ActionID,
		CapabilityID:     step.CapabilityID,
		ExpectedFactHash: nursingTaskFactHash(expected),
		State:            ReconciliationRunning, StartedAtMS: nowMS, RequestID: requestID,
	}
	claimed, err := s.store.ClaimAgentReconciliation(ctx, record)
	if err != nil || !claimed {
		return false, err
	}
	authorization, err := s.store.GetAuthorization(
		ctx, task.AuthorizationID,
	)
	if err != nil {
		return false, err
	}
	definition, err := s.resolveCatalogCapability(
		ctx, CapabilityNursingTaskGet, "AGENT",
	)
	if err != nil {
		return false, err
	}
	readStep := PlanStep{
		ActionID:      "reconcile-" + step.ActionID,
		CapabilityID:  CapabilityNursingTaskGet,
		CapabilityVer: definition.Version,
		Input: map[string]any{
			"task_id": expected.TaskID, "ward_id": authorization.WardID,
			"nurse_station_id": authorization.NurseStationID,
		},
		ObjectType: "nursing_task", ObjectID: expected.TaskID,
		ExpectedVersion: 0,
	}
	result, grant, invokeErr := s.invoke(
		ctx, task, readStep, readStep.ActionID, authorization,
	)
	if invokeErr != nil {
		return false, invokeErr
	}
	if result.Outcome != CapabilitySucceeded || !result.Authoritative {
		if result.Retryable {
			return false, ErrCapabilityUnavailable
		}
		observed := []byte("")
		return s.completeReconciliation(
			ctx, task, authorization, record, observed, result, nil,
			"CAPABILITY_UNAVAILABLE",
		)
	}
	observed, ok := nursingTaskFactFromJSON(result.ResultJSON)
	if !ok {
		return s.completeReconciliation(
			ctx, task, authorization, record, []byte(result.ResultJSON),
			result, nil, "FACT_UNREADABLE",
		)
	}
	hash := nursingTaskFactHash(observed)
	if hash != record.ExpectedFactHash {
		return s.completeReconciliation(
			ctx, task, authorization, record, []byte(result.ResultJSON),
			result, &grant, "AUTHORITATIVE_FACT_CHANGED",
		)
	}
	evidence := mustJSON(map[string]any{
		"task_id": expected.TaskID, "expected_version": expected.Version,
		"observed_version": observed.Version,
		"status":           result.Outcome,
	})
	if err := s.store.CompleteAgentReconciliation(
		ctx, requestID, reconciliationStateForFact(task),
		hash, "", evidence, s.now().UnixMilli(),
	); err != nil {
		return false, err
	}
	obs.AddMedicalRecordAgentOperation("reconciliation", "MATCHED")
	return true, nil
}

func (s *Service) completeReconciliation(
	ctx context.Context, task *Task, authorization *ContinuousAuthorization,
	record *AgentReconciliation, observedRaw []byte, result CapabilityResult,
	_ *agentcapability.Grant, driftCode string,
) (bool, error) {
	nowMS := s.now().UnixMilli()
	observedHash := nursingTaskFactHash(nursingTaskFact{
		TaskID:  result.ObjectID,
		Version: result.ObjectVersion,
	})
	if len(observedRaw) > 0 {
		if observed, ok := nursingTaskFactFromJSON(string(observedRaw)); ok {
			observedHash = nursingTaskFactHash(observed)
		}
	}
	evidence := mustJSON(map[string]any{
		"task_id": record.TaskID, "action_id": record.ActionID,
		"capability_id":      record.CapabilityID,
		"expected_fact_hash": record.ExpectedFactHash,
		"observed_fact_hash": observedHash,
		"drift_code":         driftCode,
	})
	if err := s.store.CompleteAgentReconciliation(
		ctx, record.RequestID, ReconciliationDrift, observedHash,
		driftCode, evidence, nowMS,
	); err != nil {
		return false, err
	}
	obs.AddMedicalRecordAgentOperation("reconciliation", "DRIFT")
	s.recordPilotMetric(ctx, task, "reconciliation_drift")
	task.State = TaskStateWaitingHuman
	task.ErrorCode = "AGENT_FACT_RECONCILIATION_DRIFT"
	task.LeaseOwner = ""
	task.LeaseUntilMS = 0
	task.UpdatedAtMS = nowMS
	if _, err := s.store.SaveTask(ctx, task, task.Version); err != nil {
		return false, err
	}
	if authorization != nil && authorization.State == AuthorizationActive {
		authorization.State = AuthorizationPaused
		authorization.UpdatedAtMS = nowMS
		if _, err := s.store.SaveAuthorization(
			ctx, authorization, authorization.Version,
		); err != nil {
			return false, err
		}
	}
	_ = s.store.AppendAudit(ctx, AuditEvent{
		EntityType: "task", EntityID: task.TaskID,
		Action:          "AGENT_FACT_RECONCILIATION_DRIFT",
		ActorID:         "SYSTEM_RECONCILIATION",
		AuthorizationID: task.AuthorizationID,
		PayloadJSON:     evidence, CreatedAtMS: nowMS,
	})
	return true, nil
}

func reconciliationStateForFact(_ *Task) string {
	return ReconciliationMatched
}

func nursingTaskFactFromJSON(raw string) (nursingTaskFact, bool) {
	if strings.TrimSpace(raw) == "" {
		return nursingTaskFact{}, false
	}
	var envelope struct {
		Task *nursingTaskFact `json:"task"`
	}
	if err := json.Unmarshal([]byte(raw), &envelope); err == nil &&
		envelope.Task != nil && envelope.Task.TaskID != "" {
		return *envelope.Task, true
	}
	var direct nursingTaskFact
	if err := json.Unmarshal([]byte(raw), &direct); err == nil &&
		direct.TaskID != "" {
		return direct, true
	}
	return nursingTaskFact{}, false
}

func nursingTaskFactHash(fact nursingTaskFact) string {
	raw, _ := json.Marshal(fact)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}
