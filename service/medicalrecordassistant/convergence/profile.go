// Package convergence defines the inpatient capability profile used by the
// high-fidelity demo build. Hidden capabilities stay in the service and in the
// IDL; the full profile restores them without changing contracts or data.
package convergence

import (
	"reflect"
	"strings"
)

// Profile selects the externally visible inpatient capability set.
type Profile string

const (
	// ProfileDemo keeps the medical-record-assistant core and hides optional
	// hospital operations that are outside the high-fidelity demo scope.
	ProfileDemo Profile = "demo"
	// ProfileFull preserves the complete inpatient surface.
	ProfileFull Profile = "full"
)

// Group identifies why an optional inpatient capability is hidden.
type Group string

const (
	GroupPreAdmissionBedFlow  Group = "pre_admission_and_bed_flow"
	GroupOrganizationStaffing Group = "organization_and_staffing"
	GroupDocumentGovernance   Group = "document_governance_and_quality"
	GroupAdvancedBilling      Group = "advanced_billing"
	GroupArchiveAnalytics     Group = "archive_search_and_analytics"
	GroupSpecialtyAuxiliary   Group = "specialty_and_auxiliary"
)

var hiddenByGroup = map[Group][]string{
	GroupPreAdmissionBedFlow: {
		"ReservePreAdmissionBed",
		"ListBedWaitlist",
		"ListBedCleaningTasks",
		"CompleteBedCleaning",
		"ListBedOccupancyHistory",
	},
	GroupOrganizationStaffing: {
		"CreateCampus", "ListCampuses",
		"CreateDepartment", "SetDepartmentDisabled", "ListDepartments",
		"CreateNurseStation", "ListNurseStations", "AssignBedNurseStation",
		"UpsertStaffCredential", "GetStaffAuthorization",
		"CreateCoverageAssignment", "CancelCoverageAssignment", "ListCoverageAssignments",
		"CreateWardStandard", "PublishWardStandard", "ListWardStandards",
		"PreviewWardStandardImpact", "MigrateInpatientWardStandard",
		"SetPatientNursingLevel", "ListPatientNursingLevels",
		"CreateNursingTask", "AssignNursingTask", "CompleteNursingTask", "ListNursingTasks",
		"CreateClinicalHandover", "AcknowledgeClinicalHandover", "ListClinicalHandovers",
		"CreateWardShift", "SetWardShiftPublished", "ListWardShifts",
		"ChangeAttendingDoctor", "AcceptAttendingDoctorChange", "GetNurseStationBoard",
	},
	GroupDocumentGovernance: {
		"CreateDocumentTemplate", "SetDocumentTemplatePublished", "RollbackDocumentTemplate",
		"ListDocumentDeadlines",
		"CreateQualityRun", "GetQualityRun", "ListQualityDefects",
		"SubmitDefectRemediation", "AdjudicateQualityDefect",
	},
	GroupAdvancedBilling: {
		"CreateInpatientPriceRule", "ResolveInpatientPrice",
		"CreateAutomaticInpatientCharge",
		"CreateInpatientFinancialTransaction", "CompleteInpatientFinancialTransaction",
		"CreateDualControlApproval", "DecideDualControlApproval",
		"VerifyDualControlApproval", "MarkDualControlApprovalApplied",
		"CreateInpatientChargeAdjustment",
	},
	GroupArchiveAnalytics: {
		"SearchArchives", "GetStatistics",
		"RebuildArchiveSearchIndex", "ImportStandardPackage",
	},
	GroupSpecialtyAuxiliary: {
		"CreatePatientMergeCandidate", "DecidePatientMergeCandidate",
		"ListPatientMergeCandidates",
		"CreateInpatientVerbalOrder", "ConfirmInpatientVerbalOrder",
		"CreateInpatientMedicationReconciliation", "ConfirmInpatientMedicationReconciliation",
		"ReviewInpatientMedicationOrder",
		"CreateInpatientOrderSetTemplate", "ApplyInpatientOrderSet",
		"ListConsumableUsage", "RecallConsumableBatch",
		"QueryInpatientWorkload", "CreateInpatientWorkloadSnapshot",
		"ListInpatientWorkloadSnapshots", "ExportInpatientWorkloadCsv",
		"ReportInpatientSafetyIncident", "InvestigateInpatientSafetyIncident",
		"ListInpatientNotifications", "AcknowledgeInpatientNotification",
		"CreateInpatientConsultation", "TransitionInpatientConsultation",
		"CreateInpatientMDT", "AppendInpatientMDTOpinion", "CloseInpatientMDT",
		"CreateInpatientSurgery", "TransitionInpatientSurgery",
		"CreateInpatientTransfusion", "TransitionInpatientTransfusion",
		"AppendInpatientTransfusionProcess",
		"CreateInpatientScaleRule", "RetireInpatientScaleRule", "ListInpatientScaleRules",
		"CalculateInpatientRiskScale",
		"PlaceInpatientCareDevice", "ReviewInpatientCareDevice",
		"RemoveInpatientCareDevice", "ListInpatientCareDevices",
		"CreateInpatientRescue", "AppendInpatientRescue", "CompleteInpatientRescue",
		"CreateInpatientCarePlan", "CompleteInpatientCarePlan", "ListInpatientCarePlans",
		"RecordInpatientEducation", "ListInpatientEducation",
		"CreateCareSource", "UpdateCareSource", "ListCareSources",
		"CreateCareTask", "ConfirmCareTask", "ListCareTasks",
	},
}

// protectedBridgeRequests are the core medical-record flow and the already
// integrated cross-service boundaries. Demo convergence must never hide them.
var protectedBridgeRequests = map[string]struct{}{
	"CreateCase": {}, "GetCase": {}, "ListCases": {}, "UpdateCase": {},
	"CreateImportCandidate": {}, "GetImportCandidate": {},
	"AcceptImportCandidate": {}, "DiscardImportCandidate": {},
	"CreateWard": {}, "ListWards": {}, "CreateBed": {}, "ListBeds": {},
	"UpdateBedStatus":    {},
	"CreatePreAdmission": {}, "GetPreAdmission": {}, "ListPreAdmissions": {},
	"CancelPreAdmission": {}, "AdmitPreAdmission": {},
	"GetEncounter": {}, "ListEncounters": {}, "UpdateEncounter": {},
	"CreateInpatientRecord": {}, "TransitionInpatientRecord": {},
	"ListInpatientRecords": {}, "RecordInpatientObservation": {},
	"RecordInpatientObservationBatch": {}, "ListInpatientObservations": {},
	"PublishClinicalResult": {}, "ListClinicalResults": {},
	"DispenseInpatientMedication": {}, "ReturnInpatientMedication": {},
	"CreateInpatientCharge": {}, "CreateInpatientSettlement": {},
	"ListInpatientBilling": {}, "RefundInpatientBillingOrder": {},
	"ListDocumentTemplates": {}, "CreateDocumentDraft": {}, "GetDocument": {},
	"ListDocuments": {}, "UpdateDocumentVersion": {}, "SubmitDocument": {},
	"SignDocument": {}, "ReviseDocument": {}, "ListDocumentVersions": {},
	"CreateDocumentGenerationTask": {}, "GetDocumentGenerationTask": {},
	"GetHomepage": {}, "RefreshHomepage": {}, "UpdateHomepage": {}, "ConfirmHomepage": {},
	"CreateArchive": {}, "GetArchive": {}, "CreateExportTask": {},
	"GetExportTask": {}, "GetExportContent": {}, "ListPatientArchives": {},
	"GetPatientInpatientPortal": {}, "ListPatientInpatientRecords": {},
}

var hiddenRequests = buildHiddenRequests()

func buildHiddenRequests() map[string]Group {
	result := make(map[string]Group)
	for group, requests := range hiddenByGroup {
		for _, request := range requests {
			if _, protected := protectedBridgeRequests[request]; protected {
				panic("protected inpatient request is also hidden: " + request)
			}
			if previous, exists := result[request]; exists {
				panic("inpatient request belongs to multiple hidden groups: " + request + " (" + string(previous) + ")")
			}
			result[request] = group
		}
	}
	return result
}

// Policy is an immutable view of one convergence profile.
type Policy struct {
	profile Profile
}

// ParseProfile accepts only the two explicit profiles. An empty value selects
// demo convergence for this branch; full preserves the previous surface.
func ParseProfile(raw string) (Profile, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", string(ProfileDemo):
		return ProfileDemo, true
	case string(ProfileFull):
		return ProfileFull, true
	default:
		return "", false
	}
}

// New returns a policy for profile. Unknown values fall back to full so that a
// caller constructing a Service without explicit convergence keeps old behavior.
func New(profile Profile) *Policy {
	if profile != ProfileDemo {
		profile = ProfileFull
	}
	return &Policy{profile: profile}
}

// Profile returns the effective profile.
func (p *Policy) Profile() Profile {
	if p == nil {
		return ProfileFull
	}
	return p.profile
}

// DisabledRequest reports whether a generated request type is hidden in demo.
func (p *Policy) DisabledRequest(request any) (Group, bool) {
	if p == nil || p.profile != ProfileDemo {
		return "", false
	}
	name := requestName(request)
	if _, protected := protectedBridgeRequests[name]; protected {
		return "", false
	}
	group, hidden := hiddenRequests[name]
	return group, hidden
}

// AllowsBackground reports whether an optional inpatient background worker is
// enabled. Unknown workers remain enabled so reliability work is never dropped
// accidentally when a new worker is added.
func (p *Policy) AllowsBackground(name string) bool {
	if p == nil || p.profile != ProfileDemo {
		return true
	}
	switch strings.TrimSpace(name) {
	case "quality-ai", "automatic-billing", "consultation-escalation":
		return false
	default:
		return true
	}
}

// HiddenRequests returns a copy suitable for API documentation and tests.
func (p *Policy) HiddenRequests() map[Group][]string {
	if p == nil || p.profile != ProfileDemo {
		return map[Group][]string{}
	}
	result := make(map[Group][]string, len(hiddenByGroup))
	for group, requests := range hiddenByGroup {
		result[group] = append([]string(nil), requests...)
	}
	return result
}

func requestName(request any) string {
	if request == nil {
		return ""
	}
	typ := reflect.TypeOf(request)
	for typ.Kind() == reflect.Pointer {
		typ = typ.Elem()
	}
	if typ.Kind() != reflect.Struct {
		return ""
	}
	return strings.TrimSuffix(typ.Name(), "Req")
}
