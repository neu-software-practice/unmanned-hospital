package biz

import (
	"context"
	"testing"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
)

type runtimeFacilityStore struct {
	FacilityStore
	beds []*mra.BedDTO
}

func (s *runtimeFacilityStore) ListBeds(
	_ context.Context, wardID, status string, _, _ int32,
) ([]*mra.BedDTO, error) {
	out := make([]*mra.BedDTO, 0)
	for _, bed := range s.beds {
		if wardID != "" && bed.WardId != wardID {
			continue
		}
		if status != "" && bed.Status != status {
			continue
		}
		out = append(out, bed)
	}
	return out, nil
}

type runtimeTaskLoadStore struct {
	AgentRuntimeStore
	loads []*AgentNursingTaskLoad
}

func (s *runtimeTaskLoadStore) ListAgentNursingTaskLoad(
	context.Context, string, string, string, int64, int32,
) ([]*AgentNursingTaskLoad, error) {
	return s.loads, nil
}

type runtimeWorkloadStore struct {
	WorkloadStore
	rows []*mra.InpatientWorkloadRowDTO
}

type runtimeOrganizationStore struct {
	OrganizationStore
	shifts            []*mra.WardShiftDTO
	coverages         []*mra.CoverageAssignmentDTO
	staff             map[string]*mra.StaffCredentialDTO
	tasks             map[string]*mra.NursingTaskDTO
	authorizedActions []string
}

func (s *runtimeOrganizationStore) GetNursingTask(
	_ context.Context, taskID string,
) (*mra.NursingTaskDTO, error) {
	return s.tasks[taskID], nil
}

func (s *runtimeOrganizationStore) ListWardShifts(
	context.Context, string, string, int64, int64, int32, int32,
) ([]*mra.WardShiftDTO, error) {
	return s.shifts, nil
}

func (s *runtimeOrganizationStore) ListCoverageAssignments(
	context.Context, string, string, string, int32, int32,
) ([]*mra.CoverageAssignmentDTO, error) {
	return s.coverages, nil
}

func (s *runtimeOrganizationStore) GetStaffAuthorization(
	_ context.Context, staffID, _, _, action string, _ int64,
) (bool, []string, *mra.StaffCredentialDTO, error) {
	credential := s.staff[staffID]
	if credential == nil {
		return false, []string{"missing"}, nil, nil
	}
	if len(s.authorizedActions) > 0 {
		allowed := false
		for _, candidate := range s.authorizedActions {
			if candidate == action {
				allowed = true
				break
			}
		}
		if !allowed {
			return false, []string{"action_not_permitted"}, credential, nil
		}
	}
	return true, []string{"active"}, credential, nil
}

func (s *runtimeWorkloadStore) QueryInpatientWorkload(
	context.Context, int64, int64, string, string, string, int32, int32,
) ([]*mra.InpatientWorkloadRowDTO, int64, error) {
	return s.rows, 7, nil
}

func TestAgentBedCandidatesAreStationIsolatedAndExposeAuthoritativeVersions(t *testing.T) {
	service := NewService(Dependencies{Facilities: &runtimeFacilityStore{
		beds: []*mra.BedDTO{
			{
				BedId: "BED-1", WardId: "WARD-1", NurseStationId: "NS-1",
				Status: "AVAILABLE", BedClass: "STANDARD", IsolationKind: "NONE",
				AllowedGender: "ANY", Version: 4, UpdatedAtMs: 1_000,
			},
			{
				BedId: "BED-2", WardId: "WARD-1", NurseStationId: "NS-2",
				Status: "AVAILABLE", BedClass: "STANDARD", Version: 2,
			},
		},
	}})
	beds, err := service.ListAgentBedCandidates(t.Context(), AgentBedQuery{
		AgentRuntimeScope: AgentRuntimeScope{
			WardID: "WARD-1", NurseStationID: "NS-1",
		},
		Status: "AVAILABLE", Limit: 20,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(beds) != 1 || beds[0].BedID != "BED-1" ||
		beds[0].NurseStationID != "NS-1" || beds[0].Version != 4 {
		t.Fatalf("bed candidates = %+v", beds)
	}
}

func TestAgentTaskLoadRejectsRowsFromAnotherNurseStation(t *testing.T) {
	service := NewService(Dependencies{AgentRuntime: &runtimeTaskLoadStore{
		loads: []*AgentNursingTaskLoad{
			{
				WardID: "WARD-1", NurseStationID: "NS-1",
				AssignedStaffID: "NURSE-1", Status: "PENDING",
				Count: 3, OverdueCount: 1, Version: 8,
			},
			{
				WardID: "WARD-1", NurseStationID: "NS-2",
				AssignedStaffID: "NURSE-2", Status: "PENDING",
				Count: 9, Version: 2,
			},
		},
	}})
	loads, err := service.ListAgentNursingTaskLoad(t.Context(), AgentTaskLoadQuery{
		AgentRuntimeScope: AgentRuntimeScope{
			WardID: "WARD-1", NurseStationID: "NS-1",
		},
		AtMS: 10_000, Limit: 20,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(loads) != 1 || loads[0].NurseStationID != "NS-1" ||
		loads[0].Count != 3 || loads[0].OverdueCount != 1 {
		t.Fatalf("task loads = %+v", loads)
	}
}

func TestAgentWorkloadReturnsOnlyStationScopedAggregateWithoutSourceIds(t *testing.T) {
	service := NewService(Dependencies{Workload: &runtimeWorkloadStore{
		rows: []*mra.InpatientWorkloadRowDTO{
			{
				StaffId: "NURSE-1", Role: "NURSE", WardId: "WARD-1",
				NurseStationId: "NS-1", ShiftType: "DAY", Metric: "TASK:ORDER_EXECUTION",
				Dataset: "REAL", EventCount: 4, TotalMinutes: 30,
				SourceIds: []string{"PATIENT-SECRET-1", "TASK-1"},
			},
			{
				StaffId: "NURSE-2", Role: "NURSE", WardId: "WARD-1",
				NurseStationId: "NS-2", ShiftType: "DAY", Metric: "TASK:ORDER_EXECUTION",
				Dataset: "REAL", EventCount: 8,
			},
		},
	}})
	result, err := service.QueryAgentWorkloadAggregate(
		t.Context(), AgentWorkloadQuery{
			AgentRuntimeScope: AgentRuntimeScope{
				WardID: "WARD-1", NurseStationID: "NS-1",
			},
			FromMS: 1_000, ToMS: 10_000, Limit: 20,
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if result.CalculatedAtMS <= 0 || result.SourceEventCount != 4 ||
		len(result.Rows) != 1 || result.Rows[0].StaffID != "NURSE-1" ||
		result.Rows[0].EventCount != 4 {
		t.Fatalf("workload aggregate = %+v", result)
	}
	if result.Rows[0].SourceIDs != nil {
		t.Fatalf("workload aggregate leaked source ids: %+v", result.Rows[0])
	}
}

func TestAgentNurseAvailabilityKeepsOnlyAuthorizedStationCoverageAndMinimalFields(t *testing.T) {
	organization := &runtimeOrganizationStore{
		shifts: []*mra.WardShiftDTO{{
			ShiftId: "SHIFT-1", WardId: "WARD-1", ShiftType: "DAY",
			PrimaryStaffId: "NURSE-1", StartsAtMs: 1, EndsAtMs: 100_000,
			Status: "PUBLISHED", Version: 3,
		}},
		coverages: []*mra.CoverageAssignmentDTO{
			{
				CoverageId: "COV-1", StaffId: "NURSE-1", StaffKind: "NURSE",
				WardId: "WARD-1", NurseStationId: "NS-1", CoverageRole: "PRIMARY",
				Scopes: []string{"NURSING_TASK_EXECUTE"}, ValidFromMs: 1,
				ValidUntilMs: 100_000, Status: "ACTIVE", Version: 2,
			},
			{
				CoverageId: "COV-2", StaffId: "NURSE-2", StaffKind: "NURSE",
				WardId: "WARD-1", NurseStationId: "NS-2", CoverageRole: "PRIMARY",
				Scopes: []string{"NURSING_TASK_EXECUTE"}, ValidFromMs: 1,
				ValidUntilMs: 100_000, Status: "ACTIVE", Version: 1,
			},
		},
		staff: map[string]*mra.StaffCredentialDTO{
			"NURSE-1": {
				CredentialId: "CRED-1", StaffId: "NURSE-1", StaffKind: "NURSE",
				JobRole: "REGISTERED_NURSE", ProfessionalTitle: "护师",
				NursingLevel: "N2", Status: "ACTIVE", ValidFromMs: 1,
				ValidUntilMs: 100_000, Version: 5,
			},
			"NURSE-2": {
				CredentialId: "CRED-2", StaffId: "NURSE-2", StaffKind: "NURSE",
				Status: "ACTIVE", Version: 1,
			},
		},
	}
	loads := &runtimeTaskLoadStore{loads: []*AgentNursingTaskLoad{{
		WardID: "WARD-1", NurseStationID: "NS-1",
		AssignedStaffID: "NURSE-1", Status: "PENDING",
		Count: 2, OverdueCount: 1, Version: 4,
	}}}
	service := NewService(Dependencies{
		Organization: organization, AgentRuntime: loads,
	})
	staff, err := service.ListAgentNurseAvailability(t.Context(), AgentNurseAvailabilityQuery{
		AgentRuntimeScope: AgentRuntimeScope{
			WardID: "WARD-1", NurseStationID: "NS-1",
		},
		AtMS: 10_000, Limit: 20,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(staff) != 1 || staff[0].StaffID != "NURSE-1" ||
		staff[0].CredentialVersion != 5 || staff[0].PendingTaskCount != 2 ||
		staff[0].OverdueTaskCount != 1 {
		t.Fatalf("nurse availability = %+v", staff)
	}
}

func TestGetAgentNursingTaskRejectsTaskOutsideAuthorizedStation(t *testing.T) {
	service := NewService(Dependencies{Organization: &runtimeOrganizationStore{
		tasks: map[string]*mra.NursingTaskDTO{
			"TASK-SAME": {
				TaskId: "TASK-SAME", WardId: "WARD-1",
				NurseStationId: "NS-1", Version: 3,
			},
			"TASK-OTHER": {
				TaskId: "TASK-OTHER", WardId: "WARD-1",
				NurseStationId: "NS-2", Version: 2,
			},
		},
	}})
	task, err := service.GetAgentNursingTask(t.Context(), AgentRuntimeScope{
		WardID: "WARD-1", NurseStationID: "NS-1",
	}, "TASK-SAME")
	if err != nil || task == nil || task.Version != 3 {
		t.Fatalf("task=%+v err=%v", task, err)
	}
	if _, err := service.GetAgentNursingTask(t.Context(), AgentRuntimeScope{
		WardID: "WARD-1", NurseStationID: "NS-1",
	}, "TASK-OTHER"); err == nil {
		t.Fatal("cross-station task read was not rejected")
	}
}
