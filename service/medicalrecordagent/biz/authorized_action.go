package biz

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/neu-software-practice/unmanned-hospital/pkg/obs"
)

func (s *Service) CreateAuthorizedAction(
	ctx context.Context, input AuthorizedActionInput,
) (*Task, error) {
	if s.store == nil || s.core == nil || s.catalog == nil ||
		input.Actor.Role != "ADMIN" ||
		!validAgentText(input.AuthorizationID, 64) ||
		input.ExpectedAuthorizationVersion <= 0 ||
		!validAgentText(input.CapabilityID, 128) ||
		!validAgentText(input.TargetType, 64) ||
		!validAgentText(input.TargetID, 128) ||
		input.ExpectedVersion <= 0 ||
		!validAgentText(input.IdempotencyKey, 128) ||
		!validAgentText(input.RequestID, 128) ||
		strings.TrimSpace(input.Goal) == "" ||
		!json.Valid([]byte(input.InputJSON)) {
		return nil, ErrForbidden
	}
	var actionInput map[string]any
	if err := json.Unmarshal([]byte(input.InputJSON), &actionInput); err != nil {
		return nil, ErrForbidden
	}
	wardID, _ := actionInput["ward_id"].(string)
	nurseStationID, _ := actionInput["nurse_station_id"].(string)
	if !validAgentText(wardID, 64) || !validAgentText(nurseStationID, 64) {
		return nil, ErrForbidden
	}
	authorization, err := s.store.GetAuthorization(
		ctx, input.AuthorizationID,
	)
	if err != nil {
		return nil, err
	}
	if authorization.Version != input.ExpectedAuthorizationVersion ||
		authorization.State != AuthorizationActive ||
		(input.Actor.HospitalID != "" &&
			authorization.HospitalID != input.Actor.HospitalID) ||
		authorization.WardID != wardID ||
		!authorizationAllowsStation(authorization, nurseStationID) {
		return nil, ErrForbidden
	}
	if !capabilityFitsFunction(
		authorization.FunctionKind, input.CapabilityID,
	) {
		return nil, ErrForbidden
	}
	if !authorizedActionTargetMatches(
		input.CapabilityID, input.TargetType, input.TargetID,
		input.ExpectedVersion, actionInput,
	) {
		return nil, ErrForbidden
	}
	nowMS := s.now().UnixMilli()
	if authorization.ValidFromMS > nowMS ||
		(authorization.ValidUntilMS > 0 && authorization.ValidUntilMS <= nowMS) {
		return nil, ErrForbidden
	}
	hasCapacity, capacityErr := s.authorizationHasTaskCapacity(
		ctx, authorization, input.IdempotencyKey,
	)
	if capacityErr != nil {
		return nil, capacityErr
	}
	if !hasCapacity {
		return nil, ErrCapabilityUnavailable
	}
	active, err := s.authorityIsActive(
		ctx, authorization.ResponsibleActorID,
		authorization.HospitalID, authorization.DepartmentID,
		authorization.ResponsibleDepartment,
		"CONTINUOUS_AUTHORIZATION_ACTION_CREATE",
	)
	if err != nil {
		return nil, err
	}
	if !active {
		return nil, ErrForbidden
	}
	definition, governance, err := s.resolveAuthorizedCapability(
		ctx, input, authorization, actionInput,
	)
	if err != nil {
		return nil, err
	}
	risk, ok := authorizedActionRisk(definition, actionInput)
	if !ok {
		return nil, ErrCapabilityUnavailable
	}
	plan := &Plan{
		Version: 1, RiskLevel: risk, Governance: governance,
		Steps: []PlanStep{{
			ActionID: "action-1", CapabilityID: input.CapabilityID,
			CapabilityVer: definition.Version, Input: actionInput,
			ObjectType: input.TargetType, ObjectID: input.TargetID,
			ExpectedVersion: input.ExpectedVersion,
		}},
	}
	hash, err := planHash(plan)
	if err != nil {
		return nil, err
	}
	expiresAt := nowMS + int64((15*time.Minute)/time.Millisecond)
	if authorization.ValidUntilMS > 0 && authorization.ValidUntilMS < expiresAt {
		expiresAt = authorization.ValidUntilMS
	}
	actor := Actor{
		ID: "AGENT:" + authorization.AuthorizationID, Role: "AGENT",
		HospitalID:            authorization.HospitalID,
		DepartmentID:          authorization.DepartmentID,
		WardID:                authorization.WardID,
		NurseStationID:        nurseStationID,
		AssignedStaffID:       authorization.AssignedStaffID,
		ResponsibleDepartment: authorization.ResponsibleDepartment,
	}
	task := &Task{
		TaskID: s.newID("TASK_"), Kind: TaskKindAuthorizedAction,
		State: TaskStateCreated, Goal: strings.TrimSpace(input.Goal),
		Actor: actor, DelegationID: s.newID("DELEG_"),
		AuthorizationID:      authorization.AuthorizationID,
		AuthorizationVersion: authorization.Version,
		Plan:                 plan, PlanHash: hash, IdempotencyKey: input.IdempotencyKey,
		CreatedAtMS: nowMS, UpdatedAtMS: nowMS, Version: 1,
	}
	created, err := s.store.CreateTask(ctx, task, &Delegation{
		DelegationID: task.DelegationID, TaskID: task.TaskID, Actor: actor,
		Capabilities: []string{input.CapabilityID},
		ScopeJSON: mustJSON(map[string]any{
			"authorization_id": authorization.AuthorizationID,
			"ward_id":          wardID, "nurse_station_id": nurseStationID,
			"target_type": input.TargetType, "target_id": input.TargetID,
		}),
		ExpiresAtMS: expiresAt, CreatedAtMS: nowMS,
	})
	if err != nil {
		return nil, err
	}
	_ = s.store.AppendAudit(ctx, AuditEvent{
		EntityType: "task", EntityID: created.TaskID,
		Action: "AUTHORIZED_ACTION_CREATED", ActorID: input.Actor.ID,
		DelegationID:    created.DelegationID,
		AuthorizationID: authorization.AuthorizationID,
		PayloadJSON: mustJSON(map[string]any{
			"capability_id":      input.CapabilityID,
			"capability_version": definition.Version,
			"risk_level":         risk, "target_type": input.TargetType,
			"target_id": input.TargetID, "request_id": input.RequestID,
		}),
		CreatedAtMS: nowMS,
	})
	obs.AddMedicalRecordAgentTask(created.Kind, created.State)
	obs.AddMedicalRecordAgentOperation("authorized_action", risk)
	return created, nil
}

func (s *Service) authorizationHasTaskCapacity(
	ctx context.Context, authorization *ContinuousAuthorization,
	idempotencyKey string,
) (bool, error) {
	if authorization == nil || s.maxActivePerAuth <= 0 {
		return true, nil
	}
	states := []string{
		TaskStateCreated, TaskStateRunning,
		TaskStateWaitingReview, TaskStateWaitingHuman,
	}
	active := 0
	for _, state := range states {
		tasks, err := s.store.ListTasks(ctx, TaskFilter{
			AuthorizationID: authorization.AuthorizationID,
			State:           state, Limit: s.maxActivePerAuth + 1,
		})
		if err != nil {
			return false, err
		}
		for _, task := range tasks {
			if task == nil {
				continue
			}
			if task.IdempotencyKey == idempotencyKey {
				return true, nil
			}
			active++
			if active >= s.maxActivePerAuth {
				return false, nil
			}
		}
	}
	return true, nil
}

func (s *Service) resolveAuthorizedCapability(
	ctx context.Context, input AuthorizedActionInput,
	authorization *ContinuousAuthorization, actionInput map[string]any,
) (CapabilityCatalogItem, *GovernanceBinding, error) {
	if !highRiskGovernedCapability(input.CapabilityID) {
		definition, err := s.resolveCatalogCapability(
			ctx, input.CapabilityID, "AGENT",
		)
		if err != nil {
			return CapabilityCatalogItem{}, nil, err
		}
		var binding *GovernanceBinding
		if strings.HasPrefix(input.CapabilityID, "shadow.") {
			governanceID, _ := actionInput["governance_id"].(string)
			if governanceID != "" {
				version, _ := numberToInt64(
					actionInput["governance_version"],
				)
				campusID, _ := actionInput["campus_id"].(string)
				shiftID, _ := actionInput["shift_id"].(string)
				binding = &GovernanceBinding{
					GovernanceID: governanceID, Version: version,
					CampusID: campusID, ShiftID: shiftID,
				}
			}
		}
		return definition, binding, nil
	}
	if strings.TrimSpace(input.ModelName) == "" ||
		strings.TrimSpace(input.PromptVersion) == "" ||
		strings.TrimSpace(input.PolicyVersion) == "" {
		return CapabilityCatalogItem{}, nil, ErrCapabilityUnavailable
	}
	governedCatalog, ok := s.catalog.(GovernedCapabilityCatalog)
	if !ok {
		return CapabilityCatalogItem{}, nil, ErrCapabilityUnavailable
	}
	base, err := s.resolveCatalogCapabilityVersion(
		ctx, input.CapabilityID, "AGENT",
	)
	if err != nil {
		return CapabilityCatalogItem{}, nil, err
	}
	campusID, _ := actionInput["campus_id"].(string)
	shiftID, _ := actionInput["shift_id"].(string)
	resolved, err := governedCatalog.ResolveAgentGovernedCapability(
		ctx, GovernedCapabilityResolutionQuery{
			CapabilityID:      input.CapabilityID,
			CapabilityVersion: int64(base.Version),
			ActorRole:         "AGENT", HospitalID: authorization.HospitalID,
			CampusID: campusID, DepartmentID: authorization.DepartmentID,
			WardID:         authorization.WardID,
			NurseStationID: authorization.NurseStationID,
			ShiftID:        shiftID, ModelName: input.ModelName,
			PromptVersion:  input.PromptVersion,
			CatalogVersion: strconv.FormatInt(int64(base.Version), 10),
			PolicyVersion:  input.PolicyVersion,
		},
	)
	if err != nil {
		return CapabilityCatalogItem{}, nil, err
	}
	if !resolved.Enabled ||
		resolved.CapabilityID != input.CapabilityID ||
		resolved.Version != base.Version ||
		resolved.GovernanceID == "" ||
		resolved.GovernanceVersion <= 0 {
		return CapabilityCatalogItem{}, nil, ErrCapabilityUnavailable
	}
	return resolved, &GovernanceBinding{
		GovernanceID: resolved.GovernanceID,
		Version:      resolved.GovernanceVersion, CampusID: campusID,
		ShiftID: shiftID, ModelName: input.ModelName,
		PromptVersion:      input.PromptVersion,
		CatalogVersion:     strconv.FormatInt(int64(base.Version), 10),
		PolicyVersion:      input.PolicyVersion,
		StopThresholdsJSON: resolved.StopThresholdsJSON,
	}, nil
}

func highRiskGovernedCapability(capabilityID string) bool {
	switch capabilityID {
	case "inpatient.cpoe.order.create",
		"inpatient.medication.dispense.coordinate",
		"inpatient.medication.administer",
		"inpatient.discharge.complete",
		"inpatient.terminal.process.complete",
		"inpatient.permission.change",
		"inpatient.patient.merge",
		"inpatient.cross_institution.coordinate":
		return true
	default:
		return false
	}
}

func authorizationAllowsStation(
	authorization *ContinuousAuthorization, nurseStationID string,
) bool {
	if authorization == nil {
		return false
	}
	if len(authorization.AllowedNurseStationIDs) == 0 {
		return authorization.NurseStationID == nurseStationID
	}
	return slices.Contains(
		authorization.AllowedNurseStationIDs, nurseStationID,
	)
}

func authorizedActionTargetMatches(
	capabilityID, targetType, targetID string, expectedVersion int64,
	input map[string]any,
) bool {
	switch capabilityID {
	case CapabilityCareTaskReassign, CapabilityCareTaskCancel,
		CapabilityCareTaskPriority:
		taskID, _ := input["task_id"].(string)
		inputVersion, hasVersion := integerValue(input["expected_version"])
		return targetType == "nursing_task" && targetID == taskID &&
			hasVersion && inputVersion == expectedVersion
	case CapabilityCareTaskReschedule:
		stationID, _ := input["nurse_station_id"].(string)
		planHash, _ := input["plan_hash"].(string)
		return targetType == "nurse_station" && targetID == stationID &&
			planHash != "" && expectedVersion > 0
	case CapabilityBedReserve:
		bedID, _ := input["bed_id"].(string)
		inputVersion, hasVersion := integerValue(input["expected_bed_version"])
		return targetType == "bed" && targetID == bedID &&
			hasVersion && inputVersion == expectedVersion
	case CapabilityBedTransfer:
		encounterNo, _ := input["encounter_no"].(string)
		inputVersion, hasVersion := integerValue(input["expected_encounter_version"])
		return targetType == "encounter" && targetID == encounterNo &&
			hasVersion && inputVersion == expectedVersion
	case CapabilityBedRearrange:
		stationID, _ := input["nurse_station_id"].(string)
		planHash, _ := input["plan_hash"].(string)
		transfers, _ := input["transfers"].([]any)
		return targetType == "nurse_station" && targetID == stationID &&
			planHash != "" && len(transfers) > 0 && expectedVersion > 0
	case "inpatient.cpoe.order.create",
		"inpatient.medication.dispense.coordinate",
		"inpatient.medication.administer",
		"inpatient.discharge.complete",
		"inpatient.terminal.process.complete",
		"inpatient.permission.change",
		"inpatient.patient.merge",
		"inpatient.cross_institution.coordinate":
		inputVersion, hasVersion := integerValue(input["expected_version"])
		return targetType != "" && targetID != "" &&
			hasVersion && inputVersion == expectedVersion
	case "shadow.inpatient.cpoe.precheck",
		"shadow.inpatient.medication.dispense.precheck",
		"shadow.inpatient.medication.administration.precheck",
		"shadow.inpatient.discharge.precheck",
		"shadow.inpatient.terminal.precheck",
		"shadow.inpatient.correction.precheck",
		"shadow.inpatient.permission.precheck",
		"shadow.inpatient.patient_merge.precheck":
		inputVersion, hasVersion := integerValue(input["expected_version"])
		return targetType != "" && targetID != "" &&
			hasVersion && inputVersion == expectedVersion
	default:
		return false
	}
}

func integerValue(value any) (int64, bool) {
	switch current := value.(type) {
	case float64:
		if current != float64(int64(current)) {
			return 0, false
		}
		return int64(current), true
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

func capabilityFitsFunction(functionKind, capabilityID string) bool {
	switch functionKind {
	case FunctionNursingDispatch:
		return capabilityID == CapabilityCareOrderList ||
			capabilityID == CapabilityCareTaskCreate
	case FunctionNursingCoordination:
		return capabilityID == CapabilityCareTaskReassign ||
			capabilityID == CapabilityCareTaskCancel ||
			capabilityID == CapabilityCareTaskPriority ||
			capabilityID == CapabilityCareTaskReschedule
	case FunctionBedCoordination:
		return capabilityID == CapabilityBedReserve ||
			capabilityID == CapabilityBedTransfer ||
			capabilityID == CapabilityBedRearrange
	case FunctionHighRiskClinical:
		switch capabilityID {
		case "inpatient.cpoe.order.create",
			"inpatient.medication.dispense.coordinate",
			"inpatient.medication.administer",
			"inpatient.discharge.complete",
			"inpatient.terminal.process.complete",
			"inpatient.permission.change",
			"inpatient.patient.merge",
			"inpatient.cross_institution.coordinate":
			return true
		default:
			switch capabilityID {
			case "shadow.inpatient.cpoe.precheck",
				"shadow.inpatient.medication.dispense.precheck",
				"shadow.inpatient.medication.administration.precheck",
				"shadow.inpatient.discharge.precheck",
				"shadow.inpatient.terminal.precheck",
				"shadow.inpatient.correction.precheck",
				"shadow.inpatient.permission.precheck",
				"shadow.inpatient.patient_merge.precheck":
				return true
			default:
				return false
			}
		}
	default:
		return false
	}
}

func authorizedActionRisk(
	definition CapabilityCatalogItem, input map[string]any,
) (string, bool) {
	switch definition.RiskLevel {
	case RiskL1, RiskL2, RiskL3:
		return definition.RiskLevel, true
	case RiskL1 + "/" + RiskL2:
		if batchSize, ok := input["batch_size"].(float64); ok && batchSize > 1 {
			return RiskL2, true
		}
		return RiskL1, true
	default:
		return "", false
	}
}

func validAgentText(value string, maximum int) bool {
	value = strings.TrimSpace(value)
	return value != "" && len(value) <= maximum
}
