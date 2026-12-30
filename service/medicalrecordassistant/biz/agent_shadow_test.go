package biz

import (
	"context"
	"slices"
	"testing"
	"time"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
)

type shadowClinicalStore struct {
	ClinicalWorkflowStore
	records []*mra.InpatientRecordDTO
}

func (s *shadowClinicalStore) ListInpatientRecords(
	context.Context, string, string, string, string, string, int32, int32,
) ([]*mra.InpatientRecordDTO, error) {
	return s.records, nil
}

func shadowCPOEServiceFixture() *Service {
	return NewService(Dependencies{
		Encounters: &agentEncounterStore{encounters: map[string]*mra.EncounterDTO{
			"ENC-SHADOW": {
				EncounterNo: "ENC-SHADOW", PatientId: "P-SHADOW",
				WardId: "WARD-SHADOW", BedId: "BED-SHADOW",
				Status: "IN_HOSPITAL", Version: 4,
			},
		}},
		Facilities: &agentFacilityStore{beds: map[string]*mra.BedDTO{
			"BED-SHADOW": {
				BedId: "BED-SHADOW", WardId: "WARD-SHADOW",
				NurseStationId: "NS-SHADOW", Status: "OCCUPIED",
			},
		}},
		Organization: &runtimeOrganizationStore{
			staff: map[string]*mra.StaffCredentialDTO{
				"DOC-SHADOW": {
					StaffId: "DOC-SHADOW", StaffKind: "DOCTOR",
					JobRole: "ATTENDING", Status: "ACTIVE",
					ValidFromMs: 1, ValidUntilMs: 100_000, Version: 2,
				},
			},
		},
		Clinical: &shadowClinicalStore{},
	})
}

func TestCPOEShadowPrecheckReturnsEligibilityWithoutWriting(t *testing.T) {
	service := shadowCPOEServiceFixture()
	service.now = func() time.Time { return time.UnixMilli(10_000).UTC() }
	result, err := service.PrecheckAgentShadow(
		t.Context(), AgentShadowPrecheckInput{
			CapabilityID: "shadow.inpatient.cpoe.precheck",
			WardID:       "WARD-SHADOW", NurseStationID: "NS-SHADOW",
			EncounterNo: "ENC-SHADOW", ExpectedVersion: 4,
			AtMS: 10_000,
			ProposalJSON: `{"doctor_id":"DOC-SHADOW","order_type":"LAB",` +
				`"business_no":"CBC-20261226","priority":"NORMAL",` +
				`"items":[{"code":"CBC"}],"reason":"术前常规检查"}`,
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Eligible || len(result.Blockers) != 0 ||
		result.WritesAuthorized || !result.Shadow ||
		result.ObjectType != "encounter" ||
		result.ObjectVersion != 4 {
		t.Fatalf("shadow result = %+v", result)
	}
}

func TestCPOEShadowPrecheckBlocksMedicationAndStaleEncounter(t *testing.T) {
	service := shadowCPOEServiceFixture()
	service.now = func() time.Time { return time.UnixMilli(10_000).UTC() }
	result, err := service.PrecheckAgentShadow(
		t.Context(), AgentShadowPrecheckInput{
			CapabilityID: "shadow.inpatient.cpoe.precheck",
			WardID:       "WARD-SHADOW", NurseStationID: "NS-SHADOW",
			EncounterNo: "ENC-SHADOW", ExpectedVersion: 3,
			AtMS: 10_000,
			ProposalJSON: `{"doctor_id":"DOC-SHADOW",` +
				`"order_type":"MEDICATION_ORDER","items":[],"reason":"药品"}`,
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if result.Eligible ||
		!slices.Contains(result.Blockers, "ENCOUNTER_VERSION_CONFLICT") ||
		!slices.Contains(result.Blockers, "MEDICATION_NOT_ALLOWED_IN_NONDRUG_PILOT") ||
		!slices.Contains(result.Blockers, "ORDER_ITEMS_REQUIRED") ||
		result.WritesAuthorized {
		t.Fatalf("blocked shadow result = %+v", result)
	}
}

func TestNursingAdministrationShadowPrecheckUsesNursingExecutionAuthority(t *testing.T) {
	service := NewService(Dependencies{Organization: &runtimeOrganizationStore{
		staff: map[string]*mra.StaffCredentialDTO{
			"NURSE-SHADOW": {
				StaffId: "NURSE-SHADOW", StaffKind: "NURSE",
				JobRole: "RESPONSIBLE_NURSE", Status: "ACTIVE",
			},
		},
		tasks: map[string]*mra.NursingTaskDTO{
			"TASK-SHADOW": {
				TaskId: "TASK-SHADOW", WardId: "WARD-SHADOW",
				NurseStationId: "NS-SHADOW", AssignedStaffId: "NURSE-SHADOW",
				Status: "PENDING", Version: 3,
			},
		},
		authorizedActions: []string{"NURSING_TASK_EXECUTE"},
	}})
	result, err := service.PrecheckAgentShadow(
		t.Context(), AgentShadowPrecheckInput{
			CapabilityID: "shadow.inpatient.medication.administration.precheck",
			WardID:       "WARD-SHADOW", NurseStationID: "NS-SHADOW",
			TargetID: "TASK-SHADOW", ExpectedVersion: 3, AtMS: 10_000,
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(result.Blockers, "ASSIGNED_NURSE_NOT_AUTHORIZED") ||
		!slices.Contains(result.Blockers, "LICENSED_NURSE_CONFIRMATION_REQUIRED") {
		t.Fatalf("nursing shadow blockers=%v", result.Blockers)
	}
}
