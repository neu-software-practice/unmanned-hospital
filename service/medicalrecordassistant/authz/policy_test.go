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

func TestLabRoleUsesExplicitIntegrationCapabilities(t *testing.T) {
	lab := &mra.StaffCredentialDTO{StaffKind: "OTHER", JobRole: "LAB"}
	if !Allows(lab, "CLINICAL_REQUEST_EXECUTE") || !Allows(lab, "CLINICAL_RESULT_PUBLISH") {
		t.Fatal("lab integration role was denied")
	}
	if Allows(lab, "NURSING_TASK_EXECUTE") {
		t.Fatal("lab role received nursing authority")
	}
}
