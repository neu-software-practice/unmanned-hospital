package biz

import (
	"context"
	"errors"
	"testing"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type agentOrderPlannerStore struct {
	OrderTaskPlannerStore
	orders []*mra.InpatientRecordDTO
}

func (s *agentOrderPlannerStore) ListInpatientOrdersForTaskPlanning(
	context.Context,
) ([]*mra.InpatientRecordDTO, error) {
	return s.orders, nil
}

type agentEncounterStore struct {
	EncounterStore
	encounters map[string]*mra.EncounterDTO
}

func (s *agentEncounterStore) GetEncounter(
	_ context.Context, encounterNo string,
) (*mra.EncounterDTO, error) {
	item := s.encounters[encounterNo]
	if item == nil {
		return nil, errno.ErrNotFound
	}
	return item, nil
}

type agentFacilityStore struct {
	FacilityStore
	beds map[string]*mra.BedDTO
}

func (s *agentFacilityStore) GetBed(_ context.Context, id string) (*mra.BedDTO, error) {
	item := s.beds[id]
	if item == nil {
		return nil, errno.ErrNotFound
	}
	return item, nil
}

type agentOrganizationStore struct {
	OrganizationStore
	tasks       map[string]*mra.NursingTaskDTO
	createCount int
	authorized  bool
	lastWard    string
	lastAction  string
}

func (s *agentOrganizationStore) GetStaffAuthorization(
	_ context.Context, _, _, wardID, action string, _ int64,
) (bool, []string, *mra.StaffCredentialDTO, error) {
	s.lastWard, s.lastAction = wardID, action
	return s.authorized, []string{"test"}, &mra.StaffCredentialDTO{}, nil
}

func (s *agentOrganizationStore) ListNursingTasks(
	ctx context.Context, encounterNo, wardID, stationID, staffID, status, taskType string,
	limit, offset int32,
) ([]*mra.NursingTaskDTO, error) {
	out := make([]*mra.NursingTaskDTO, 0)
	for _, item := range s.tasks {
		if encounterNo != "" && item.EncounterNo != encounterNo {
			continue
		}
		if wardID != "" && item.WardId != wardID {
			continue
		}
		if stationID != "" && item.NurseStationId != stationID {
			continue
		}
		if staffID != "" && item.AssignedStaffId != staffID {
			continue
		}
		if status != "" && item.Status != status {
			continue
		}
		if taskType != "" && item.TaskType != taskType {
			continue
		}
		out = append(out, item)
	}
	return out, nil
}

func (s *agentOrganizationStore) CreateNursingTask(
	_ context.Context, item *mra.NursingTaskDTO, _, _ string,
) (*mra.NursingTaskDTO, error) {
	s.createCount++
	if existing := s.tasks[item.TaskId]; existing != nil {
		return existing, nil
	}
	copy := *item
	s.tasks[item.TaskId] = &copy
	return &copy, nil
}

func (s *agentOrganizationStore) GetNursingTask(
	_ context.Context, id string,
) (*mra.NursingTaskDTO, error) {
	item := s.tasks[id]
	if item == nil {
		return nil, errno.ErrNotFound
	}
	copy := *item
	return &copy, nil
}

func agentCareServiceFixture(t *testing.T) (*Service, *agentOrganizationStore, *agentOrderPlannerStore) {
	t.Helper()
	order := &mra.InpatientRecordDTO{
		RecordId: "ORD-1", ResourceType: "ORDER", EncounterNo: "ENC-1",
		PatientId: "P1", WardId: "WARD-1", Status: "SUBMITTED", Version: 2,
		Priority: "NORMAL", EffectiveAtMs: 1_000, CreatedAtMs: 1_000,
		DataJson: `{"interval_minutes":480,"frequency":"TID"}`,
	}
	orders := &agentOrderPlannerStore{orders: []*mra.InpatientRecordDTO{order}}
	org := &agentOrganizationStore{tasks: map[string]*mra.NursingTaskDTO{}, authorized: true}
	service := NewService(Dependencies{
		OrderTaskPlanner: orders,
		Organization:     org,
		Encounters: &agentEncounterStore{encounters: map[string]*mra.EncounterDTO{
			"ENC-1": {
				EncounterNo: "ENC-1", PatientId: "P1", WardId: "WARD-1",
				BedId: "BED-1", Status: "IN_HOSPITAL", Version: 3,
			},
		}},
		Facilities: &agentFacilityStore{beds: map[string]*mra.BedDTO{
			"BED-1": {BedId: "BED-1", WardId: "WARD-1", NurseStationId: "NS-1"},
		}},
	})
	return service, org, orders
}

func TestAgentCareTaskCreationIsIdempotentAndUsesAuthoritativeOrder(t *testing.T) {
	service, org, _ := agentCareServiceFixture(t)
	input := AgentCareTaskInput{
		OrderRecordID: "ORD-1", OrderVersion: 2, AssignedStaffID: "NURSE-1",
		WardID: "WARD-1", NurseStationID: "NS-1", AuthorizationID: "AUTH-1",
		RequestID: "AUTH-1:ORD-1:2",
	}
	first, err := service.CreateAgentCareTask(t.Context(), input)
	if err != nil {
		t.Fatal(err)
	}
	second, err := service.CreateAgentCareTask(t.Context(), input)
	if err != nil {
		t.Fatal(err)
	}
	if first.TaskId == "" || first.TaskId != second.TaskId {
		t.Fatalf("task ids first=%q second=%q", first.TaskId, second.TaskId)
	}
	if org.createCount != 1 {
		t.Fatalf("CreateNursingTask calls = %d, want 1", org.createCount)
	}
	if first.SourceType != "INPATIENT_ORDER" || first.SourceId != "ORD-1" ||
		first.SourceVersion != 2 || first.AssignedStaffId != "NURSE-1" ||
		org.lastWard != "WARD-1" || org.lastAction != "NURSING_TASK_EXECUTE" {
		t.Fatalf("created task=%+v staff check ward=%s action=%s",
			first, org.lastWard, org.lastAction)
	}
	readback, err := org.GetNursingTask(t.Context(), first.TaskId)
	if err != nil || readback.SourceId != first.SourceId {
		t.Fatalf("authoritative readback=%+v err=%v", readback, err)
	}
}

func TestAgentCareTaskRejectsStaleOrderVersionBeforeWriting(t *testing.T) {
	service, org, _ := agentCareServiceFixture(t)
	_, err := service.CreateAgentCareTask(t.Context(), AgentCareTaskInput{
		OrderRecordID: "ORD-1", OrderVersion: 1, AssignedStaffID: "NURSE-1",
		WardID: "WARD-1", NurseStationID: "NS-1", AuthorizationID: "AUTH-1",
		RequestID: "AUTH-1:ORD-1:1",
	})
	if !errors.Is(err, errno.ErrSessionBusy) {
		t.Fatalf("stale order error = %v, want ErrSessionBusy", err)
	}
	if org.createCount != 0 {
		t.Fatalf("CreateNursingTask calls = %d, want 0", org.createCount)
	}
}

func TestEligibleAgentCareOrdersExcludeAlreadyCreatedTask(t *testing.T) {
	service, _, _ := agentCareServiceFixture(t)
	scope := AgentCareScope{
		WardID: "WARD-1", NurseStationID: "NS-1", AssignedStaffID: "NURSE-1", Limit: 10,
	}
	eligible, err := service.ListEligibleAgentCareOrders(t.Context(), scope)
	if err != nil {
		t.Fatal(err)
	}
	if len(eligible) != 1 || eligible[0].RecordID != "ORD-1" {
		t.Fatalf("eligible orders=%+v", eligible)
	}
	if _, err := service.CreateAgentCareTask(t.Context(), AgentCareTaskInput{
		OrderRecordID: "ORD-1", OrderVersion: 2, AssignedStaffID: "NURSE-1",
		WardID: "WARD-1", NurseStationID: "NS-1", AuthorizationID: "AUTH-1",
		RequestID: "AUTH-1:ORD-1:2",
	}); err != nil {
		t.Fatal(err)
	}
	eligible, err = service.ListEligibleAgentCareOrders(t.Context(), scope)
	if err != nil {
		t.Fatal(err)
	}
	if len(eligible) != 0 {
		t.Fatalf("orders after task creation=%+v, want none", eligible)
	}
}
