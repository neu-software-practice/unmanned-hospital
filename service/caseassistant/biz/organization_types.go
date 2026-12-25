package biz

import (
	"context"

	ca "github.com/neu-software-practice/unmanned-hospital/kitex_gen/caseassistant"
)

type OrganizationStore interface {
	CreateCampus(context.Context, *ca.CampusDTO, string, string) (*ca.CampusDTO, error)
	ListCampuses(context.Context, bool, int32, int32) ([]*ca.CampusDTO, error)
	CreateDepartment(
		context.Context, *ca.DepartmentDTO, string, string,
	) (*ca.DepartmentDTO, error)
	GetDepartment(context.Context, string) (*ca.DepartmentDTO, error)
	SetDepartmentDisabled(
		context.Context, string, bool, int64, string, string, string,
	) (*ca.DepartmentDTO, error)
	ListDepartments(
		context.Context, string, bool, int32, int32,
	) ([]*ca.DepartmentDTO, error)

	CreateNurseStation(
		context.Context, *ca.NurseStationDTO, string, string,
	) (*ca.NurseStationDTO, error)
	GetNurseStation(context.Context, string) (*ca.NurseStationDTO, error)
	ListNurseStations(
		context.Context, string, bool, int32, int32,
	) ([]*ca.NurseStationDTO, error)
	AssignBedNurseStation(
		context.Context, string, string, int64, string, string, string,
	) (*ca.BedDTO, error)

	UpsertStaffCredential(
		context.Context, *ca.StaffCredentialDTO, string, string,
	) (*ca.StaffCredentialDTO, error)
	GetStaffAuthorization(
		context.Context, string, string, string, string, int64,
	) (bool, []string, *ca.StaffCredentialDTO, error)

	CreateCoverageAssignment(
		context.Context, *ca.CoverageAssignmentDTO, string, string,
	) (*ca.CoverageAssignmentDTO, error)
	CancelCoverageAssignment(
		context.Context, string, int64, string, string, string,
	) (*ca.CoverageAssignmentDTO, error)
	ListCoverageAssignments(
		context.Context, string, string, string, int32, int32,
	) ([]*ca.CoverageAssignmentDTO, error)

	CreateWardStandard(
		context.Context, *ca.WardStandardDTO, string, string,
	) (*ca.WardStandardDTO, error)
	PublishWardStandard(
		context.Context, string, int64, string, string, string,
	) (*ca.WardStandardDTO, error)
	ListWardStandards(
		context.Context, string, string, int32, int32,
	) ([]*ca.WardStandardDTO, error)
	PreviewWardStandardImpact(
		context.Context, string,
	) (*ca.WardStandardImpactDTO, error)
	MigrateInpatientWardStandard(
		context.Context, string, string, int64, string, string, string,
	) (*ca.EncounterDTO, error)

	SetPatientNursingLevel(
		context.Context, string, string, string, int64, int64,
		string, string, string, string,
	) (*ca.NursingLevelDTO, error)
	ListPatientNursingLevels(
		context.Context, string, bool, int32, int32,
	) ([]*ca.NursingLevelDTO, error)

	CreateNursingTask(
		context.Context, *ca.NursingTaskDTO, string, string,
	) (*ca.NursingTaskDTO, error)
	GetNursingTask(context.Context, string) (*ca.NursingTaskDTO, error)
	AssignNursingTask(
		context.Context, string, string, int64, string, string, string,
	) (*ca.NursingTaskDTO, error)
	CompleteNursingTask(
		context.Context, string, string, string, bool, bool, string,
		int64, string, string, string,
	) (*ca.NursingTaskDTO, error)
	ListNursingTasks(
		context.Context, string, string, string, string, string, string, int32, int32,
	) ([]*ca.NursingTaskDTO, error)

	CreateClinicalHandover(
		context.Context, string, string, string, string, string, string, string, string,
	) (*ca.ClinicalHandoverDTO, error)
	AcknowledgeClinicalHandover(
		context.Context, string, int64, string, string, string,
	) (*ca.ClinicalHandoverDTO, error)
	ListClinicalHandovers(
		context.Context, string, string, string, string, string, int32, int32,
	) ([]*ca.ClinicalHandoverDTO, error)

	CreateWardShift(
		context.Context, *ca.WardShiftDTO, string, string,
	) (*ca.WardShiftDTO, error)
	SetWardShiftPublished(
		context.Context, string, bool, int64, string, string, string,
	) (*ca.WardShiftDTO, error)
	ListWardShifts(
		context.Context, string, string, int64, int64, int32, int32,
	) ([]*ca.WardShiftDTO, error)

	ChangeAttendingDoctor(
		context.Context, string, string, int64, string, string, int64, string, string, string,
	) (*ca.AttendingDoctorChangeDTO, error)
	AcceptAttendingDoctorChange(
		context.Context, string, int64, string, string,
	) (*ca.AttendingDoctorChangeDTO, error)
	GetAttendingDoctorChange(context.Context, string) (*ca.AttendingDoctorChangeDTO, error)
	ApplyDueAttendingDoctorChangesOnce(context.Context) (bool, error)
	GetNurseStationBoard(context.Context, string, int32) (*ca.NurseStationBoardDTO, error)
}
