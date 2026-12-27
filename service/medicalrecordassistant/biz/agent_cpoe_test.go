package biz

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
)

type agentCPOEStore struct {
	ClinicalWorkflowStore
	created []*mra.InpatientRecordDTO
}

func (s *agentCPOEStore) CreateInpatientRecord(
	_ context.Context, item *mra.InpatientRecordDTO,
	_, _, _, _ string,
) (*mra.InpatientRecordDTO, error) {
	copy := *item
	copy.Version = 1
	copy.Status = "SUBMITTED"
	s.created = append(s.created, &copy)
	return &copy, nil
}

func agentCPOEFixture() (*Service, *agentCPOEStore, *runtimeOrganizationStore) {
	clinical := &agentCPOEStore{}
	organization := &runtimeOrganizationStore{
		staff: map[string]*mra.StaffCredentialDTO{
			"DOC-ORDER-1": {
				StaffId: "DOC-ORDER-1", StaffKind: "DOCTOR",
				JobRole: "ATTENDING", Status: "ACTIVE",
				ValidFromMs: 1, ValidUntilMs: 100_000, Version: 3,
			},
		},
	}
	service := NewService(Dependencies{
		Clinical: clinical, Organization: organization,
		Encounters: &agentEncounterStore{encounters: map[string]*mra.EncounterDTO{
			"ENC-ORDER-1": {
				EncounterNo: "ENC-ORDER-1", PatientId: "P-ORDER-1",
				WardId: "WARD-ORDER-1", BedId: "BED-ORDER-1",
				Status: "IN_HOSPITAL", Version: 4,
			},
		}},
		Facilities: &agentFacilityStore{beds: map[string]*mra.BedDTO{
			"BED-ORDER-1": {
				BedId: "BED-ORDER-1", WardId: "WARD-ORDER-1",
				NurseStationId: "NS-ORDER-1",
			},
		}},
	})
	service.now = func() time.Time { return time.UnixMilli(10_000).UTC() }
	return service, clinical, organization
}

func TestConfirmedAgentCPOECreatesOnlyNonDrugOrderWithDoctorProvenance(t *testing.T) {
	service, clinical, _ := agentCPOEFixture()
	record, err := service.CreateAgentConfirmedOrder(
		t.Context(), AgentConfirmedOrderInput{
			DoctorID:             "DOC-ORDER-1",
			DoctorConfirmationID: "CONFIRM-DOCTOR-1",
			GovernanceID:         "GOV-1", EncounterNo: "ENC-ORDER-1",
			ExpectedVersion: 4, WardID: "WARD-ORDER-1",
			NurseStationID: "NS-ORDER-1", OrderType: "LAB",
			BusinessNo: "CBC-20261226", Priority: "NORMAL",
			ItemsJSON: `[{"code":"CBC"}]`, Reason: "术前常规检查",
			RequestID: "cpoe-approved-1",
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if record.ResourceType != "ORDER" || record.Status != "SUBMITTED" ||
		len(clinical.created) != 1 {
		t.Fatalf("record=%+v created=%d", record, len(clinical.created))
	}
	data := map[string]any{}
	if err := json.Unmarshal([]byte(record.DataJson), &data); err != nil {
		t.Fatal(err)
	}
	if data["doctor_confirmation_id"] != "CONFIRM-DOCTOR-1" ||
		data["agent_governance_id"] != "GOV-1" ||
		data["order_type"] != "LAB" {
		t.Fatalf("order provenance=%+v", data)
	}
}

func TestConfirmedAgentCPOEROllsBackBeforeWriteForMedicationOrStaleEncounter(t *testing.T) {
	service, clinical, _ := agentCPOEFixture()
	if _, err := service.CreateAgentConfirmedOrder(
		t.Context(), AgentConfirmedOrderInput{
			DoctorID: "DOC-ORDER-1", DoctorConfirmationID: "CONFIRM-1",
			GovernanceID: "GOV-1", EncounterNo: "ENC-ORDER-1",
			ExpectedVersion: 4, WardID: "WARD-ORDER-1",
			NurseStationID: "NS-ORDER-1",
			OrderType:      "MEDICATION_ORDER", BusinessNo: "MED-1",
			Priority: "NORMAL", ItemsJSON: `[{"drug_name":"A"}]`,
			Reason: "药品", RequestID: "cpoe-med-denied",
		},
	); err == nil {
		t.Fatal("medication order was accepted by the first controlled CPOE capability")
	}
	if _, err := service.CreateAgentConfirmedOrder(
		t.Context(), AgentConfirmedOrderInput{
			DoctorID: "DOC-ORDER-1", DoctorConfirmationID: "CONFIRM-1",
			GovernanceID: "GOV-1", EncounterNo: "ENC-ORDER-1",
			ExpectedVersion: 3, WardID: "WARD-ORDER-1",
			NurseStationID: "NS-ORDER-1", OrderType: "LAB",
			BusinessNo: "CBC-1", Priority: "NORMAL",
			ItemsJSON: `[{"code":"CBC"}]`, Reason: "复查",
			RequestID: "cpoe-stale-denied",
		},
	); err == nil {
		t.Fatal("stale encounter was accepted")
	}
	if len(clinical.created) != 0 {
		t.Fatalf("wrote %d orders for rejected requests", len(clinical.created))
	}
}
