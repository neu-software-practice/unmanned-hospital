package idgen

import "crypto/rand"

func NewPatientID() string      { return "P" + rand.Text() }
func NewDoctorID() string       { return "DOC_" + rand.Text() }
func NewSessionID() string      { return "SES_" + rand.Text() }
func NewPrescriptionID() string { return "RX_" + rand.Text() }
func NewOrderNo() string        { return "ORD_" + rand.Text() }
func NewEventID() string        { return "EVT_" + rand.Text() }
func NewReportID() string       { return "RPT_" + rand.Text() }
func NewMediaID() string        { return "IMG_" + rand.Text() }
func NewLedgerID() string       { return "LDG_" + rand.Text() }
func NewWithdrawID() string     { return "WDR_" + rand.Text() }
func NewCaseNo() string         { return "CASE_" + rand.Text() }
func NewImportCandidateID() string {
	return "IMP_" + rand.Text()
}
func NewWardID() string      { return "WARD_" + rand.Text() }
func NewBedID() string       { return "BED_" + rand.Text() }
func NewEncounterNo() string { return "ENC_" + rand.Text() }
func NewEncounterEventID() string {
	return "EVT_ENC_" + rand.Text()
}
func NewCareSourceID() string { return "CARE_" + rand.Text() }
func NewCareTaskID() string   { return "TASK_" + rand.Text() }
func NewAuditID() string      { return "AUD_" + rand.Text() }

// NewPickupCode generates a short code. Retry on a pickup_code unique-key conflict.
func NewPickupCode() string { return "PICK-" + rand.Text()[:6] }
