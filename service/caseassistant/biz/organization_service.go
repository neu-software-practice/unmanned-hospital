package biz

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	ca "github.com/neu-software-practice/unmanned-hospital/kitex_gen/caseassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

var (
	staffKinds = []string{
		"DOCTOR", "NURSE", "PHARMACIST", "REGISTRAR", "CASHIER",
		"INFECTION_CONTROL", "QUALITY", "ARCHIVER", "STATISTICIAN", "OTHER",
	}
	staffStatuses = []string{
		"ACTIVE", "ON_LEAVE", "DISABLED", "OUT_FOR_TRAINING", "ROTATION", "TEMPORARY_SUPPORT",
	}
	careLevels = []string{"SPECIAL", "LEVEL_1", "LEVEL_2", "LEVEL_3", "SELF_CARE"}
	wardTypes  = []string{"GENERAL", "ICU", "ISOLATION", "MATERNITY", "PEDIATRIC", "SPECIALTY"}
	shiftTypes = []string{"DAY", "NIGHT", "HOLIDAY", "ON_CALL", "MULTI_WARD"}
)

func (s *Service) authorizeStaff(
	ctx context.Context, actorID, kind, wardID, action string,
) error {
	if actorID == "TECH_ADMIN" {
		return nil
	}
	if s.organization == nil {
		return errno.ErrNotFound
	}
	allowed, _, _, err := s.organization.GetStaffAuthorization(
		ctx, actorID, kind, wardID, action, s.now().UnixMilli(),
	)
	if err != nil {
		if errno.CodeOf(err) == errno.ErrNotFound.Code {
			return errno.ErrNotFound
		}
		return err
	}
	if !allowed {
		return errno.ErrNotFound
	}
	return nil
}

func (s *Service) authorizeClinicalStaff(
	ctx context.Context, actorID, kind, wardID, action string,
) error {
	if actorID == "TECH_ADMIN" {
		return errno.ErrNotFound
	}
	return s.authorizeStaff(ctx, actorID, kind, wardID, action)
}

func (s *Service) CreateNurseStation(
	ctx context.Context, req *ca.CreateNurseStationReq,
) (*ca.CreateNurseStationResp, error) {
	if req == nil ||
		!validText(req.WardId, 64) || !validText(req.Name, 128) ||
		!validText(req.RequestId, 128) || !validText(req.OperatorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid nurse station request")
	}
	if err := s.authorizeStaff(ctx, req.OperatorId, "", req.WardId, "WARD_CONFIG"); err != nil {
		return nil, err
	}
	now := s.now().UnixMilli()
	station, err := s.organization.CreateNurseStation(ctx, &ca.NurseStationDTO{
		NurseStationId: s.id("NS_"), WardId: req.WardId, Name: strings.TrimSpace(req.Name),
		Enabled: true, Demo: req.Demo, CreatedAtMs: now, UpdatedAtMs: now,
	}, req.OperatorId, req.RequestId)
	if err != nil {
		return nil, err
	}
	return &ca.CreateNurseStationResp{Base: errno.OkBaseResp(), NurseStation: station}, nil
}

func (s *Service) ListNurseStations(
	ctx context.Context, req *ca.ListNurseStationsReq,
) (*ca.ListNurseStationsResp, error) {
	if req == nil || !validText(req.OperatorId, 64) || req.Offset < 0 ||
		(req.WardId != "" && !validText(req.WardId, 64)) {
		return nil, errno.ErrInvalidParam
	}
	if req.WardId != "" {
		if err := s.requireWardAccess(ctx, req.OperatorId, req.WardId); err != nil {
			if authErr := s.authorizeStaff(ctx, req.OperatorId, "", req.WardId,
				"NURSE_STATION_VIEW"); authErr != nil {
				return nil, authErr
			}
		}
	}
	items, err := s.organization.ListNurseStations(
		ctx, req.WardId, req.IncludeDisabled, normalizedLimit(req.Limit), req.Offset,
	)
	if err != nil {
		return nil, err
	}
	if req.WardId == "" {
		visible := make([]*ca.NurseStationDTO, 0, len(items))
		for _, item := range items {
			if err := s.requireWardAccess(ctx, req.OperatorId, item.WardId); err == nil ||
				s.authorizeStaff(ctx, req.OperatorId, "", item.WardId, "NURSE_STATION_VIEW") == nil {
				visible = append(visible, item)
			}
		}
		items = visible
	}
	return &ca.ListNurseStationsResp{Base: errno.OkBaseResp(), NurseStations: items}, nil
}

func (s *Service) AssignBedNurseStation(
	ctx context.Context, req *ca.AssignBedNurseStationReq,
) (*ca.AssignBedNurseStationResp, error) {
	if req == nil ||
		!validText(req.BedId, 64) || !validText(req.NurseStationId, 64) ||
		req.ExpectedVersion <= 0 || !validText(req.Reason, 500) ||
		!validText(req.RequestId, 128) || !validText(req.OperatorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid nurse station assignment")
	}
	current, err := s.facilities.GetBed(ctx, req.BedId)
	if err != nil {
		return nil, err
	}
	if err := s.authorizeStaff(ctx, req.OperatorId, "", current.WardId, "WARD_CONFIG"); err != nil {
		return nil, err
	}
	bed, err := s.organization.AssignBedNurseStation(ctx, req.BedId, req.NurseStationId,
		req.ExpectedVersion, strings.TrimSpace(req.Reason), req.OperatorId, req.RequestId)
	if err != nil {
		return nil, err
	}
	return &ca.AssignBedNurseStationResp{Base: errno.OkBaseResp(), Bed: bed}, nil
}

func (s *Service) UpsertStaffCredential(
	ctx context.Context, req *ca.UpsertStaffCredentialReq,
) (*ca.UpsertStaffCredentialResp, error) {
	if req == nil ||
		!validText(req.TargetStaffId, 64) ||
		!slices.Contains(staffKinds, req.StaffKind) ||
		!validText(req.JobRole, 64) ||
		!slices.Contains(staffStatuses, req.Status) ||
		!validText(req.Reason, 500) ||
		!validText(req.RequestId, 128) ||
		!validText(req.OperatorId, 64) ||
		len(req.Permissions) == 0 ||
		req.ValidFromMs < 0 || req.ValidUntilMs < 0 ||
		(req.ValidUntilMs > 0 && req.ValidUntilMs <= req.ValidFromMs) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid staff credential")
	}
	if err := s.authorizeStaff(ctx, req.OperatorId, "", "",
		"STAFF_CREDENTIAL_MANAGE"); err != nil {
		return nil, err
	}
	permissions := cleanList(req.Permissions)
	if len(permissions) == 0 {
		return nil, errno.ErrInvalidParam.WithMsg("permissions are required")
	}
	item, err := s.organization.UpsertStaffCredential(ctx, &ca.StaffCredentialDTO{
		CredentialId: s.id("CRED_"), StaffId: req.TargetStaffId, StaffKind: req.StaffKind,
		JobRole: strings.TrimSpace(req.JobRole), ProfessionalTitle: strings.TrimSpace(req.ProfessionalTitle),
		NursingLevel: strings.TrimSpace(req.NursingLevel), Status: req.Status,
		Permissions: permissions, ValidFromMs: req.ValidFromMs, ValidUntilMs: req.ValidUntilMs,
		Reason: strings.TrimSpace(req.Reason), UpdatedAtMs: s.now().UnixMilli(),
	}, req.OperatorId, req.RequestId)
	if err != nil {
		return nil, err
	}
	return &ca.UpsertStaffCredentialResp{Base: errno.OkBaseResp(), Credential: item}, nil
}

func (s *Service) GetStaffAuthorization(
	ctx context.Context, req *ca.GetStaffAuthorizationReq,
) (*ca.GetStaffAuthorizationResp, error) {
	if req == nil ||
		!validText(req.TargetStaffId, 64) ||
		(req.StaffKind != "" && !slices.Contains(staffKinds, req.StaffKind)) ||
		!validText(req.OperatorId, 64) ||
		(req.WardId != "" && !validText(req.WardId, 64)) ||
		req.AtMs < 0 {
		return nil, errno.ErrInvalidParam
	}
	if req.OperatorId != req.TargetStaffId {
		if err := s.authorizeStaff(ctx, req.OperatorId, "", req.WardId,
			"STAFF_AUTHORIZATION_VIEW"); err != nil {
			return nil, err
		}
	}
	allowed, reasons, credential, err := s.organization.GetStaffAuthorization(
		ctx, req.TargetStaffId, req.StaffKind, req.WardId, req.Action, req.AtMs,
	)
	if err != nil {
		return nil, err
	}
	return &ca.GetStaffAuthorizationResp{
		Base: errno.OkBaseResp(), Allowed: allowed, Reasons: reasons, Credential: credential,
	}, nil
}

func (s *Service) CreateCoverageAssignment(
	ctx context.Context, req *ca.CreateCoverageAssignmentReq,
) (*ca.CreateCoverageAssignmentResp, error) {
	if req == nil ||
		!validText(req.StaffId, 64) ||
		!slices.Contains([]string{"DOCTOR", "NURSE", "OTHER"}, req.StaffKind) ||
		!validText(req.WardId, 64) ||
		!validText(req.CoverageRole, 64) ||
		len(req.Scopes) == 0 ||
		req.ValidFromMs <= 0 ||
		req.ValidUntilMs <= req.ValidFromMs ||
		!validText(req.Reason, 500) ||
		!validText(req.RequestId, 128) ||
		!validText(req.OperatorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid coverage assignment")
	}
	if err := s.authorizeStaff(ctx, req.OperatorId, "", req.WardId,
		"STAFF_COVERAGE_MANAGE"); err != nil {
		return nil, err
	}
	item, err := s.organization.CreateCoverageAssignment(ctx, &ca.CoverageAssignmentDTO{
		CoverageId: s.id("COV_"), StaffId: req.StaffId, StaffKind: req.StaffKind,
		WardId: req.WardId, NurseStationId: req.NurseStationId,
		CoverageRole: strings.TrimSpace(req.CoverageRole), Scopes: cleanList(req.Scopes),
		ValidFromMs: req.ValidFromMs, ValidUntilMs: req.ValidUntilMs,
		Reason: strings.TrimSpace(req.Reason), UpdatedAtMs: s.now().UnixMilli(),
	}, req.OperatorId, req.RequestId)
	if err != nil {
		return nil, err
	}
	return &ca.CreateCoverageAssignmentResp{Base: errno.OkBaseResp(), Coverage: item}, nil
}

func (s *Service) CancelCoverageAssignment(
	ctx context.Context, req *ca.CancelCoverageAssignmentReq,
) (*ca.CancelCoverageAssignmentResp, error) {
	if req == nil ||
		!validText(req.CoverageId, 64) || req.ExpectedVersion <= 0 ||
		!validText(req.Reason, 500) || !validText(req.RequestId, 128) ||
		!validText(req.OperatorId, 64) {
		return nil, errno.ErrInvalidParam
	}
	if err := s.authorizeStaff(ctx, req.OperatorId, "", "", "STAFF_COVERAGE_MANAGE"); err != nil {
		return nil, err
	}
	item, err := s.organization.CancelCoverageAssignment(ctx, req.CoverageId,
		req.ExpectedVersion, strings.TrimSpace(req.Reason), req.OperatorId, req.RequestId)
	if err != nil {
		return nil, err
	}
	return &ca.CancelCoverageAssignmentResp{Base: errno.OkBaseResp(), Coverage: item}, nil
}

func (s *Service) ListCoverageAssignments(
	ctx context.Context, req *ca.ListCoverageAssignmentsReq,
) (*ca.ListCoverageAssignmentsResp, error) {
	if req == nil || !validText(req.OperatorId, 64) || req.Offset < 0 ||
		(req.Status != "" && !slices.Contains([]string{"ACTIVE", "CANCELLED", "EXPIRED"}, req.Status)) {
		return nil, errno.ErrInvalidParam
	}
	if err := s.authorizeStaff(ctx, req.OperatorId, "", req.WardId,
		"STAFF_AUTHORIZATION_VIEW"); err != nil {
		return nil, err
	}
	items, err := s.organization.ListCoverageAssignments(
		ctx, req.StaffId, req.WardId, req.Status, normalizedLimit(req.Limit), req.Offset,
	)
	if err != nil {
		return nil, err
	}
	return &ca.ListCoverageAssignmentsResp{Base: errno.OkBaseResp(), Assignments: items}, nil
}

func (s *Service) CreateWardStandard(
	ctx context.Context, req *ca.CreateWardStandardReq,
) (*ca.CreateWardStandardResp, error) {
	if req == nil ||
		!validText(req.WardId, 64) ||
		!slices.Contains(wardTypes, req.WardType) ||
		len(req.SupportedCareLevels) == 0 ||
		!json.Valid([]byte(req.ConfigJson)) ||
		req.EffectiveFromMs <= 0 ||
		!validText(req.Reason, 500) ||
		!validText(req.RequestId, 128) ||
		!validText(req.OperatorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid ward standard")
	}
	levels := cleanList(req.SupportedCareLevels)
	if len(levels) == 0 {
		return nil, errno.ErrInvalidParam.WithMsg("supported care levels are required")
	}
	for _, level := range levels {
		if !slices.Contains(careLevels, level) {
			return nil, errno.ErrInvalidParam.WithMsg("unsupported care level")
		}
	}
	if err := s.authorizeStaff(ctx, req.OperatorId, "", req.WardId,
		"WARD_STANDARD_MANAGE"); err != nil {
		return nil, err
	}
	item, err := s.organization.CreateWardStandard(ctx, &ca.WardStandardDTO{
		StandardId: s.id("STD_"), WardId: req.WardId, WardType: req.WardType,
		SupportedCareLevels: levels, ConfigJson: req.ConfigJson,
		EffectiveFromMs: req.EffectiveFromMs, Reason: strings.TrimSpace(req.Reason),
		UpdatedAtMs: s.now().UnixMilli(),
	}, req.OperatorId, req.RequestId)
	if err != nil {
		return nil, err
	}
	return &ca.CreateWardStandardResp{Base: errno.OkBaseResp(), Standard: item}, nil
}

func (s *Service) PublishWardStandard(
	ctx context.Context, req *ca.PublishWardStandardReq,
) (*ca.PublishWardStandardResp, error) {
	if req == nil ||
		!validText(req.StandardId, 64) || req.ExpectedVersion <= 0 ||
		!validText(req.Reason, 500) || !validText(req.RequestId, 128) ||
		!validText(req.OperatorId, 64) {
		return nil, errno.ErrInvalidParam
	}
	if err := s.authorizeStaff(ctx, req.OperatorId, "", "", "WARD_STANDARD_MANAGE"); err != nil {
		return nil, err
	}
	item, err := s.organization.PublishWardStandard(ctx, req.StandardId,
		req.ExpectedVersion, strings.TrimSpace(req.Reason), req.OperatorId, req.RequestId)
	if err != nil {
		return nil, err
	}
	return &ca.PublishWardStandardResp{Base: errno.OkBaseResp(), Standard: item}, nil
}

func (s *Service) ListWardStandards(
	ctx context.Context, req *ca.ListWardStandardsReq,
) (*ca.ListWardStandardsResp, error) {
	if req == nil || !validText(req.OperatorId, 64) || req.Offset < 0 ||
		(req.Status != "" && !slices.Contains([]string{"DRAFT", "PUBLISHED", "RETIRED"}, req.Status)) {
		return nil, errno.ErrInvalidParam
	}
	if req.WardId != "" {
		if err := s.authorizeStaff(ctx, req.OperatorId, "", req.WardId,
			"WARD_STANDARD_VIEW"); err != nil {
			return nil, err
		}
	} else if err := s.authorizeStaff(ctx, req.OperatorId, "", "",
		"WARD_STANDARD_VIEW"); err != nil {
		return nil, err
	}
	items, err := s.organization.ListWardStandards(
		ctx, req.WardId, req.Status, normalizedLimit(req.Limit), req.Offset,
	)
	if err != nil {
		return nil, err
	}
	return &ca.ListWardStandardsResp{Base: errno.OkBaseResp(), Standards: items}, nil
}

func (s *Service) SetPatientNursingLevel(
	ctx context.Context, req *ca.SetPatientNursingLevelReq,
) (*ca.SetPatientNursingLevelResp, error) {
	if req == nil ||
		!validText(req.EncounterNo, 64) ||
		!slices.Contains(careLevels, req.NursingLevel) ||
		!validText(req.Basis, 1000) ||
		req.EffectiveFromMs < 0 || req.ExpectedVersion <= 0 ||
		!validText(req.Reason, 500) || !validText(req.RequestId, 128) ||
		!validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid nursing level request")
	}
	if err := s.requireEncounterAccess(ctx, req.DoctorId, req.EncounterNo); err != nil {
		return nil, err
	}
	item, err := s.organization.SetPatientNursingLevel(ctx, req.EncounterNo,
		req.NursingLevel, strings.TrimSpace(req.Basis), req.EffectiveFromMs,
		req.ExpectedVersion, strings.TrimSpace(req.Reason), req.DoctorId,
		req.RequestId, s.id("NLV_"))
	if err != nil {
		return nil, err
	}
	return &ca.SetPatientNursingLevelResp{Base: errno.OkBaseResp(), Level: item}, nil
}

func (s *Service) ListPatientNursingLevels(
	ctx context.Context, req *ca.ListPatientNursingLevelsReq,
) (*ca.ListPatientNursingLevelsResp, error) {
	if req == nil || !validText(req.EncounterNo, 64) ||
		!validText(req.DoctorId, 64) || req.Offset < 0 {
		return nil, errno.ErrInvalidParam
	}
	encounter, err := s.encounters.GetEncounter(ctx, req.EncounterNo)
	if err != nil {
		return nil, err
	}
	if err := s.requireEncounterAccess(ctx, req.DoctorId, req.EncounterNo); err != nil {
		if err := s.authorizeStaff(ctx, req.DoctorId, "NURSE", encounter.WardId,
			"NURSE_STATION_VIEW"); err != nil {
			return nil, err
		}
	}
	items, err := s.organization.ListPatientNursingLevels(ctx, req.EncounterNo,
		req.IncludeHistory, normalizedLimit(req.Limit), req.Offset)
	if err != nil {
		return nil, err
	}
	return &ca.ListPatientNursingLevelsResp{Base: errno.OkBaseResp(), Levels: items}, nil
}

func (s *Service) CreateNursingTask(
	ctx context.Context, req *ca.CreateNursingTaskReq,
) (*ca.CreateNursingTaskResp, error) {
	if req == nil ||
		!validText(req.EncounterNo, 64) || !validText(req.NurseStationId, 64) ||
		!validText(req.TaskType, 64) || !validText(req.Title, 200) ||
		len(req.Requirements) > 2000 ||
		!slices.Contains(admissionPriorities, req.Priority) ||
		req.PlannedAtMs <= 0 || req.DueAtMs <= req.PlannedAtMs ||
		!validText(req.RequestId, 128) || !validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid nursing task")
	}
	encounter, err := s.encounters.GetEncounter(ctx, req.EncounterNo)
	if err != nil {
		return nil, err
	}
	if err := s.requireEncounterAccess(ctx, req.DoctorId, req.EncounterNo); err != nil {
		return nil, err
	}
	if req.AssignedStaffId != "" {
		if err := s.authorizeStaff(ctx, req.AssignedStaffId, "NURSE", encounter.WardId,
			"NURSING_TASK_EXECUTE"); err != nil {
			return nil, err
		}
	}
	item, err := s.organization.CreateNursingTask(ctx, &ca.NursingTaskDTO{
		TaskId: s.id("NTASK_"), EncounterNo: req.EncounterNo, PatientId: encounter.PatientId,
		WardId: encounter.WardId, NurseStationId: req.NurseStationId,
		TaskType: strings.TrimSpace(req.TaskType), Title: strings.TrimSpace(req.Title),
		Requirements: strings.TrimSpace(req.Requirements), Priority: req.Priority,
		PlannedAtMs: req.PlannedAtMs, DueAtMs: req.DueAtMs,
		AssignedStaffId: req.AssignedStaffId, Status: "PENDING",
		DoubleCheckRequired: req.DoubleCheckRequired, Demo: req.Demo, Version: 1,
	}, req.DoctorId, req.RequestId)
	if err != nil {
		return nil, err
	}
	return &ca.CreateNursingTaskResp{Base: errno.OkBaseResp(), Task: item}, nil
}

func (s *Service) requireNursingTaskActor(
	ctx context.Context, actorID, taskID, action string,
) (*ca.NursingTaskDTO, error) {
	task, err := s.organization.GetNursingTask(ctx, taskID)
	if err != nil {
		return nil, err
	}
	if err := s.requireEncounterAccess(ctx, actorID, task.EncounterNo); err == nil {
		return task, nil
	}
	if err := s.authorizeStaff(ctx, actorID, "NURSE", task.WardId, action); err != nil {
		return nil, err
	}
	return task, nil
}

func (s *Service) AssignNursingTask(
	ctx context.Context, req *ca.AssignNursingTaskReq,
) (*ca.AssignNursingTaskResp, error) {
	if req == nil ||
		!validText(req.TaskId, 64) || !validText(req.AssignedStaffId, 64) ||
		req.ExpectedVersion <= 0 || !validText(req.Reason, 500) ||
		!validText(req.RequestId, 128) || !validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam
	}
	task, err := s.requireNursingTaskActor(ctx, req.DoctorId, req.TaskId, "NURSING_TASK_ASSIGN")
	if err != nil {
		return nil, err
	}
	if err := s.authorizeStaff(ctx, req.AssignedStaffId, "NURSE", task.WardId,
		"NURSING_TASK_EXECUTE"); err != nil {
		return nil, err
	}
	item, err := s.organization.AssignNursingTask(ctx, req.TaskId, req.AssignedStaffId,
		req.ExpectedVersion, strings.TrimSpace(req.Reason), req.DoctorId, req.RequestId)
	if err != nil {
		return nil, err
	}
	return &ca.AssignNursingTaskResp{Base: errno.OkBaseResp(), Task: item}, nil
}

func (s *Service) CompleteNursingTask(
	ctx context.Context, req *ca.CompleteNursingTaskReq,
) (*ca.CompleteNursingTaskResp, error) {
	if req == nil ||
		!validText(req.TaskId, 64) ||
		!slices.Contains([]string{"COMPLETED", "SKIPPED", "REFUSED", "CANCELLED"}, req.Outcome) ||
		!json.Valid([]byte(req.ResultJson)) ||
		req.ExpectedVersion <= 0 ||
		!validText(req.Reason, 500) || !validText(req.RequestId, 128) ||
		!validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid nursing task completion")
	}
	task, err := s.requireNursingTaskActor(ctx, req.DoctorId, req.TaskId,
		"NURSING_TASK_EXECUTE")
	if err != nil {
		return nil, err
	}
	if req.DoubleCheckRequired || task.DoubleCheckRequired {
		if req.CheckerStaffId == "" || req.CheckerStaffId == req.DoctorId {
			return nil, errno.ErrInvalidParam.WithMsg("independent checker is required")
		}
		if err := s.authorizeStaff(ctx, req.CheckerStaffId, "NURSE", task.WardId,
			"NURSING_TASK_EXECUTE"); err != nil {
			return nil, err
		}
	}
	item, err := s.organization.CompleteNursingTask(ctx, req.TaskId, req.Outcome,
		req.ResultJson, req.Abnormal, req.DoubleCheckRequired, req.CheckerStaffId,
		req.ExpectedVersion, strings.TrimSpace(req.Reason), req.DoctorId, req.RequestId)
	if err != nil {
		return nil, err
	}
	return &ca.CompleteNursingTaskResp{Base: errno.OkBaseResp(), Task: item}, nil
}

func (s *Service) ListNursingTasks(
	ctx context.Context, req *ca.ListNursingTasksReq,
) (*ca.ListNursingTasksResp, error) {
	if req == nil || !validText(req.DoctorId, 64) || req.Offset < 0 ||
		(req.Status != "" &&
			!slices.Contains([]string{"PENDING", "IN_PROGRESS", "COMPLETED", "SKIPPED", "REFUSED", "CANCELLED"}, req.Status)) {
		return nil, errno.ErrInvalidParam
	}
	accessible := false
	if req.EncounterNo != "" {
		if err := s.requireEncounterAccess(ctx, req.DoctorId, req.EncounterNo); err == nil {
			accessible = true
		}
	}
	if !accessible && req.WardId != "" {
		if err := s.authorizeStaff(ctx, req.DoctorId, "NURSE", req.WardId,
			"NURSE_STATION_VIEW"); err == nil {
			accessible = true
		}
	}
	if !accessible {
		if err := s.authorizeStaff(ctx, req.DoctorId, "", "",
			"NURSING_TASK_VIEW"); err != nil {
			return nil, err
		}
	}
	items, err := s.organization.ListNursingTasks(ctx,
		req.EncounterNo, req.WardId, req.NurseStationId, req.AssignedStaffId,
		req.Status, req.TaskType, normalizedLimit(req.Limit), req.Offset)
	if err != nil {
		return nil, err
	}
	return &ca.ListNursingTasksResp{Base: errno.OkBaseResp(), Tasks: items}, nil
}

func (s *Service) CreateClinicalHandover(
	ctx context.Context, req *ca.CreateClinicalHandoverReq,
) (*ca.CreateClinicalHandoverResp, error) {
	if req == nil ||
		!validText(req.EncounterNo, 64) || !validText(req.NurseStationId, 64) ||
		!validText(req.ShiftCode, 64) || !validText(req.ToStaffId, 64) ||
		len(req.HandoverNote) > 2000 ||
		!validText(req.RequestId, 128) || !validText(req.DoctorId, 64) ||
		req.DoctorId == req.ToStaffId {
		return nil, errno.ErrInvalidParam.WithMsg("invalid clinical handover")
	}
	encounter, err := s.encounters.GetEncounter(ctx, req.EncounterNo)
	if err != nil {
		return nil, err
	}
	if err := s.requireEncounterAccess(ctx, req.DoctorId, req.EncounterNo); err != nil {
		if err := s.authorizeStaff(ctx, req.DoctorId, "NURSE", encounter.WardId,
			"NURSING_TASK_EXECUTE"); err != nil {
			return nil, err
		}
	}
	if err := s.authorizeStaff(ctx, req.ToStaffId, "NURSE", encounter.WardId,
		"NURSING_TASK_EXECUTE"); err != nil {
		return nil, err
	}
	item, err := s.organization.CreateClinicalHandover(ctx, s.id("HAND_"),
		req.EncounterNo, req.NurseStationId, strings.TrimSpace(req.ShiftCode),
		req.ToStaffId, strings.TrimSpace(req.HandoverNote), req.DoctorId, req.RequestId)
	if err != nil {
		return nil, err
	}
	return &ca.CreateClinicalHandoverResp{Base: errno.OkBaseResp(), Handover: item}, nil
}

func (s *Service) AcknowledgeClinicalHandover(
	ctx context.Context, req *ca.AcknowledgeClinicalHandoverReq,
) (*ca.AcknowledgeClinicalHandoverResp, error) {
	if req == nil ||
		!validText(req.HandoverId, 64) || req.ExpectedVersion <= 0 ||
		!validText(req.Reason, 500) || !validText(req.RequestId, 128) ||
		!validText(req.OperatorId, 64) {
		return nil, errno.ErrInvalidParam
	}
	if err := s.authorizeStaff(ctx, req.OperatorId, "NURSE", "",
		"CLINICAL_HANDOVER_ACK"); err != nil {
		return nil, err
	}
	item, err := s.organization.AcknowledgeClinicalHandover(ctx, req.HandoverId,
		req.ExpectedVersion, strings.TrimSpace(req.Reason), req.OperatorId, req.RequestId)
	if err != nil {
		return nil, err
	}
	return &ca.AcknowledgeClinicalHandoverResp{Base: errno.OkBaseResp(), Handover: item}, nil
}

func (s *Service) ListClinicalHandovers(
	ctx context.Context, req *ca.ListClinicalHandoversReq,
) (*ca.ListClinicalHandoversResp, error) {
	if req == nil || !validText(req.OperatorId, 64) || req.Offset < 0 ||
		(req.Status != "" && !slices.Contains([]string{"PENDING", "ACKNOWLEDGED", "CANCELLED"}, req.Status)) {
		return nil, errno.ErrInvalidParam
	}
	if err := s.authorizeStaff(ctx, req.OperatorId, "NURSE", req.WardId,
		"NURSE_STATION_VIEW"); err != nil {
		return nil, err
	}
	items, err := s.organization.ListClinicalHandovers(ctx,
		req.EncounterNo, req.WardId, req.NurseStationId, req.ToStaffId,
		req.Status, normalizedLimit(req.Limit), req.Offset)
	if err != nil {
		return nil, err
	}
	return &ca.ListClinicalHandoversResp{Base: errno.OkBaseResp(), Handovers: items}, nil
}

func (s *Service) CreateWardShift(
	ctx context.Context, req *ca.CreateWardShiftReq,
) (*ca.CreateWardShiftResp, error) {
	if req == nil ||
		!validText(req.WardId, 64) ||
		!slices.Contains(shiftTypes, req.ShiftType) ||
		!validText(req.CoverageScope, 1000) ||
		!validText(req.PrimaryStaffId, 64) ||
		req.StartsAtMs <= 0 || req.EndsAtMs <= req.StartsAtMs ||
		!validText(req.Reason, 500) || !validText(req.RequestId, 128) ||
		!validText(req.OperatorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid shift schedule")
	}
	if err := s.authorizeStaff(ctx, req.OperatorId, "", req.WardId,
		"WARD_SHIFT_MANAGE"); err != nil {
		return nil, err
	}
	item, err := s.organization.CreateWardShift(ctx, &ca.WardShiftDTO{
		ShiftId: s.id("SHIFT_"), WardId: req.WardId, ShiftType: req.ShiftType,
		CoverageScope:  strings.TrimSpace(req.CoverageScope),
		PrimaryStaffId: req.PrimaryStaffId, BackupStaffId: req.BackupStaffId,
		EscalationStaffId: req.EscalationStaffId, StartsAtMs: req.StartsAtMs,
		EndsAtMs: req.EndsAtMs, Reason: strings.TrimSpace(req.Reason),
		CreatedAtMs: s.now().UnixMilli(),
	}, req.OperatorId, req.RequestId)
	if err != nil {
		return nil, err
	}
	return &ca.CreateWardShiftResp{Base: errno.OkBaseResp(), Shift: item}, nil
}

func (s *Service) SetWardShiftPublished(
	ctx context.Context, req *ca.SetWardShiftPublishedReq,
) (*ca.SetWardShiftPublishedResp, error) {
	if req == nil ||
		!validText(req.ShiftId, 64) || req.ExpectedVersion <= 0 ||
		!validText(req.Reason, 500) || !validText(req.RequestId, 128) ||
		!validText(req.OperatorId, 64) {
		return nil, errno.ErrInvalidParam
	}
	if err := s.authorizeStaff(ctx, req.OperatorId, "", "",
		"WARD_SHIFT_MANAGE"); err != nil {
		return nil, err
	}
	item, err := s.organization.SetWardShiftPublished(ctx, req.ShiftId, req.Published,
		req.ExpectedVersion, strings.TrimSpace(req.Reason), req.OperatorId, req.RequestId)
	if err != nil {
		return nil, err
	}
	return &ca.SetWardShiftPublishedResp{Base: errno.OkBaseResp(), Shift: item}, nil
}

func (s *Service) ListWardShifts(
	ctx context.Context, req *ca.ListWardShiftsReq,
) (*ca.ListWardShiftsResp, error) {
	if req == nil || !validText(req.OperatorId, 64) || req.Offset < 0 ||
		req.FromMs < 0 || req.ToMs < 0 ||
		(req.FromMs > 0 && req.ToMs > 0 && req.ToMs <= req.FromMs) ||
		(req.Status != "" && !slices.Contains([]string{"DRAFT", "PUBLISHED", "CANCELLED"}, req.Status)) {
		return nil, errno.ErrInvalidParam
	}
	if err := s.authorizeStaff(ctx, req.OperatorId, "", req.WardId,
		"WARD_SHIFT_VIEW"); err != nil {
		return nil, err
	}
	items, err := s.organization.ListWardShifts(ctx, req.WardId, req.Status,
		req.FromMs, req.ToMs, normalizedLimit(req.Limit), req.Offset)
	if err != nil {
		return nil, err
	}
	return &ca.ListWardShiftsResp{Base: errno.OkBaseResp(), Shifts: items}, nil
}

func (s *Service) ChangeAttendingDoctor(
	ctx context.Context, req *ca.ChangeAttendingDoctorReq,
) (*ca.ChangeAttendingDoctorResp, error) {
	if req == nil ||
		!validText(req.EncounterNo, 64) || !validText(req.ToDoctorId, 64) ||
		!json.Valid([]byte(req.PendingItemsJson)) ||
		!validText(req.Reason, 500) || req.ExpectedVersion <= 0 ||
		!validText(req.RequestId, 128) || !validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid attending doctor change")
	}
	encounter, err := s.encounters.GetEncounter(ctx, req.EncounterNo)
	if err != nil {
		return nil, err
	}
	if err := s.requireEncounterAccess(ctx, req.DoctorId, req.EncounterNo); err != nil {
		return nil, err
	}
	if err := s.requireWardAccess(ctx, req.ToDoctorId, encounter.WardId); err != nil {
		return nil, err
	}
	change, err := s.organization.ChangeAttendingDoctor(ctx, req.EncounterNo,
		req.ToDoctorId, req.EffectiveAtMs, req.PendingItemsJson,
		strings.TrimSpace(req.Reason), req.ExpectedVersion, req.DoctorId,
		req.RequestId, s.id("ATCHG_"))
	if err != nil {
		return nil, err
	}
	return &ca.ChangeAttendingDoctorResp{
		Base: errno.OkBaseResp(), Change: change, Encounter: encounter,
	}, nil
}

func (s *Service) AcceptAttendingDoctorChange(
	ctx context.Context, req *ca.AcceptAttendingDoctorChangeReq,
) (*ca.AcceptAttendingDoctorChangeResp, error) {
	if req == nil ||
		!validText(req.ChangeId, 64) || req.ExpectedVersion <= 0 ||
		!validText(req.RequestId, 128) || !validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam
	}
	current, err := s.organization.GetAttendingDoctorChange(ctx, req.ChangeId)
	if err != nil {
		return nil, err
	}
	if err := s.requireWardAccess(ctx, req.DoctorId, current.WardId); err != nil {
		return nil, err
	}
	change, err := s.organization.AcceptAttendingDoctorChange(ctx, req.ChangeId,
		req.ExpectedVersion, req.DoctorId, req.RequestId)
	if err != nil {
		return nil, err
	}
	return &ca.AcceptAttendingDoctorChangeResp{Base: errno.OkBaseResp(), Change: change}, nil
}

func (s *Service) GetNurseStationBoard(
	ctx context.Context, req *ca.GetNurseStationBoardReq,
) (*ca.GetNurseStationBoardResp, error) {
	if req == nil || !validText(req.NurseStationId, 64) ||
		!validText(req.OperatorId, 64) || req.TaskLimit < 0 {
		return nil, errno.ErrInvalidParam
	}
	station, err := s.organization.GetNurseStation(ctx, req.NurseStationId)
	if err != nil {
		return nil, err
	}
	if err := s.authorizeStaff(ctx, req.OperatorId, "", station.WardId,
		"NURSE_STATION_VIEW"); err != nil {
		return nil, err
	}
	limit := normalizedLimit(req.TaskLimit)
	board, err := s.organization.GetNurseStationBoard(ctx, req.NurseStationId, limit)
	if err != nil {
		return nil, err
	}
	return &ca.GetNurseStationBoardResp{Base: errno.OkBaseResp(), Board: board}, nil
}
