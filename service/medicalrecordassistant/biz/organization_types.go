package biz

import (
	"context"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
)

type OrganizationStore interface {
	CreateCampus(context.Context, *mra.CampusDTO, string, string) (*mra.CampusDTO, error)
	ListCampuses(context.Context, bool, int32, int32) ([]*mra.CampusDTO, error)
	CreateDepartment(
		context.Context, *mra.DepartmentDTO, string, string,
	) (*mra.DepartmentDTO, error)
	GetDepartment(context.Context, string) (*mra.DepartmentDTO, error)
	SetDepartmentDisabled(
		context.Context, string, bool, int64, string, string, string,
	) (*mra.DepartmentDTO, error)
	ListDepartments(
		context.Context, string, bool, int32, int32,
	) ([]*mra.DepartmentDTO, error)

	CreateNurseStation(
		context.Context, *mra.NurseStationDTO, string, string,
	) (*mra.NurseStationDTO, error)
	GetNurseStation(context.Context, string) (*mra.NurseStationDTO, error)
	ListNurseStations(
		context.Context, string, bool, int32, int32,
	) ([]*mra.NurseStationDTO, error)
	AssignBedNurseStation(
		context.Context, string, string, int64, string, string, string,
	) (*mra.BedDTO, error)

	UpsertStaffCredential(
		context.Context, *mra.StaffCredentialDTO, string, string,
	) (*mra.StaffCredentialDTO, error)
	GetStaffAuthorization(
		context.Context, string, string, string, string, int64,
	) (bool, []string, *mra.StaffCredentialDTO, error)
	ListInpatientStaff(
		context.Context, string, string, int32, int32,
	) ([]*mra.StaffCredentialDTO, error)

	CreateCoverageAssignment(
		context.Context, *mra.CoverageAssignmentDTO, string, string,
	) (*mra.CoverageAssignmentDTO, error)
	CancelCoverageAssignment(
		context.Context, string, int64, string, string, string,
	) (*mra.CoverageAssignmentDTO, error)
	ListCoverageAssignments(
		context.Context, string, string, string, int32, int32,
	) ([]*mra.CoverageAssignmentDTO, error)

	CreateWardStandard(
		context.Context, *mra.WardStandardDTO, string, string,
	) (*mra.WardStandardDTO, error)
	PublishWardStandard(
		context.Context, string, int64, string, string, string,
	) (*mra.WardStandardDTO, error)
	ListWardStandards(
		context.Context, string, string, int32, int32,
	) ([]*mra.WardStandardDTO, error)
	PreviewWardStandardImpact(
		context.Context, string,
	) (*mra.WardStandardImpactDTO, error)
	MigrateInpatientWardStandard(
		context.Context, string, string, int64, string, string, string,
	) (*mra.EncounterDTO, error)

	SetPatientNursingLevel(
		context.Context, string, string, string, int64, int64,
		string, string, string, string,
	) (*mra.NursingLevelDTO, error)
	ListPatientNursingLevels(
		context.Context, string, bool, int32, int32,
	) ([]*mra.NursingLevelDTO, error)

	CreateNursingTask(
		context.Context, *mra.NursingTaskDTO, string, string,
	) (*mra.NursingTaskDTO, error)
	GetNursingTask(context.Context, string) (*mra.NursingTaskDTO, error)
	AssignNursingTask(
		context.Context, string, string, int64, string, string, string,
	) (*mra.NursingTaskDTO, error)
	CompleteNursingTask(
		context.Context, string, string, string, bool, bool, string,
		int64, string, string, string,
	) (*mra.NursingTaskDTO, error)
	ListNursingTasks(
		context.Context, string, string, string, string, string, string, int32, int32,
	) ([]*mra.NursingTaskDTO, error)

	CreateClinicalHandover(
		context.Context, string, string, string, string, string, string, string, string,
	) (*mra.ClinicalHandoverDTO, error)
	GetClinicalHandover(context.Context, string) (*mra.ClinicalHandoverDTO, error)
	AcknowledgeClinicalHandover(
		context.Context, string, int64, string, string, string,
	) (*mra.ClinicalHandoverDTO, error)
	ListClinicalHandovers(
		context.Context, string, string, string, string, string, int32, int32,
	) ([]*mra.ClinicalHandoverDTO, error)

	CreateWardShift(
		context.Context, *mra.WardShiftDTO, string, string,
	) (*mra.WardShiftDTO, error)
	SetWardShiftPublished(
		context.Context, string, bool, int64, string, string, string,
	) (*mra.WardShiftDTO, error)
	ListWardShifts(
		context.Context, string, string, int64, int64, int32, int32,
	) ([]*mra.WardShiftDTO, error)

	ChangeAttendingDoctor(
		context.Context, string, string, int64, string, string, int64, string, string, string,
	) (*mra.AttendingDoctorChangeDTO, error)
	AcceptAttendingDoctorChange(
		context.Context, string, int64, string, string,
	) (*mra.AttendingDoctorChangeDTO, error)
	GetAttendingDoctorChange(context.Context, string) (*mra.AttendingDoctorChangeDTO, error)
	ApplyDueAttendingDoctorChangesOnce(context.Context) (bool, error)
	GetNurseStationBoard(context.Context, string, int32) (*mra.NurseStationBoardDTO, error)
}
