package biz

import (
	"context"
	"sort"
	"testing"
	"time"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
)

type agentOperationOrganizationStore struct {
	OrganizationStore
	tasks       map[string]*mra.NursingTaskDTO
	credentials map[string]*mra.StaffCredentialDTO
	assignCount int
}

func (s *agentOperationOrganizationStore) GetNursingTask(
	_ context.Context, taskID string,
) (*mra.NursingTaskDTO, error) {
	task := s.tasks[taskID]
	if task == nil {
		return nil, ErrNotFoundForAgentOperationTest
	}
	copy := *task
	return &copy, nil
}

func (s *agentOperationOrganizationStore) GetStaffAuthorization(
	_ context.Context, staffID, staffKind, wardID, action string, atMS int64,
) (bool, []string, *mra.StaffCredentialDTO, error) {
	credential := s.credentials[staffID]
	allowed := credential != nil && credential.StaffKind == staffKind &&
		credential.Status == "ACTIVE" && credential.ValidFromMs <= atMS &&
		(credential.ValidUntilMs == 0 || credential.ValidUntilMs > atMS)
	return allowed, []string{"test"}, credential, nil
}

func (s *agentOperationOrganizationStore) AssignNursingTask(
	_ context.Context, taskID, assignedStaffID string, expectedVersion int64,
	_, _, _ string,
) (*mra.NursingTaskDTO, error) {
	s.assignCount++
	task := s.tasks[taskID]
	task.AssignedStaffId = assignedStaffID
	task.Version = expectedVersion + 1
	copy := *task
	return &copy, nil
}

func (s *agentOperationOrganizationStore) CompleteNursingTask(
	_ context.Context, taskID, outcome, resultJSON string, abnormal,
	doubleCheckRequired bool, checkerStaffID string, expectedVersion int64,
	_, _, _ string,
) (*mra.NursingTaskDTO, error) {
	task := s.tasks[taskID]
	task.Status = outcome
	task.ResultJson = resultJSON
	task.Abnormal = abnormal
	task.DoubleCheckRequired = doubleCheckRequired
	task.CheckerStaffId = checkerStaffID
	task.Version = expectedVersion + 1
	copy := *task
	return &copy, nil
}

func (s *agentOperationOrganizationStore) UpdateNursingTaskPriority(
	_ context.Context, taskID, priority string, expectedVersion int64,
	_, _, _ string,
) (*mra.NursingTaskDTO, error) {
	task := s.tasks[taskID]
	task.Priority = priority
	task.Version = expectedVersion + 1
	copy := *task
	return &copy, nil
}

func (s *agentOperationOrganizationStore) RescheduleAgentNursingStation(
	_ context.Context, wardID, nurseStationID string,
	items []AgentNursingTaskRescheduleItem,
	_, _, _, _ string,
) ([]*mra.NursingTaskDTO, error) {
	out := make([]*mra.NursingTaskDTO, 0, len(items))
	for _, item := range items {
		task := s.tasks[item.TaskID]
		if task.WardId != wardID || task.NurseStationId != nurseStationID {
			continue
		}
		task.AssignedStaffId = item.AssignedStaffID
		task.Priority = item.Priority
		task.DueAtMs = item.DueAtMS
		task.Version = item.ExpectedVersion + 1
		copy := *task
		out = append(out, &copy)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].TaskId < out[j].TaskId })
	return out, nil
}

var ErrNotFoundForAgentOperationTest = errnoForAgentTest("not found")

type errnoForAgentTest string

func (e errnoForAgentTest) Error() string { return string(e) }

func agentOperationFixture() (*Service, *agentOperationOrganizationStore) {
	store := &agentOperationOrganizationStore{
		tasks: map[string]*mra.NursingTaskDTO{
			"NTASK-1": {
				TaskId: "NTASK-1", EncounterNo: "ENC-1", PatientId: "P1",
				WardId: "WARD-1", NurseStationId: "NS-1",
				Priority: "NORMAL", Status: "PENDING",
				AssignedStaffId: "NURSE-1", Version: 2,
			},
		},
		credentials: map[string]*mra.StaffCredentialDTO{
			"NURSE-1": {
				StaffId: "NURSE-1", StaffKind: "NURSE", JobRole: "RN",
				NursingLevel: "N2", ProfessionalTitle: "护师", Status: "ACTIVE",
				ValidFromMs: 1, ValidUntilMs: 100_000, Version: 2,
			},
			"NURSE-2": {
				StaffId: "NURSE-2", StaffKind: "NURSE", JobRole: "RN",
				NursingLevel: "N2", ProfessionalTitle: "护师", Status: "ACTIVE",
				ValidFromMs: 1, ValidUntilMs: 100_000, Version: 3,
			},
		},
	}
	service := NewService(Dependencies{Organization: store})
	service.now = func() time.Time { return time.UnixMilli(10_000).UTC() }
	return service, store
}

func TestReassignAgentNursingTaskRequiresEquivalentCurrentQualifications(t *testing.T) {
	service, store := agentOperationFixture()
	task, err := service.ReassignAgentNursingTask(
		t.Context(), AgentNursingTaskReassignInput{
			TaskID: "NTASK-1", ExpectedVersion: 2,
			AssignedStaffID: "NURSE-2", WardID: "WARD-1",
			NurseStationID: "NS-1", AuthorizationID: "AUTH-1",
			Reason: "负荷调整", RequestID: "reassign-1", AtMS: 10_000,
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if task.AssignedStaffId != "NURSE-2" || task.Version != 3 ||
		store.assignCount != 1 {
		t.Fatalf("task=%+v assign calls=%d", task, store.assignCount)
	}
	store.credentials["NURSE-2"].NursingLevel = "N1"
	store.tasks["NTASK-1"].AssignedStaffId = "NURSE-1"
	store.tasks["NTASK-1"].Version = 3
	if _, err := service.ReassignAgentNursingTask(
		t.Context(), AgentNursingTaskReassignInput{
			TaskID: "NTASK-1", ExpectedVersion: 3,
			AssignedStaffID: "NURSE-2", WardID: "WARD-1",
			NurseStationID: "NS-1", AuthorizationID: "AUTH-1",
			Reason: "降级资质尝试", RequestID: "reassign-2", AtMS: 10_000,
		},
	); err == nil {
		t.Fatal("lower qualification target was accepted")
	}
}

func TestCancelAgentNursingTaskOnlyAcceptsUnstartedTask(t *testing.T) {
	service, store := agentOperationFixture()
	store.tasks["NTASK-1"].Status = "IN_PROGRESS"
	if _, err := service.CancelAgentNursingTask(
		t.Context(), AgentNursingTaskCancelInput{
			TaskID: "NTASK-1", ExpectedVersion: 2,
			WardID: "WARD-1", NurseStationID: "NS-1",
			AuthorizationID: "AUTH-1", Reason: "取消", RequestID: "cancel-1",
			AtMS: 10_000,
		},
	); err == nil {
		t.Fatal("started task was cancelled by agent")
	}
}

func TestUpdateAgentNursingTaskPriorityRejectsRescueEscalation(t *testing.T) {
	service, _ := agentOperationFixture()
	if _, err := service.UpdateAgentNursingTaskPriority(
		t.Context(), AgentNursingTaskPriorityInput{
			TaskID: "NTASK-1", ExpectedVersion: 2, Priority: "RESCUE",
			WardID: "WARD-1", NurseStationID: "NS-1",
			AuthorizationID: "AUTH-1", Reason: "升级",
			RequestID: "priority-rescue", AtMS: 10_000,
		},
	); err == nil {
		t.Fatal("agent escalated a task to rescue priority")
	}
	task, err := service.UpdateAgentNursingTaskPriority(
		t.Context(), AgentNursingTaskPriorityInput{
			TaskID: "NTASK-1", ExpectedVersion: 2, Priority: "URGENT",
			WardID: "WARD-1", NurseStationID: "NS-1",
			AuthorizationID: "AUTH-1", Reason: "期限临近",
			RequestID: "priority-urgent", AtMS: 10_000,
		},
	)
	if err != nil || task.Priority != "URGENT" || task.Version != 3 {
		t.Fatalf("task=%+v err=%v", task, err)
	}
}

func TestAgentStationRescheduleUsesOneScopedPlanAndQualifiedStaff(t *testing.T) {
	service, _ := agentOperationFixture()
	tasks, err := service.RescheduleAgentNursingStation(
		t.Context(), AgentNursingStationRescheduleInput{
			WardID: "WARD-1", NurseStationID: "NS-1",
			PlanHash: "station-plan-hash",
			Tasks: []AgentNursingTaskRescheduleItem{{
				TaskID: "NTASK-1", ExpectedVersion: 2,
				AssignedStaffID: "NURSE-2", Priority: "URGENT",
				DueAtMS: 20_000,
			}},
			AuthorizationID: "AUTH-1", Reason: "整站重排",
			RequestID: "station-reschedule-1", AtMS: 10_000,
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(tasks) != 1 || tasks[0].AssignedStaffId != "NURSE-2" ||
		tasks[0].Priority != "URGENT" || tasks[0].Version != 3 {
		t.Fatalf("rescheduled tasks = %+v", tasks)
	}
}
