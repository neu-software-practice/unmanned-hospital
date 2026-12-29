package idgen

import (
	"regexp"
	"strings"
	"testing"
)

func TestFormats(t *testing.T) {
	for prefix, generate := range map[string]func() string{
		"P": NewPatientID, "DOC_": NewDoctorID, "SES_": NewSessionID, "RX_": NewPrescriptionID, "ORD_": NewOrderNo, "EVT_": NewEventID, "RPT_": NewReportID, "IMG_": NewMediaID, "LDG_": NewLedgerID, "WDR_": NewWithdrawID,
		"CASE_": NewCaseNo, "IMP_": NewImportCandidateID, "WARD_": NewWardID, "BED_": NewBedID, "ENC_": NewEncounterNo, "EVT_ENC_": NewEncounterEventID,
		"CARE_": NewCareSourceID, "TASK_": NewCareTaskID, "AUD_": NewAuditID,
	} {
		id := generate()
		if !strings.HasPrefix(id, prefix) || len(id) > 64 || generate() == id {
			t.Fatal(id)
		}
	}
	if !regexp.MustCompile("^PICK-[A-Z0-9]{6}$").MatchString(NewPickupCode()) {
		t.Fatal("invalid pickup code")
	}
}
