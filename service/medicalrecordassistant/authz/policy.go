// Package authz owns the static inpatient action matrix used after credential
// validity and ward scope have been established.
package authz

import (
	"strings"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
)

// Allows reports whether one active inpatient role may perform action.
func Allows(credential *mra.StaffCredentialDTO, action string) bool {
	if credential == nil {
		return false
	}
	action = strings.ToUpper(strings.TrimSpace(action))
	if action == "" {
		return true
	}
	kind := strings.ToUpper(strings.TrimSpace(credential.StaffKind))
	role := strings.ToUpper(strings.TrimSpace(credential.JobRole))

	switch kind {
	case "DOCTOR":
		return doctorAction(action)
	case "NURSE":
		return nurseAction(action)
	case "PHARMACIST":
		return action == "ORDER_EXECUTE" ||
			action == "PHARMACY_REVIEW" ||
			action == "MEDICATION_DISPENSE" ||
			action == "MEDICATION_RETURN_MANAGE"
	case "REGISTRAR":
		return action == "ADMISSION_MANAGE" ||
			action == "INPATIENT_RECORD_VIEW" ||
			action == "BED_LIST" || action == "BED_WAITLIST_READ" ||
			action == "BED_OCCUPANCY_READ" || action == "BED_HISTORY"
	case "CASHIER":
		return action == "BILLING_MANAGE" || action == "PRICE_MANAGE"
	case "INFECTION_CONTROL":
		return action == "SAFETY_EVENT_MANAGE" ||
			action == "SAFETY_EVENT_INVESTIGATE" ||
			action == "SAFETY_EVENT_REPORT" ||
			action == "OCCUPATIONAL_EXPOSURE_REPORT" ||
			action == "CORRECTION_MANAGE" ||
			action == "ARCHIVE_CORRECTION" ||
			action == "CONSUMABLE_MANAGE" ||
			action == "CONSUMABLE_VIEW" ||
			action == "CONSUMABLE_RECALL" ||
			action == "INPATIENT_RECORD_VIEW"
	case "QUALITY":
		return prefixed(action, "QUALITY_") ||
			action == "DOCUMENT_READ" || action == "DOCUMENT_LIST" ||
			action == "DOCUMENT_VERSIONS_READ" || action == "AUDIT_VIEW"
	case "ARCHIVER":
		return action == "ARCHIVE_READ" || action == "ARCHIVE" ||
			action == "ARCHIVE_CORRECTION" ||
			action == "DOCUMENT_READ" || action == "DOCUMENT_LIST"
	case "STATISTICIAN":
		return prefixed(action, "WORKLOAD_") || action == "AUDIT_VIEW"
	case "OTHER":
		return otherRoleAllows(role, action)
	default:
		return false
	}
}

// ClinicalDecision is the resource-specific bridge between a clinical record
// type and the role/action matrix. Keeping it here prevents business services
// from implementing a second authorization fallback.
type ClinicalDecision struct {
	DoctorAllowed  bool
	StaffForbidden bool
	StaffAction    string
	RequiredKind   string
}

// ResolveClinical maps one clinical resource type to its doctor and staff
// authorization semantics.
func ResolveClinical(resourceType, requestedAction string) ClinicalDecision {
	resourceType = strings.ToUpper(strings.TrimSpace(resourceType))
	action := strings.ToUpper(strings.TrimSpace(requestedAction))
	decision := ClinicalDecision{
		DoctorAllowed: resourceType == "" || doctorClinicalResource(resourceType),
		StaffAction:   action,
	}
	switch resourceType {
	case "ORDER", "ORDER_GROUP", "ORDER_SET", "MEDICATION_ORDER":
		decision.DoctorAllowed = true
		decision.StaffForbidden = true
	case "MEDICATION_ADMINISTRATION":
		decision.StaffAction = "MEDICATION_ADMINISTER"
		decision.RequiredKind = "NURSE"
	case "MEDICATION_DISPENSE":
		decision.StaffAction = "ORDER_EXECUTE"
		decision.RequiredKind = "PHARMACIST"
	case "CLINICAL_REQUEST", "SPECIMEN":
		decision.StaffAction = "CLINICAL_REQUEST_EXECUTE"
	case "MDT":
		decision.DoctorAllowed = true
		decision.StaffForbidden = true
	case "CRITICAL_VALUE", "SAFETY_EVENT", "ISOLATION", "OCCUPATIONAL_EXPOSURE",
		"ADVERSE_EVENT", "COMPLAINT":
		decision.StaffAction = "SAFETY_EVENT_MANAGE"
	case "CONSUMABLE_USAGE", "IMPLANT_USAGE":
		decision.StaffAction = "CONSUMABLE_MANAGE"
	}
	return decision
}

func doctorClinicalResource(resourceType string) bool {
	switch resourceType {
	case "ORDER", "ORDER_GROUP", "ORDER_SET", "MEDICATION_ORDER",
		"SURGERY_SAFETY_CHECK", "BLOOD_PRODUCT_CHECK",
		"CLINICAL_REQUEST", "SPECIMEN", "CRITICAL_VALUE",
		"SAFETY_EVENT", "ISOLATION", "OCCUPATIONAL_EXPOSURE", "ADVERSE_EVENT",
		"CONSUMABLE_USAGE", "IMPLANT_USAGE", "DISCHARGE_APPLICATION",
		"COMPLAINT", "RESCUE", "TRANSFER", "MDT", "DEATH_RECORD",
		"MEDICATION_RECONCILIATION", "INFORMED_CONSENT", "OBSERVATION":
		return true
	}
	return false
}

func doctorAction(action string) bool {
	switch action {
	case "INPATIENT_RECORD_CREATE", "INPATIENT_RECORD_TRANSITION",
		"INPATIENT_RECORD_VIEW", "OBSERVATION_RECORD", "OBSERVATION_VIEW",
		"ORDER_CREATE", "ORDER_EXECUTE", "MEDICAL_RECORD_SIGN",
		"MEDICATION_ORDER", "MEDICATION_RECONCILIATION",
		"MEDICATION_SAFETY_OVERRIDE", "CLINICAL_RESULT_LIST",
		"CLINICAL_REQUEST_EXECUTE", "DEATH_RECORD", "DEATH_REGISTER",
		"INPATIENT_TERMINATION", "CONSUMABLE_VIEW", "CONSUMABLE_MANAGE",
		"CONSUMABLE_RECALL", "SAFETY_EVENT_REPORT",
		"OCCUPATIONAL_EXPOSURE_REPORT", "SAFETY_EVENT_INVESTIGATE",
		"CORRECTION_MANAGE", "ARCHIVE_CORRECTION",
		"SCALE_RULE_MANAGE", "SCALE_RULE_VIEW",
		"RESCUE_MANAGE", "DEMO_ADAPTER_EMIT", "CARE_PLAN_VIEW",
		"CARE_DEVICE_VIEW", "NURSE_STATION_VIEW":
		return true
	}
	return prefixed(action, "INPATIENT_RECORD_") ||
		prefixed(action, "OBSERVATION_") ||
		prefixed(action, "ORDER_")
}

func nurseAction(action string) bool {
	switch action {
	case "NURSE_STATION_VIEW", "NURSING_TASK_VIEW", "NURSING_TASK_ASSIGN",
		"NURSING_TASK_EXECUTE", "CLINICAL_HANDOVER_ACK", "CLINICAL_HANDOVER_VIEW",
		"OBSERVATION_RECORD", "OBSERVATION_VIEW", "CARE_PLAN_MANAGE",
		"CARE_PLAN_VIEW", "PATIENT_EDUCATION_MANAGE", "PATIENT_EDUCATION_VIEW",
		"CARE_DEVICE_MANAGE", "CARE_DEVICE_VIEW",
		"MEDICATION_ADMINISTER",
		"SAFETY_EVENT_MANAGE", "SAFETY_EVENT_INVESTIGATE",
		"SAFETY_EVENT_REPORT", "OCCUPATIONAL_EXPOSURE_REPORT",
		"CORRECTION_MANAGE", "ARCHIVE_CORRECTION",
		"CONSUMABLE_MANAGE", "CONSUMABLE_VIEW", "CONSUMABLE_RECALL",
		"SCALE_RULE_MANAGE", "SCALE_RULE_VIEW",
		"RESCUE_MANAGE", "INPATIENT_RECORD_VIEW":
		return true
	}
	return prefixed(action, "NURSING_TASK_") ||
		prefixed(action, "CLINICAL_HANDOVER_") ||
		prefixed(action, "OBSERVATION_") ||
		prefixed(action, "CARE_PLAN_") ||
		prefixed(action, "CARE_DEVICE_")
}

func otherRoleAllows(role, action string) bool {
	switch role {
	case "LAB":
		return action == "CLINICAL_REQUEST_EXECUTE" ||
			action == "CLINICAL_RESULT_PUBLISH" ||
			action == "CLINICAL_RESULT_LIST" ||
			action == "INPATIENT_RECORD_VIEW"
	case "INPATIENT_ADMIN", "WARD_ADMIN":
		return action == "ORG_MASTER_MANAGE" ||
			action == "ORG_MASTER_VIEW" ||
			action == "WARD_CONFIG" ||
			action == "STAFF_CREDENTIAL_MANAGE" ||
			action == "STAFF_AUTHORIZATION_VIEW" ||
			action == "STAFF_COVERAGE_MANAGE" ||
			action == "WARD_STANDARD_MANAGE" ||
			action == "WARD_STANDARD_VIEW" ||
			action == "WARD_SHIFT_MANAGE" ||
			action == "WARD_SHIFT_VIEW" ||
			action == "SCALE_RULE_MANAGE" ||
			action == "SCALE_RULE_VIEW" ||
			action == "NURSE_STATION_VIEW" ||
			action == "PATIENT_MERGE_MANAGE" ||
			action == "PATIENT_MERGE_VIEW" ||
			action == "PATIENT_MERGE_APPROVE" ||
			action == "CASE_REVISION_VIEW" ||
			action == "AUDIT_VIEW"
	default:
		return false
	}
}

func prefixed(action, prefix string) bool {
	return strings.HasPrefix(action, prefix)
}
