package biz

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/neu-software-practice/unmanned-hospital/pkg/agentcapability"
	"github.com/neu-software-practice/unmanned-hospital/pkg/obs"
)

func (s *Service) CreateAuthorization(
	ctx context.Context, input CreateAuthorizationInput,
) (*ContinuousAuthorization, error) {
	if s.store == nil || input.Actor.Role != "ADMIN" ||
		(input.FunctionKind != FunctionNursingDispatch &&
			input.FunctionKind != FunctionNursingCoordination &&
			input.FunctionKind != FunctionBedCoordination &&
			input.FunctionKind != FunctionHighRiskClinical) ||
		input.Actor.ID == "" || input.HospitalID == "" || input.DepartmentID == "" ||
		input.WardID == "" || input.NurseStationID == "" || input.AssignedStaffID == "" ||
		input.ResponsibleDepartment == "" || input.MaxActionsPerBatch <= 0 ||
		strings.TrimSpace(input.RequestID) == "" ||
		(input.ValidUntilMS > 0 && input.ValidUntilMS <= input.ValidFromMS) {
		return nil, ErrForbidden
	}
	active, err := s.authorityIsActive(
		ctx, input.Actor.ID, input.HospitalID, input.DepartmentID,
		input.ResponsibleDepartment, "CONTINUOUS_AUTHORIZATION_CREATE",
	)
	if err != nil {
		return nil, err
	}
	if !active {
		return nil, ErrForbidden
	}
	stationScope, ok := normalizeAuthorizationStationScope(
		input.NurseStationID, input.AllowedNurseStationIDs,
	)
	if !ok {
		return nil, ErrForbidden
	}
	nowMS := s.now().UnixMilli()
	auth := &ContinuousAuthorization{
		AuthorizationID:        s.newID("AUTH_"),
		FunctionKind:           input.FunctionKind,
		State:                  AuthorizationDraft,
		HospitalID:             input.HospitalID,
		DepartmentID:           input.DepartmentID,
		WardID:                 input.WardID,
		NurseStationID:         input.NurseStationID,
		AllowedNurseStationIDs: stationScope,
		AssignedStaffID:        input.AssignedStaffID,
		ResponsibleDepartment:  input.ResponsibleDepartment,
		ResponsibleActorID:     input.Actor.ID,
		CreatedBy:              input.Actor.ID,
		MaxActionsPerBatch:     input.MaxActionsPerBatch,
		ValidFromMS:            input.ValidFromMS,
		ValidUntilMS:           input.ValidUntilMS,
		RequestID:              strings.TrimSpace(input.RequestID),
		CreatedAtMS:            nowMS,
		UpdatedAtMS:            nowMS,
		Version:                1,
	}
	created, err := s.store.CreateAuthorization(ctx, auth)
	if err != nil {
		return nil, err
	}
	_ = s.store.AppendAudit(ctx, AuditEvent{
		EntityType: "continuous_authorization", EntityID: created.AuthorizationID,
		Action: "AUTHORIZATION_CREATED", ActorID: input.Actor.ID,
		AuthorizationID: created.AuthorizationID,
		PayloadJSON: mustJSON(map[string]any{
			"function_kind": created.FunctionKind, "ward_id": created.WardID,
			"max_actions_per_batch":     created.MaxActionsPerBatch,
			"allowed_nurse_station_ids": created.AllowedNurseStationIDs,
		}),
		CreatedAtMS: nowMS,
	})
	return created, nil
}

func normalizeAuthorizationStationScope(
	primary string, allowed []string,
) ([]string, bool) {
	primary = strings.TrimSpace(primary)
	if primary == "" {
		return nil, false
	}
	out := make([]string, 0, len(allowed)+1)
	seen := map[string]struct{}{}
	for _, station := range append([]string{primary}, allowed...) {
		station = strings.TrimSpace(station)
		if station == "" || len(station) > 64 {
			return nil, false
		}
		if _, exists := seen[station]; exists {
			continue
		}
		seen[station] = struct{}{}
		out = append(out, station)
	}
	if len(out) > 20 {
		return nil, false
	}
	primaryIncluded := false
	for _, station := range out {
		if station == primary {
			primaryIncluded = true
			break
		}
	}
	return out, primaryIncluded
}

func (s *Service) SetAuthorizationState(
	ctx context.Context, input SetAuthorizationStateInput,
) (*ContinuousAuthorization, error) {
	if s.store == nil || input.Actor.Role != "ADMIN" ||
		input.AuthorizationID == "" || input.ExpectedVersion <= 0 ||
		strings.TrimSpace(input.Reason) == "" ||
		strings.TrimSpace(input.RequestID) == "" {
		return nil, ErrForbidden
	}
	auth, err := s.store.GetAuthorization(ctx, input.AuthorizationID)
	if err != nil {
		return nil, err
	}
	active, err := s.authorityIsActive(
		ctx, input.Actor.ID, auth.HospitalID, auth.DepartmentID,
		auth.ResponsibleDepartment, "CONTINUOUS_AUTHORIZATION_"+input.Action,
	)
	if err != nil {
		return nil, err
	}
	if !active {
		return nil, ErrForbidden
	}
	next, ok := authorizationTransition(auth.State, input.Action)
	if !ok {
		return nil, ErrForbidden
	}
	nowMS := s.now().UnixMilli()
	previous := auth.State
	auth.State = next
	auth.UpdatedAtMS = nowMS
	saved, err := s.store.SaveAuthorization(ctx, auth, input.ExpectedVersion)
	if err != nil {
		return nil, err
	}
	if next == AuthorizationStopped || next == AuthorizationRevoked ||
		next == AuthorizationFailed {
		if err := s.cancelUnstartedAuthorizationTasks(ctx, saved, input.Actor.ID, nowMS); err != nil {
			return nil, err
		}
	}
	_ = s.store.AppendAudit(ctx, AuditEvent{
		EntityType: "continuous_authorization", EntityID: saved.AuthorizationID,
		Action: "AUTHORIZATION_" + input.Action, ActorID: input.Actor.ID,
		AuthorizationID: saved.AuthorizationID,
		PayloadJSON: mustJSON(map[string]any{
			"from": previous, "to": next,
			"reason": strings.TrimSpace(input.Reason), "request_id": input.RequestID,
		}),
		CreatedAtMS: nowMS,
	})
	return saved, nil
}

func (s *Service) authorityIsActive(
	ctx context.Context, actorID, hospitalID, departmentID,
	responsibleDepartment, action string,
) (bool, error) {
	if s.scopedAuthority != nil {
		decision, err := s.scopedAuthority.CheckAuthority(ctx, AuthorityRequest{
			ActorID: actorID, HospitalID: hospitalID, DepartmentID: departmentID,
			ResponsibleDepartment: responsibleDepartment, Action: action,
			AtMS: s.now().UnixMilli(),
		})
		if err != nil {
			obs.AddMedicalRecordAgentOperation("authority", "UNAVAILABLE")
			return false, err
		}
		if !decision.Active {
			obs.AddMedicalRecordAgentOperation("authority", "INACTIVE")
			return false, nil
		}
		if strings.TrimSpace(decision.AuthorityVersion) == "" ||
			decision.CheckedAtMS <= 0 {
			return false, ErrCapabilityUnavailable
		}
		return true, nil
	}
	if s.authority == nil {
		return true, nil
	}
	return s.authority.IsActive(ctx, actorID, responsibleDepartment)
}

func authorizationTransition(current, action string) (string, bool) {
	switch action {
	case "ACTIVATE":
		return AuthorizationActive, current == AuthorizationDraft || current == AuthorizationPaused
	case "PAUSE":
		return AuthorizationPaused, current == AuthorizationActive
	case "STOP":
		return AuthorizationStopped, current != AuthorizationStopped && current != AuthorizationRevoked
	case "REVOKE":
		return AuthorizationRevoked, current != AuthorizationRevoked
	default:
		return "", false
	}
}

func (s *Service) cancelUnstartedAuthorizationTasks(
	ctx context.Context, auth *ContinuousAuthorization, actorID string, nowMS int64,
) error {
	tasks, err := s.store.ListTasks(ctx, TaskFilter{})
	if err != nil {
		return err
	}
	for _, task := range tasks {
		if task.AuthorizationID != auth.AuthorizationID ||
			(task.State != TaskStateCreated && task.State != TaskStateWaitingReview &&
				task.State != TaskStateWaitingHuman) {
			continue
		}
		task.State = TaskStateCancelled
		task.ErrorCode = "AUTHORIZATION_" + auth.State
		task.StopRequested = true
		task.UpdatedAtMS = nowMS
		if _, err := s.store.SaveTask(ctx, task, task.Version); err != nil {
			return err
		}
		_ = s.store.AppendAudit(ctx, AuditEvent{
			EntityType: "task", EntityID: task.TaskID, Action: "TASK_CANCELLED_BY_AUTHORIZATION",
			ActorID: actorID, AuthorizationID: auth.AuthorizationID,
			PayloadJSON: mustJSON(map[string]any{"state": auth.State}),
			CreatedAtMS: nowMS,
		})
	}
	return nil
}

func (s *Service) GetAuthorization(
	ctx context.Context, actor Actor, id string,
) (*ContinuousAuthorization, error) {
	if actor.Role != "ADMIN" {
		return nil, ErrForbidden
	}
	return s.store.GetAuthorization(ctx, id)
}

func (s *Service) ListAuthorizations(
	ctx context.Context, actor Actor, filter AuthorizationFilter,
) ([]*ContinuousAuthorization, error) {
	if actor.Role != "ADMIN" {
		return nil, ErrForbidden
	}
	return s.store.ListAuthorizations(ctx, filter)
}

type eligibleOrder struct {
	RecordID       string `json:"record_id"`
	Version        int64  `json:"version"`
	EncounterNo    string `json:"encounter_no"`
	PatientID      string `json:"patient_id"`
	WardID         string `json:"ward_id"`
	NurseStationID string `json:"nurse_station_id"`
	Title          string `json:"title"`
	Requirements   string `json:"requirements"`
	Priority       string `json:"priority"`
}

func (s *Service) scheduleAuthorization(
	ctx context.Context, auth *ContinuousAuthorization, nowMS int64,
	respectCompensationInterval bool,
) (bool, error) {
	if auth.State != AuthorizationActive || auth.ValidFromMS > nowMS ||
		(auth.ValidUntilMS > 0 && auth.ValidUntilMS <= nowMS) ||
		(respectCompensationInterval && nowMS-auth.LastRunAtMS < 5_000) {
		return false, nil
	}
	paused, err := s.pauseIfResponsibleInactive(ctx, auth, nowMS)
	if err != nil {
		return false, err
	}
	if paused {
		return false, nil
	}
	listDefinition, err := s.resolveCatalogCapability(
		ctx, CapabilityCareOrderList, "AGENT",
	)
	if err != nil {
		return false, err
	}
	grant, err := agentcapability.SignGrant(agentcapability.Grant{
		GrantID:          s.newID("GRANT_"),
		TaskID:           "SCHEDULER:" + auth.AuthorizationID,
		DelegationID:     "AUTHORIZATION:" + auth.AuthorizationID,
		AuthorizationID:  auth.AuthorizationID,
		AuthorizationVer: auth.Version,
		CapabilityID:     CapabilityCareOrderList,
		CapabilityVer:    listDefinition.Version,
		ActorID:          "AGENT:" + auth.AuthorizationID,
		ActorRole:        "AGENT",
		HospitalID:       auth.HospitalID,
		DepartmentID:     auth.DepartmentID,
		WardID:           auth.WardID,
		NurseStationID:   auth.NurseStationID,
		AssignedStaffID:  auth.AssignedStaffID,
		ResponsibleDept:  auth.ResponsibleDepartment,
		ObjectType:       "ward",
		ObjectID:         auth.WardID,
		ExpectedVersion:  auth.Version,
		PlanHash:         "scheduler-" + auth.AuthorizationID,
		IdempotencyKey:   "schedule:" + auth.AuthorizationID + ":" + intString(nowMS),
		IssuedAtMS:       nowMS,
		ExpiresAtMS:      nowMS + 5_000,
	}, s.secret)
	if err != nil {
		return false, err
	}
	result, err := s.core.Invoke(ctx, Invocation{
		Grant: grant, CapabilityID: CapabilityCareOrderList,
		CapabilityVer: listDefinition.Version,
		Input: map[string]any{
			"hospital_id": auth.HospitalID, "department_id": auth.DepartmentID,
			"ward_id": auth.WardID, "nurse_station_id": auth.NurseStationID,
			"assigned_staff_id": auth.AssignedStaffID, "limit": 100,
		},
	})
	if err != nil {
		return false, err
	}
	if result.Outcome != CapabilitySucceeded || !result.Authoritative {
		return false, ErrCapabilityUnavailable
	}
	var payload struct {
		Orders []eligibleOrder `json:"orders"`
	}
	if err := json.Unmarshal([]byte(result.ResultJSON), &payload); err != nil {
		return false, err
	}
	auth.LastRunAtMS = nowMS
	auth.UpdatedAtMS = nowMS
	if _, err := s.store.SaveAuthorization(ctx, auth, auth.Version); err != nil {
		return false, err
	}
	if len(payload.Orders) == 0 {
		return false, nil
	}
	createDefinition, err := s.resolveCatalogCapability(
		ctx, CapabilityCareTaskCreate, "AGENT",
	)
	if err != nil {
		return false, err
	}
	task, err := s.buildCareBatchTask(
		auth, payload.Orders, createDefinition.Version,
		createDefinition.RiskLevel, nowMS,
	)
	if err != nil {
		return false, err
	}
	_, err = s.store.CreateTask(ctx, task, &Delegation{
		DelegationID: task.DelegationID, TaskID: task.TaskID, Actor: task.Actor,
		Capabilities: []string{CapabilityCareTaskCreate},
		ScopeJSON:    mustJSON(map[string]any{"authorization_id": auth.AuthorizationID}),
		ExpiresAtMS:  auth.ValidUntilMS, CreatedAtMS: nowMS,
	})
	if err != nil {
		return false, err
	}
	return true, nil
}

func (s *Service) pauseIfResponsibleInactive(
	ctx context.Context, auth *ContinuousAuthorization, nowMS int64,
) (bool, error) {
	if s.authority == nil && s.scopedAuthority == nil {
		return false, nil
	}
	active, err := s.authorityIsActive(
		ctx, auth.ResponsibleActorID, auth.HospitalID, auth.DepartmentID,
		auth.ResponsibleDepartment, "CONTINUOUS_AUTHORIZATION_ACTION",
	)
	if err != nil {
		return false, err
	}
	if active || auth.State != AuthorizationActive {
		return false, nil
	}
	auth.State = AuthorizationPaused
	auth.UpdatedAtMS = nowMS
	if _, err := s.store.SaveAuthorization(ctx, auth, auth.Version); err != nil {
		return false, err
	}
	_ = s.store.AppendAudit(ctx, AuditEvent{
		EntityType: "continuous_authorization", EntityID: auth.AuthorizationID,
		Action:  "AUTHORIZATION_AUTO_PAUSED_RESPONSIBLE_INACTIVE",
		ActorID: "SYSTEM", AuthorizationID: auth.AuthorizationID,
		PayloadJSON: mustJSON(map[string]any{
			"responsible_actor_id":   auth.ResponsibleActorID,
			"responsible_department": auth.ResponsibleDepartment,
		}),
		CreatedAtMS: nowMS,
	})
	return true, nil
}

func (s *Service) buildCareBatchTask(
	auth *ContinuousAuthorization, orders []eligibleOrder,
	capabilityVersion int32, catalogRisk string, nowMS int64,
) (*Task, error) {
	parts := make([]string, 0, len(orders)+1)
	parts = append(parts, auth.AuthorizationID)
	steps := make([]PlanStep, 0, len(orders))
	for i, order := range orders {
		parts = append(parts, order.RecordID+":"+intString(order.Version))
		steps = append(steps, PlanStep{
			ActionID:      "create-" + intString(int64(i+1)),
			CapabilityID:  CapabilityCareTaskCreate,
			CapabilityVer: capabilityVersion,
			Input: map[string]any{
				"order_record_id":   order.RecordID,
				"order_version":     order.Version,
				"assigned_staff_id": auth.AssignedStaffID,
				"authorization_id":  auth.AuthorizationID,
				"ward_id":           auth.WardID,
				"nurse_station_id":  auth.NurseStationID,
			},
			ObjectType:      "inpatient_order",
			ObjectID:        order.RecordID,
			ExpectedVersion: order.Version,
		})
	}
	key := digestStrings(parts...)
	risk := RiskL1
	if len(orders) > auth.MaxActionsPerBatch {
		risk = RiskL2
	} else if catalogRisk != "" && catalogRisk != RiskL1+"/"+RiskL2 {
		risk = catalogRisk
	}
	plan := &Plan{Version: 1, RiskLevel: risk, Steps: steps}
	hash, err := planHash(plan)
	if err != nil {
		return nil, err
	}
	return &Task{
		TaskID: "ATASK_BATCH_" + key[:32],
		Kind:   TaskKindCareDispatch,
		State:  TaskStateCreated,
		Goal:   "根据有效普通住院医嘱创建并分派普通护理任务",
		Actor: Actor{
			ID: "AGENT:" + auth.AuthorizationID, Role: "AGENT",
			HospitalID: auth.HospitalID, DepartmentID: auth.DepartmentID,
			WardID: auth.WardID, NurseStationID: auth.NurseStationID,
			AssignedStaffID:       auth.AssignedStaffID,
			ResponsibleDepartment: auth.ResponsibleDepartment,
		},
		PatientID:            "",
		AuthorizationID:      auth.AuthorizationID,
		AuthorizationVersion: auth.Version,
		DelegationID:         "AUTHORIZATION:" + auth.AuthorizationID,
		Plan:                 plan,
		PlanHash:             hash,
		IdempotencyKey:       "batch:" + key,
		CreatedAtMS:          nowMS,
		UpdatedAtMS:          nowMS,
		Version:              1,
	}, nil
}

func intString(value int64) string {
	return strconvInt(value)
}
