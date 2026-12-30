package biz

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type AgentShadowPrecheckInput struct {
	CapabilityID    string
	WardID          string
	NurseStationID  string
	EncounterNo     string
	PatientID       string
	TargetID        string
	ExpectedVersion int64
	ProposalJSON    string
	AtMS            int64
}

type AgentShadowPrecheckResult struct {
	CapabilityID     string   `json:"capability_id"`
	Eligible         bool     `json:"eligible"`
	Blockers         []string `json:"blockers"`
	Checks           []string `json:"checks"`
	WritesAuthorized bool     `json:"writes_authorized"`
	Shadow           bool     `json:"shadow"`
	CalculatedAtMS   int64    `json:"calculated_at_ms"`
	ObjectType       string   `json:"object_type"`
	ObjectID         string   `json:"object_id"`
	ObjectVersion    int64    `json:"object_version"`
}

func (s *Service) PrecheckAgentShadow(
	ctx context.Context, input AgentShadowPrecheckInput,
) (*AgentShadowPrecheckResult, error) {
	if !validText(input.CapabilityID, 128) ||
		!validText(input.WardID, 64) ||
		!validText(input.NurseStationID, 64) ||
		input.ExpectedVersion <= 0 ||
		!json.Valid([]byte(input.ProposalJSON)) &&
			input.ProposalJSON != "" {
		return nil, errno.ErrInvalidParam
	}
	atMS := input.AtMS
	if atMS <= 0 {
		atMS = s.now().UnixMilli()
	}
	result := &AgentShadowPrecheckResult{
		CapabilityID: input.CapabilityID,
		Blockers:     []string{}, Checks: []string{},
		Shadow: true, WritesAuthorized: false, CalculatedAtMS: atMS,
		ObjectType: "encounter", ObjectID: input.EncounterNo,
		ObjectVersion: input.ExpectedVersion,
	}
	switch input.CapabilityID {
	case "shadow.inpatient.cpoe.precheck":
		result.Blockers = s.shadowCPOEPrecheck(ctx, input, result, atMS)
	case "shadow.inpatient.medication.administration.precheck":
		result.Blockers = s.shadowNursingAdministrationPrecheck(
			ctx, input, result, atMS,
		)
	case "shadow.inpatient.medication.dispense.precheck":
		result.Blockers = s.shadowClinicalRecordPrecheck(
			ctx, input, result, "MEDICATION_ORDER", "MEDICATION_ORDER_NOT_FOUND",
		)
		result.Checks = append(result.Checks, "PHARMACY_INVENTORY_READ_ONLY")
	case "shadow.inpatient.discharge.precheck":
		result.Blockers = s.shadowClinicalRecordPrecheck(
			ctx, input, result, "DISCHARGE_APPLICATION", "DISCHARGE_APPLICATION_NOT_FOUND",
		)
		if s.organization != nil {
			tasks, err := s.organization.ListNursingTasks(
				ctx, input.EncounterNo, input.WardID,
				input.NurseStationID, "", "PENDING", "", 100, 0,
			)
			if err != nil {
				return nil, err
			}
			if len(tasks) > 0 {
				result.Blockers = append(
					result.Blockers, "PENDING_NURSING_TASKS",
				)
			}
		}
	case "shadow.inpatient.terminal.precheck":
		result.Blockers = s.shadowClinicalRecordPrecheck(
			ctx, input, result, "DEATH_REGISTER", "TERMINAL_FACT_NOT_FOUND",
		)
	case "shadow.inpatient.correction.precheck":
		result.Blockers = s.shadowClinicalRecordPrecheck(
			ctx, input, result, "", "TARGET_RECORD_NOT_FOUND",
		)
	case "shadow.inpatient.permission.precheck":
		result.ObjectType = "staff_credential"
		result.ObjectID = input.TargetID
		if s.organization == nil || input.TargetID == "" {
			result.Blockers = append(result.Blockers, "STAFF_CREDENTIAL_NOT_FOUND")
			break
		}
		allowed, _, credential, err := s.organization.GetStaffAuthorization(
			ctx, input.TargetID, "", input.WardID,
			"INPATIENT_RECORD_CREATE", atMS,
		)
		if err != nil || credential == nil {
			result.Blockers = append(result.Blockers, "STAFF_CREDENTIAL_NOT_FOUND")
		} else {
			result.ObjectVersion = credential.Version
			if !allowed {
				result.Blockers = append(
					result.Blockers, "STAFF_NOT_CURRENTLY_AUTHORIZED",
				)
			}
		}
	case "shadow.inpatient.patient_merge.precheck":
		result.ObjectType = "patient"
		result.ObjectID = input.PatientID
		if s.cases == nil || input.PatientID == "" ||
			input.TargetID == "" {
			result.Blockers = append(
				result.Blockers, "MERGE_TARGET_INCOMPLETE",
			)
		} else if first, err := s.cases.GetCaseByPatient(
			ctx, input.PatientID,
		); err != nil || first == nil {
			result.Blockers = append(
				result.Blockers, "SOURCE_PATIENT_CASE_NOT_FOUND",
			)
		} else if second, err := s.cases.GetCaseByPatient(
			ctx, input.TargetID,
		); err != nil || second == nil {
			result.Blockers = append(
				result.Blockers, "TARGET_PATIENT_CASE_NOT_FOUND",
			)
		}
	default:
		return nil, errno.ErrNotFound.WithMsg(
			"shadow precheck capability is not available",
		)
	}
	result.Blockers = uniqueStrings(result.Blockers)
	result.Checks = uniqueStrings(result.Checks)
	result.Eligible = len(result.Blockers) == 0
	return result, nil
}

func (s *Service) shadowCPOEPrecheck(
	ctx context.Context, input AgentShadowPrecheckInput,
	result *AgentShadowPrecheckResult, atMS int64,
) []string {
	blockers := []string{}
	encounter, blockers, ok := s.shadowEncounter(
		ctx, input, result, blockers,
	)
	if !ok {
		return blockers
	}
	var proposal struct {
		DoctorID   string `json:"doctor_id"`
		OrderType  string `json:"order_type"`
		BusinessNo string `json:"business_no"`
		Priority   string `json:"priority"`
		Items      []any  `json:"items"`
		Reason     string `json:"reason"`
	}
	if err := json.Unmarshal([]byte(input.ProposalJSON), &proposal); err != nil {
		return append(blockers, "PROPOSAL_JSON_INVALID")
	}
	orderType := strings.ToUpper(strings.TrimSpace(proposal.OrderType))
	if orderType == "" {
		blockers = append(blockers, "ORDER_TYPE_REQUIRED")
	}
	if orderType == "MEDICATION_ORDER" ||
		strings.Contains(orderType, "MEDICATION") {
		blockers = append(
			blockers, "MEDICATION_NOT_ALLOWED_IN_NONDRUG_PILOT",
		)
	}
	if len(proposal.Items) == 0 {
		blockers = append(blockers, "ORDER_ITEMS_REQUIRED")
	}
	if proposal.Priority != "NORMAL" && proposal.Priority != "URGENT" {
		blockers = append(blockers, "PRIORITY_NOT_ALLOWED")
	}
	if strings.TrimSpace(proposal.Reason) == "" {
		blockers = append(blockers, "ORDER_REASON_REQUIRED")
	}
	if !validText(proposal.DoctorID, 64) {
		blockers = append(blockers, "ORDERING_DOCTOR_REQUIRED")
	} else if s.organization == nil {
		blockers = append(blockers, "DOCTOR_AUTHORITY_UNAVAILABLE")
	} else {
		allowed, _, credential, err := s.organization.GetStaffAuthorization(
			ctx, proposal.DoctorID, "DOCTOR", encounter.WardId,
			"INPATIENT_RECORD_CREATE", atMS,
		)
		if err != nil || credential == nil {
			blockers = append(blockers, "ORDERING_DOCTOR_NOT_FOUND")
		} else if !allowed {
			blockers = append(
				blockers, "ORDERING_DOCTOR_NOT_CURRENTLY_AUTHORIZED",
			)
		}
	}
	if s.clinical != nil && validText(proposal.BusinessNo, 64) {
		records, err := s.clinical.ListInpatientRecords(
			ctx, input.EncounterNo, encounter.PatientId, "",
			"ORDER", "", 100, 0,
		)
		if err != nil {
			blockers = append(blockers, "EXISTING_ORDERS_UNAVAILABLE")
		} else {
			for _, record := range records {
				if record != nil &&
					record.BusinessNo == proposal.BusinessNo &&
					record.Status != "CANCELLED" &&
					record.Status != "VOIDED" {
					blockers = append(blockers, "DUPLICATE_ORDER")
					break
				}
			}
		}
	}
	result.Checks = append(result.Checks,
		"ENCOUNTER_ACTIVE", "DOCTOR_CURRENT_AUTHORITY",
		"NON_DRUG_ORDER_WHITELIST", "DUPLICATE_ORDER",
	)
	return blockers
}

func (s *Service) shadowEncounter(
	ctx context.Context, input AgentShadowPrecheckInput,
	result *AgentShadowPrecheckResult, blockers []string,
) (*mra.EncounterDTO, []string, bool) {
	if s.encounters == nil || !validText(input.EncounterNo, 64) {
		return nil, append(blockers, "ENCOUNTER_REQUIRED"), false
	}
	encounter, err := s.encounters.GetEncounter(ctx, input.EncounterNo)
	if err != nil || encounter == nil {
		return nil, append(blockers, "ENCOUNTER_NOT_FOUND"), false
	}
	result.ObjectID = encounter.EncounterNo
	result.ObjectVersion = encounter.Version
	if encounter.Version != input.ExpectedVersion {
		blockers = append(blockers, "ENCOUNTER_VERSION_CONFLICT")
	}
	if encounter.WardId != input.WardID ||
		(encounter.Status != "ADMITTED" && encounter.Status != "IN_HOSPITAL") {
		blockers = append(blockers, "ENCOUNTER_OUTSIDE_AUTHORIZED_ACTIVE_WARD")
	}
	if s.facilities != nil {
		bed, bedErr := s.facilities.GetBed(ctx, encounter.BedId)
		if bedErr != nil || bed == nil ||
			bed.NurseStationId != input.NurseStationID {
			blockers = append(blockers, "NURSE_STATION_SCOPE_MISMATCH")
		}
	}
	return encounter, blockers, true
}

func (s *Service) shadowNursingAdministrationPrecheck(
	ctx context.Context, input AgentShadowPrecheckInput,
	_ *AgentShadowPrecheckResult, atMS int64,
) []string {
	blockers := []string{}
	if s.organization == nil || !validText(input.TargetID, 64) {
		return []string{"NURSING_TASK_REQUIRED"}
	}
	task, err := s.organization.GetNursingTask(ctx, input.TargetID)
	if err != nil || task == nil {
		return []string{"NURSING_TASK_NOT_FOUND"}
	}
	if task.WardId != input.WardID ||
		task.NurseStationId != input.NurseStationID {
		blockers = append(blockers, "NURSING_TASK_OUTSIDE_SCOPE")
	}
	if task.Version != input.ExpectedVersion {
		blockers = append(blockers, "NURSING_TASK_VERSION_CONFLICT")
	}
	if task.Status != "PENDING" && task.Status != "IN_PROGRESS" {
		blockers = append(blockers, "NURSING_TASK_NOT_OPEN")
	}
	if task.AssignedStaffId != "" && s.organization != nil {
		allowed, _, _, authErr := s.organization.GetStaffAuthorization(
			ctx, task.AssignedStaffId, "NURSE", input.WardID,
			"NURSING_TASK_EXECUTE", atMS,
		)
		if authErr != nil || !allowed {
			blockers = append(blockers, "ASSIGNED_NURSE_NOT_AUTHORIZED")
		}
	}
	blockers = append(blockers, "LICENSED_NURSE_CONFIRMATION_REQUIRED")
	return blockers
}

func (s *Service) shadowClinicalRecordPrecheck(
	ctx context.Context, input AgentShadowPrecheckInput,
	result *AgentShadowPrecheckResult, resourceType, missingBlocker string,
) []string {
	blockers := []string{}
	_, blockers, ok := s.shadowEncounter(ctx, input, result, blockers)
	if !ok {
		return blockers
	}
	if !validText(input.TargetID, 64) {
		return append(blockers, missingBlocker)
	}
	if s.clinical == nil {
		return append(blockers, "CLINICAL_FACTS_UNAVAILABLE")
	}
	record, err := s.clinical.GetInpatientRecord(ctx, input.TargetID)
	if err != nil || record == nil {
		return append(blockers, missingBlocker)
	}
	result.ObjectType = "inpatient_record"
	result.ObjectID = record.RecordId
	result.ObjectVersion = record.Version
	if record.Version != input.ExpectedVersion {
		blockers = append(blockers, "RECORD_VERSION_CONFLICT")
	}
	if resourceType != "" && record.ResourceType != resourceType {
		blockers = append(blockers, "RECORD_TYPE_MISMATCH")
	}
	return blockers
}

func uniqueStrings(values []string) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		if value != "" && !slices.Contains(out, value) {
			out = append(out, value)
		}
	}
	return out
}
