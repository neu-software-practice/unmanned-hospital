package authz

import (
	"testing"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
)

func TestRoleMatrixSeparatesClinicalDuties(t *testing.T) {
	doctor := &mra.StaffCredentialDTO{StaffKind: "DOCTOR", JobRole: "ATTENDING"}
	nurse := &mra.StaffCredentialDTO{StaffKind: "NURSE", JobRole: "RESPONSIBLE_NURSE"}
	pharmacist := &mra.StaffCredentialDTO{StaffKind: "PHARMACIST", JobRole: "PHARMACIST"}

	if !Allows(doctor, "OBSERVATION_RECORD") || !Allows(nurse, "NURSING_TASK_EXECUTE") {
		t.Fatal("required clinical role was denied")
	}
	if Allows(pharmacist, "OBSERVATION_RECORD") {
		t.Fatal("pharmacist received physician observation authority")
	}
	if Allows(nurse, "ORDER_EXECUTE") || Allows(doctor, "NURSING_TASK_EXECUTE") {
		t.Fatal("duties crossed role boundaries")
	}
}

func TestResolveClinicalUsesResourceSpecificMatrix(t *testing.T) {
	tests := []struct {
		name           string
		resourceType   string
		action         string
		doctorAllowed  bool
		staffForbidden bool
		staffAction    string
		requiredKind   string
	}{
		{
			name: "doctor order", resourceType: "ORDER",
			doctorAllowed: true, staffForbidden: true,
		},
		{
			name: "doctor observation", resourceType: "OBSERVATION",
			action: "OBSERVATION_RECORD", doctorAllowed: true,
			staffAction: "OBSERVATION_RECORD",
		},
		{
			name:         "nurse medication administration",
			resourceType: "MEDICATION_ADMINISTRATION",
			staffAction:  "MEDICATION_ADMINISTER", requiredKind: "NURSE",
		},
		{
			name: "consumable safety staff", resourceType: "CONSUMABLE_USAGE",
			doctorAllowed: true, staffAction: "CONSUMABLE_MANAGE",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			decision := ResolveClinical(test.resourceType, test.action)
			if decision.DoctorAllowed != test.doctorAllowed ||
				decision.StaffForbidden != test.staffForbidden ||
				decision.StaffAction != test.staffAction ||
				decision.RequiredKind != test.requiredKind {
				t.Fatalf("decision=%+v", decision)
			}
		})
	}
}

func TestRetainedInpatientActionsAreGrantedToTheirRoles(t *testing.T) {
	doctor := &mra.StaffCredentialDTO{StaffKind: "DOCTOR", JobRole: "ATTENDING"}
	nurse := &mra.StaffCredentialDTO{StaffKind: "NURSE", JobRole: "RESPONSIBLE_NURSE"}
	nurseHead := &mra.StaffCredentialDTO{StaffKind: "NURSE", JobRole: "HEAD_NURSE"}
	infection := &mra.StaffCredentialDTO{StaffKind: "INFECTION_CONTROL", JobRole: "INFECTION_CONTROL"}
	lab := &mra.StaffCredentialDTO{StaffKind: "OTHER", JobRole: "LAB"}

	if !Allows(doctor, "INPATIENT_TERMINATION") ||
		!Allows(doctor, "CONSUMABLE_VIEW") ||
		!Allows(doctor, "SAFETY_EVENT_REPORT") {
		t.Fatal("doctor retained action was denied")
	}
	for _, action := range []string{
		"MEDICATION_ADMINISTER", "SAFETY_EVENT_REPORT",
		"OCCUPATIONAL_EXPOSURE_REPORT", "CORRECTION_MANAGE",
		"ARCHIVE_CORRECTION", "CONSUMABLE_MANAGE", "CONSUMABLE_VIEW",
		"CONSUMABLE_RECALL", "SCALE_RULE_MANAGE", "SCALE_RULE_VIEW",
		"PATIENT_EDUCATION_MANAGE", "PATIENT_EDUCATION_VIEW",
	} {
		if !Allows(nurse, action) {
			t.Fatalf("nurse action %s was denied", action)
		}
	}
	if Allows(nurse, "ORDER_EXECUTE") || Allows(nurse, "SAFETY_EVENT_MANAGE") == false {
		t.Fatal("nurse duty boundary changed unexpectedly")
	}
	if !Allows(nurseHead, "SCALE_RULE_MANAGE") {
		t.Fatal("head nurse scale rule management was denied")
	}
	if !Allows(infection, "SAFETY_EVENT_REPORT") ||
		!Allows(infection, "OCCUPATIONAL_EXPOSURE_REPORT") {
		t.Fatal("infection control report action was denied")
	}
	if !Allows(lab, "CLINICAL_RESULT_PUBLISH") || !Allows(lab, "CLINICAL_REQUEST_EXECUTE") {
		t.Fatal("lab bridge actions were denied")
	}
}

func TestLabRoleUsesExplicitIntegrationCapabilities(t *testing.T) {
	lab := &mra.StaffCredentialDTO{StaffKind: "OTHER", JobRole: "LAB"}
	if !Allows(lab, "CLINICAL_REQUEST_EXECUTE") || !Allows(lab, "CLINICAL_RESULT_PUBLISH") {
		t.Fatal("lab integration role was denied")
	}
	if Allows(lab, "NURSING_TASK_EXECUTE") {
		t.Fatal("lab role received nursing authority")
	}
}
