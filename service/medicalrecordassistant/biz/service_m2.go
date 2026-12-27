package biz

import (
	"context"
	"slices"
	"strings"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

var (
	careSourceTypes = []string{"SIM_NURSE", "ROBOT", "DEVICE", "WARD_DOCTOR"}
	bedStatuses     = []string{"AVAILABLE", "RESERVED", "OCCUPIED", "CLEANING", "DISABLED", "MAINTENANCE"}
)

func (s *Service) CreateWard(
	ctx context.Context, req *mra.CreateWardReq,
) (*mra.CreateWardResp, error) {
	if req == nil ||
		!validText(req.Name, 128) ||
		!validText(req.Department, 128) ||
		!validText(req.RequestId, 128) ||
		!validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid ward request")
	}
	if (req.CampusId == "") != (req.DepartmentId == "") {
		return nil, errno.ErrInvalidParam.WithMsg(
			"campus_id and department_id must be supplied together",
		)
	}
	if req.DepartmentId != "" {
		department, deptErr := s.organization.GetDepartment(ctx, req.DepartmentId)
		if deptErr != nil || department.Status != "ACTIVE" ||
			department.CampusId != req.CampusId {
			return nil, errno.ErrInvalidParam.WithMsg(
				"active department does not belong to the selected campus",
			)
		}
	}
	now := s.now().UnixMilli()
	ward, err := s.facilities.CreateWard(ctx, &mra.WardDTO{
		WardId:     s.id("WARD_"),
		Name:       strings.TrimSpace(req.Name),
		Department: strings.TrimSpace(req.Department),
		CampusId:   req.CampusId, DepartmentId: req.DepartmentId,
		Enabled:     true,
		Demo:        req.Demo,
		CreatedAtMs: now,
	}, req.DoctorId, req.RequestId)
	if err != nil {
		return nil, err
	}
	return &mra.CreateWardResp{Base: errno.OkBaseResp(), Ward: ward}, nil
}

func (s *Service) ListWards(
	ctx context.Context, req *mra.ListWardsReq,
) (*mra.ListWardsResp, error) {
	if req == nil || !validText(req.DoctorId, 64) || req.Offset < 0 {
		return nil, errno.ErrInvalidParam
	}
	items, err := s.facilities.ListWards(
		ctx, req.IncludeDisabled, normalizedLimit(req.Limit), req.Offset,
	)
	if err != nil {
		return nil, err
	}
	visible := make([]*mra.WardDTO, 0, len(items))
	for _, item := range items {
		if err := s.requireWardAccess(ctx, req.DoctorId, item.WardId); err == nil {
			visible = append(visible, item)
		}
	}
	items = visible
	if err := s.auditRead(ctx, req.DoctorId, "WARD_LIST", "ward", "list"); err != nil {
		return nil, err
	}
	return &mra.ListWardsResp{Base: errno.OkBaseResp(), Wards: items}, nil
}

func (s *Service) CreateBed(
	ctx context.Context, req *mra.CreateBedReq,
) (*mra.CreateBedResp, error) {
	if req == nil ||
		!validText(req.WardId, 64) ||
		!validText(req.RoomNo, 64) ||
		!validText(req.BedNo, 64) ||
		!slices.Contains([]string{"ANY", "MALE", "FEMALE"}, req.AllowedGender) ||
		!validText(req.RequestId, 128) ||
		!validText(req.DoctorId, 64) ||
		len(req.IsolationKind) > 64 || len(req.BedClass) > 64 {
		return nil, errno.ErrInvalidParam.WithMsg("invalid bed request")
	}
	if err := s.requireWardAccess(ctx, req.DoctorId, req.WardId); err != nil {
		return nil, err
	}
	normalizedBedClass := strings.ToUpper(strings.TrimSpace(req.BedClass))
	if normalizedBedClass == "" {
		normalizedBedClass = "STANDARD"
	}
	bed, err := s.facilities.CreateBed(ctx, &mra.BedDTO{
		BedId:         s.id("BED_"),
		WardId:        req.WardId,
		RoomNo:        strings.TrimSpace(req.RoomNo),
		BedNo:         strings.TrimSpace(req.BedNo),
		Status:        "AVAILABLE",
		AllowedGender: req.AllowedGender,
		IsolationKind: strings.TrimSpace(req.IsolationKind),
		BedClass:      normalizedBedClass,
		Version:       1,
		Demo:          req.Demo,
		UpdatedAtMs:   s.now().UnixMilli(),
	}, req.DoctorId, req.RequestId)
	if err != nil {
		return nil, err
	}
	return &mra.CreateBedResp{Base: errno.OkBaseResp(), Bed: bed}, nil
}

func (s *Service) ListBeds(
	ctx context.Context, req *mra.ListBedsReq,
) (*mra.ListBedsResp, error) {
	if req == nil ||
		!validText(req.DoctorId, 64) ||
		req.Offset < 0 ||
		(req.Status != "" && !slices.Contains(bedStatuses, req.Status)) ||
		(req.WardId != "" && !validText(req.WardId, 64)) {
		return nil, errno.ErrInvalidParam
	}
	items, err := s.facilities.ListBeds(
		ctx, req.WardId, req.Status, normalizedLimit(req.Limit), req.Offset,
	)
	if err != nil {
		return nil, err
	}
	visible := make([]*mra.BedDTO, 0, len(items))
	for _, item := range items {
		if err := s.requireWardAccess(ctx, req.DoctorId, item.WardId); err == nil {
			visible = append(visible, item)
		}
	}
	items = visible
	if err := s.auditRead(ctx, req.DoctorId, "BED_LIST", "bed", "list"); err != nil {
		return nil, err
	}
	return &mra.ListBedsResp{Base: errno.OkBaseResp(), Beds: items}, nil
}

func (s *Service) UpdateBedStatus(
	ctx context.Context, req *mra.UpdateBedStatusReq,
) (*mra.UpdateBedStatusResp, error) {
	if req == nil ||
		!validText(req.BedId, 64) ||
		!slices.Contains(bedStatuses, req.Status) ||
		req.ExpectedVersion <= 0 ||
		!validText(req.Reason, 500) ||
		!validText(req.RequestId, 128) ||
		!validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid bed status update")
	}
	current, err := s.facilities.GetBed(ctx, req.BedId)
	if err != nil {
		return nil, err
	}
	if err := s.requireWardAccess(ctx, req.DoctorId, current.WardId); err != nil {
		return nil, err
	}
	if err := validateBedStatusChange(current.Status, req.Status); err != nil {
		return nil, err
	}
	bed, err := s.facilities.UpdateBedStatus(
		ctx,
		req.BedId,
		req.Status,
		req.ExpectedVersion,
		req.DoctorId,
		strings.TrimSpace(req.Reason),
		req.RequestId,
	)
	if err != nil {
		return nil, err
	}
	return &mra.UpdateBedStatusResp{Base: errno.OkBaseResp(), Bed: bed}, nil
}

func (s *Service) AdmitPatient(
	ctx context.Context, req *mra.AdmitPatientReq,
) (*mra.AdmitPatientResp, error) {
	return nil, errno.ErrInvalidParam.WithMsg(
		"formal admission requires pre-admission registration, active reservation and admission confirmation",
	)
}

func (s *Service) GetEncounter(
	ctx context.Context, req *mra.GetEncounterReq,
) (*mra.GetEncounterResp, error) {
	if req == nil || !validText(req.EncounterNo, 64) || !validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam
	}
	if err := s.requireEncounterAccess(ctx, req.DoctorId, req.EncounterNo); err != nil {
		return nil, err
	}
	encounter, err := s.encounters.GetEncounter(ctx, req.EncounterNo)
	if err != nil {
		return nil, err
	}
	if err := s.auditRead(ctx, req.DoctorId, "ENCOUNTER_READ", "encounter", req.EncounterNo); err != nil {
		return nil, err
	}
	return &mra.GetEncounterResp{
		Base:      errno.OkBaseResp(),
		Encounter: encounter,
	}, nil
}

func (s *Service) ListEncounters(
	ctx context.Context, req *mra.ListEncountersReq,
) (*mra.ListEncountersResp, error) {
	if req == nil ||
		!validText(req.DoctorId, 64) ||
		req.Offset < 0 ||
		(req.CaseNo != "" && !validText(req.CaseNo, 64)) ||
		(req.WardId != "" && !validText(req.WardId, 64)) ||
		(req.Status != "" && !validText(req.Status, 32)) {
		return nil, errno.ErrInvalidParam
	}
	items, err := s.encounters.ListEncounters(
		ctx, req.CaseNo, req.WardId, req.Status, normalizedLimit(req.Limit), req.Offset,
	)
	if err != nil {
		return nil, err
	}
	visible := make([]*mra.EncounterDTO, 0, len(items))
	for _, item := range items {
		if err := s.requireEncounterAccess(ctx, req.DoctorId, item.EncounterNo); err == nil {
			visible = append(visible, item)
		}
	}
	items = visible
	if err := s.auditRead(ctx, req.DoctorId, "ENCOUNTER_LIST", "encounter", "list"); err != nil {
		return nil, err
	}
	return &mra.ListEncountersResp{
		Base:       errno.OkBaseResp(),
		Encounters: items,
	}, nil
}

func (s *Service) UpdateEncounter(
	ctx context.Context, req *mra.UpdateEncounterReq,
) (*mra.UpdateEncounterResp, error) {
	if req == nil ||
		!validText(req.EncounterNo, 64) ||
		req.ExpectedVersion <= 0 ||
		!validText(req.Reason, 500) ||
		!validText(req.RequestId, 128) ||
		!validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid encounter update")
	}
	if err := s.requireEncounterAccess(ctx, req.DoctorId, req.EncounterNo); err != nil {
		return nil, err
	}
	encounter, err := s.encounters.UpdateEncounter(
		ctx,
		req.EncounterNo,
		req.ExpectedVersion,
		strings.TrimSpace(req.ResponsibleNursingResource),
		strings.TrimSpace(req.NursingLevel),
		strings.TrimSpace(req.ConditionLevel),
		strings.TrimSpace(req.ChiefComplaint),
		strings.TrimSpace(req.AdmissionDiagnosis),
		req.DoctorId,
		strings.TrimSpace(req.Reason),
		req.RequestId,
	)
	if err != nil {
		return nil, err
	}
	return &mra.UpdateEncounterResp{
		Base:      errno.OkBaseResp(),
		Encounter: encounter,
	}, nil
}

func (s *Service) TransferBed(
	ctx context.Context, req *mra.TransferBedReq,
) (*mra.TransferBedResp, error) {
	if req == nil ||
		!validText(req.EncounterNo, 64) ||
		!validText(req.BedId, 64) ||
		!validText(req.Reason, 500) ||
		req.ExpectedVersion <= 0 ||
		!validText(req.RequestId, 128) ||
		!validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid bed transfer")
	}
	if err := s.requireEncounterAccess(ctx, req.DoctorId, req.EncounterNo); err != nil {
		return nil, err
	}
	encounter, err := s.encounters.TransferBed(
		ctx,
		req.EncounterNo,
		req.BedId,
		strings.TrimSpace(req.Reason),
		req.ExpectedVersion,
		req.DoctorId,
		req.RequestId,
	)
	if err != nil {
		return nil, err
	}
	return &mra.TransferBedResp{
		Base:      errno.OkBaseResp(),
		Encounter: encounter,
	}, nil
}

func (s *Service) DischargeEncounter(
	ctx context.Context, req *mra.DischargeEncounterReq,
) (*mra.DischargeEncounterResp, error) {
	return nil, errno.ErrInvalidParam.WithMsg(
		"formal discharge requires a discharge application and all safety, document and settlement gates",
	)
}

func (s *Service) ListEncounterEvents(
	ctx context.Context, req *mra.ListEncounterEventsReq,
) (*mra.ListEncounterEventsResp, error) {
	if req == nil ||
		!validText(req.EncounterNo, 64) ||
		!validText(req.DoctorId, 64) ||
		req.Offset < 0 ||
		(req.EventType != "" && !validText(req.EventType, 64)) {
		return nil, errno.ErrInvalidParam
	}
	if err := s.requireEncounterAccess(ctx, req.DoctorId, req.EncounterNo); err != nil {
		return nil, err
	}
	events, err := s.encounters.ListEncounterEvents(
		ctx, req.EncounterNo, req.EventType, normalizedLimit(req.Limit), req.Offset,
	)
	if err != nil {
		return nil, err
	}
	if err := s.auditRead(ctx, req.DoctorId, "ENCOUNTER_EVENT_LIST", "encounter_event", req.EncounterNo); err != nil {
		return nil, err
	}
	return &mra.ListEncounterEventsResp{
		Base:   errno.OkBaseResp(),
		Events: events,
	}, nil
}

func (s *Service) CreateCareSource(
	ctx context.Context, req *mra.CreateCareSourceReq,
) (*mra.CreateCareSourceResp, error) {
	if req == nil ||
		!validText(req.Name, 128) ||
		!slices.Contains(careSourceTypes, req.SourceType) ||
		!validText(req.WardId, 64) ||
		len(req.TaskCategories) == 0 ||
		!validText(req.RequestId, 128) ||
		!validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid care source request")
	}
	if err := s.requireWardAccess(ctx, req.DoctorId, req.WardId); err != nil {
		return nil, err
	}
	categories := cleanList(req.TaskCategories)
	if len(categories) == 0 {
		return nil, errno.ErrInvalidParam.WithMsg("task_categories is required")
	}
	source, err := s.care.CreateCareSource(ctx, &mra.CareSourceDTO{
		SourceId:       s.id("CARE_"),
		Name:           strings.TrimSpace(req.Name),
		SourceType:     req.SourceType,
		WardId:         req.WardId,
		TaskCategories: categories,
		Enabled:        req.Enabled,
		Demo:           req.Demo,
		CreatedAtMs:    s.now().UnixMilli(),
	}, req.DoctorId, req.RequestId)
	if err != nil {
		return nil, err
	}
	return &mra.CreateCareSourceResp{
		Base:   errno.OkBaseResp(),
		Source: source,
	}, nil
}

func (s *Service) UpdateCareSource(
	ctx context.Context, req *mra.UpdateCareSourceReq,
) (*mra.UpdateCareSourceResp, error) {
	if req == nil ||
		!validText(req.SourceId, 64) ||
		!validText(req.Name, 128) ||
		len(cleanList(req.TaskCategories)) == 0 ||
		!validText(req.Reason, 500) ||
		!validText(req.RequestId, 128) ||
		!validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid care source update")
	}
	sources, err := s.care.ListCareSources(ctx, "", true, 1000, 0)
	if err != nil {
		return nil, err
	}
	foundSource := false
	for _, item := range sources {
		if item.SourceId == req.SourceId {
			if err := s.requireWardAccess(ctx, req.DoctorId, item.WardId); err != nil {
				return nil, err
			}
			foundSource = true
			break
		}
	}
	if !foundSource {
		return nil, errno.ErrNotFound
	}
	source, err := s.care.UpdateCareSource(
		ctx,
		req.SourceId,
		strings.TrimSpace(req.Name),
		cleanList(req.TaskCategories),
		req.Enabled,
		req.DoctorId,
		strings.TrimSpace(req.Reason),
		req.RequestId,
	)
	if err != nil {
		return nil, err
	}
	return &mra.UpdateCareSourceResp{Base: errno.OkBaseResp(), Source: source}, nil
}

func (s *Service) ListCareSources(
	ctx context.Context, req *mra.ListCareSourcesReq,
) (*mra.ListCareSourcesResp, error) {
	if req == nil ||
		!validText(req.DoctorId, 64) ||
		req.Offset < 0 ||
		(req.WardId != "" && !validText(req.WardId, 64)) {
		return nil, errno.ErrInvalidParam
	}
	items, err := s.care.ListCareSources(
		ctx, req.WardId, req.IncludeDisabled, normalizedLimit(req.Limit), req.Offset,
	)
	if err != nil {
		return nil, err
	}
	visible := make([]*mra.CareSourceDTO, 0, len(items))
	for _, item := range items {
		if err := s.requireWardAccess(ctx, req.DoctorId, item.WardId); err == nil {
			visible = append(visible, item)
		}
	}
	items = visible
	if err := s.auditRead(ctx, req.DoctorId, "CARE_SOURCE_LIST", "care_source", "list"); err != nil {
		return nil, err
	}
	return &mra.ListCareSourcesResp{
		Base:    errno.OkBaseResp(),
		Sources: items,
	}, nil
}

func (s *Service) CreateCareTask(
	ctx context.Context, req *mra.CreateCareTaskReq,
) (*mra.CreateCareTaskResp, error) {
	if err := validateCareTask(req); err != nil {
		return nil, err
	}
	if err := s.requireEncounterAccess(ctx, req.DoctorId, req.EncounterNo); err != nil {
		return nil, err
	}
	now := s.now().UnixMilli()
	task, err := s.care.CreateCareTask(ctx, &mra.CareTaskDTO{
		TaskId:         s.id("TASK_"),
		EncounterNo:    req.EncounterNo,
		TaskName:       strings.TrimSpace(req.TaskName),
		Requirements:   strings.TrimSpace(req.Requirements),
		TaskKind:       strings.TrimSpace(req.TaskKind),
		Priority:       req.Priority,
		DueAtMs:        req.DueAtMs,
		SourceId:       req.SourceId,
		Status:         taskDispatched,
		DispatchedBy:   req.DoctorId,
		DispatchedAtMs: now,
		Version:        1,
	}, req.DoctorId, req.RequestId)
	if err != nil {
		return nil, err
	}
	return &mra.CreateCareTaskResp{Base: errno.OkBaseResp(), Task: task}, nil
}

func (s *Service) ConfirmCareTask(
	ctx context.Context, req *mra.ConfirmCareTaskReq,
) (*mra.ConfirmCareTaskResp, error) {
	if req == nil ||
		!validText(req.TaskId, 64) ||
		!validText(req.RequestId, 128) ||
		!validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam
	}
	if err := s.requireCareTaskAccess(ctx, req.DoctorId, req.TaskId); err != nil {
		return nil, err
	}
	task, err := s.care.ConfirmCareTask(
		ctx, req.TaskId, req.DoctorId, req.RequestId,
	)
	if err != nil {
		return nil, err
	}
	if task == nil || task.Status != taskCompleted {
		return nil, errno.ErrInternal.WithMsg("care task confirmation was not committed")
	}
	return &mra.ConfirmCareTaskResp{Base: errno.OkBaseResp(), Task: task}, nil
}

func (s *Service) ListCareTasks(
	ctx context.Context, req *mra.ListCareTasksReq,
) (*mra.ListCareTasksResp, error) {
	if req == nil ||
		!validText(req.DoctorId, 64) ||
		req.Offset < 0 ||
		(req.EncounterNo != "" && !validText(req.EncounterNo, 64)) ||
		(req.SourceId != "" && !validText(req.SourceId, 64)) ||
		(req.Status != "" && req.Status != taskDispatched && req.Status != taskCompleted) {
		return nil, errno.ErrInvalidParam
	}
	items, err := s.care.ListCareTasks(
		ctx,
		req.EncounterNo,
		req.Status,
		req.SourceId,
		normalizedLimit(req.Limit),
		req.Offset,
	)
	if err != nil {
		return nil, err
	}
	visible := make([]*mra.CareTaskDTO, 0, len(items))
	for _, item := range items {
		if err := s.requireCareTaskAccess(ctx, req.DoctorId, item.TaskId); err == nil {
			visible = append(visible, item)
		}
	}
	items = visible
	if err := s.auditRead(ctx, req.DoctorId, "CARE_TASK_LIST", "care_task", "list"); err != nil {
		return nil, err
	}
	return &mra.ListCareTasksResp{Base: errno.OkBaseResp(), Tasks: items}, nil
}
