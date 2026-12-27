package biz

import (
	"context"
	"testing"
	"time"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type orderTaskPlannerStub struct {
	orders []*mra.InpatientRecordDTO
}

func (s orderTaskPlannerStub) ListInpatientOrdersForTaskPlanning(
	context.Context,
) ([]*mra.InpatientRecordDTO, error) {
	return s.orders, nil
}

type orderTaskFacilityStub struct {
	FacilityStore
	bed *mra.BedDTO
}

func (s orderTaskFacilityStub) GetBed(context.Context, string) (*mra.BedDTO, error) {
	return s.bed, nil
}

type orderTaskOrganizationStub struct {
	OrganizationStore
	created []*mra.NursingTaskDTO
}

func (orderTaskOrganizationStub) GetNursingTask(
	context.Context, string,
) (*mra.NursingTaskDTO, error) {
	return nil, errno.ErrNotFound
}

func (s *orderTaskOrganizationStub) CreateNursingTask(
	_ context.Context, task *mra.NursingTaskDTO, _, _ string,
) (*mra.NursingTaskDTO, error) {
	copyTask := *task
	s.created = append(s.created, &copyTask)
	return &copyTask, nil
}

func TestOrderTaskWorkerSchedulesStandardMedicationFrequency(t *testing.T) {
	organization := &orderTaskOrganizationStub{}
	service := NewService(Dependencies{
		OrderTaskPlanner: orderTaskPlannerStub{
			orders: []*mra.InpatientRecordDTO{{
				RecordId: "ORDER_QD", ResourceType: "MEDICATION_ORDER",
				BusinessNo: "MO_QD", EncounterNo: "ENC_1",
				Status: "EXECUTING", Version: 3,
				EffectiveAtMs: time.Date(2026, 12, 25, 8, 0, 0, 0,
					time.FixedZone("Asia/Shanghai", 8*60*60)).UnixMilli(),
				DataJson: `{"drug_name":"氨氯地平片","frequency":"QD"}`,
			}},
		},
		Encounters: &patientEncounterStore{encounter: &mra.EncounterDTO{
			EncounterNo: "ENC_1", PatientId: "P1", WardId: "WARD_1", BedId: "BED_1",
		}},
		Facilities: orderTaskFacilityStub{bed: &mra.BedDTO{
			BedId: "BED_1", NurseStationId: "NS_1",
		}},
		Organization: organization,
	})
	service.now = func() time.Time {
		return time.Date(2026, 12, 25, 9, 30, 0, 0,
			time.FixedZone("Asia/Shanghai", 8*60*60))
	}

	created, err := service.RunInpatientOrderTaskPlanningOnce(t.Context())
	if err != nil || !created {
		t.Fatalf("created=%v err=%v", created, err)
	}
	if len(organization.created) != 1 ||
		organization.created[0].TaskType != "ORDER_EXECUTION" ||
		organization.created[0].EncounterNo != "ENC_1" ||
		organization.created[0].NurseStationId != "NS_1" ||
		organization.created[0].SourceType != "INPATIENT_ORDER" ||
		organization.created[0].SourceId != "ORDER_QD" ||
		organization.created[0].SourceVersion != 3 {
		t.Fatalf("scheduled tasks=%+v", organization.created)
	}
}

func TestOrderTaskIntervalMinutesMapsClinicalFrequencies(t *testing.T) {
	for _, tc := range []struct {
		frequency string
		want      int64
	}{
		{"QD", 1440},
		{"BID", 720},
		{"TID", 480},
		{"QID", 360},
		{"Q8H", 480},
		{"Q12H", 720},
		{"每日两次", 720},
		{"PRN", 0},
	} {
		if got := orderTaskIntervalMinutes(map[string]any{
			"frequency": tc.frequency,
		}); got != tc.want {
			t.Errorf("frequency %q => %d, want %d", tc.frequency, got, tc.want)
		}
	}
}
