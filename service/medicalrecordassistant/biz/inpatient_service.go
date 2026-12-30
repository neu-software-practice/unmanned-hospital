package biz

import (
	"context"
	"slices"
	"strings"
	"time"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

var (
	preAdmissionSources = []string{
		"OUTPATIENT", "EMERGENCY", "INTERNAL_TRANSFER", "EXTERNAL_TRANSFER", "DIRECT",
	}
	admissionPriorities  = []string{"NORMAL", "URGENT", "EMERGENT", "RESCUE"}
	preAdmissionStatuses = []string{
		"PENDING", "WAITING", "RESERVED", "ADMITTED", "CANCELLED", "EXPIRED",
	}
	cleaningStatuses = []string{"PENDING", "IN_PROGRESS", "COMPLETED", "CANCELLED"}
)

func (s *Service) CreatePreAdmission(
	ctx context.Context, req *mra.CreatePreAdmissionReq,
) (*mra.CreatePreAdmissionResp, error) {
	if req == nil ||
		!validText(req.CaseNo, 64) ||
		!slices.Contains(preAdmissionSources, req.Source) ||
		!validText(req.Department, 128) ||
		!validText(req.WardId, 64) ||
		(req.BedId != "" && !validText(req.BedId, 64)) ||
		!validText(req.AdmissionReason, 1000) ||
		len(req.PreliminaryDiagnosis) > 1000 ||
		!slices.Contains(admissionPriorities, req.Priority) ||
		len(req.Attention) > 1000 ||
		(req.Source == "OUTPATIENT" &&
			!validText(req.SourceEncounterId, 64)) ||
		(req.Source != "OUTPATIENT" &&
			strings.TrimSpace(req.SourceEncounterId) != "") ||
		!validText(req.RequestId, 128) ||
		!validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid pre-admission request")
	}
	if err := s.authorizeAdmissionActor(
		ctx, req.DoctorId, req.CaseNo, req.WardId,
	); err != nil {
		return nil, err
	}
	now := s.now().UnixMilli()
	expiresAt := req.ReservationExpiresAtMs
	if req.BedId == "" && expiresAt != 0 {
		return nil, errno.ErrInvalidParam.WithMsg("reservation expiry requires a bed")
	}
	if req.BedId != "" {
		if expiresAt == 0 {
			expiresAt = now + int64(24*time.Hour/time.Millisecond)
		}
		if expiresAt <= now || expiresAt > now+int64(7*24*time.Hour/time.Millisecond) {
			return nil, errno.ErrInvalidParam.WithMsg("reservation expiry must be within seven days")
		}
	}
	expectedAt := req.ExpectedAdmittedAtMs
	if expectedAt < 0 {
		return nil, errno.ErrInvalidParam.WithMsg("expected admission time is invalid")
	}
	item, err := s.inpatient.CreatePreAdmission(ctx, &mra.PreAdmissionDTO{
		PreAdmissionNo:       s.id("PRE_"),
		CaseNo:               req.CaseNo,
		Source:               req.Source,
		SourceEncounterId:    strings.TrimSpace(req.SourceEncounterId),
		Department:           strings.TrimSpace(req.Department),
		PreferredWardId:      req.WardId,
		PreferredBedId:       req.BedId,
		AdmissionReason:      strings.TrimSpace(req.AdmissionReason),
		PreliminaryDiagnosis: strings.TrimSpace(req.PreliminaryDiagnosis),
		ExpectedAdmittedAtMs: expectedAt,
		Priority:             req.Priority,
		Attention:            strings.TrimSpace(req.Attention),
		Version:              1,
		CreatedAtMs:          now,
		UpdatedAtMs:          now,
	}, req.BedId, expiresAt, req.DoctorId, "创建预入院", req.RequestId)
	if err != nil {
		return nil, err
	}
	return &mra.CreatePreAdmissionResp{
		Base:         errno.OkBaseResp(),
		PreAdmission: item,
	}, nil
}

func (s *Service) GetPreAdmission(
	ctx context.Context, req *mra.GetPreAdmissionReq,
) (*mra.GetPreAdmissionResp, error) {
	if req == nil || !validText(req.PreAdmissionNo, 64) || !validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam
	}
	item, err := s.inpatient.GetPreAdmission(ctx, req.PreAdmissionNo)
	if err != nil {
		return nil, err
	}
	if err := s.authorizeAdmissionActor(
		ctx, req.DoctorId, item.CaseNo, item.PreferredWardId,
	); err != nil {
		return nil, err
	}
	if err := s.auditRead(ctx, req.DoctorId, "PRE_ADMISSION_READ", "pre_admission",
		req.PreAdmissionNo); err != nil {
		return nil, err
	}
	return &mra.GetPreAdmissionResp{
		Base:         errno.OkBaseResp(),
		PreAdmission: item,
	}, nil
}

func (s *Service) ListPreAdmissions(
	ctx context.Context, req *mra.ListPreAdmissionsReq,
) (*mra.ListPreAdmissionsResp, error) {
	if req == nil ||
		!validText(req.DoctorId, 64) ||
		req.Offset < 0 ||
		(req.PatientId != "" && !validText(req.PatientId, 64)) ||
		(req.WardId != "" && !validText(req.WardId, 64)) ||
		(req.Status != "" && !slices.Contains(preAdmissionStatuses, req.Status)) {
		return nil, errno.ErrInvalidParam
	}
	if req.WardId != "" {
		if err := s.authorizeAdmissionActor(
			ctx, req.DoctorId, "", req.WardId,
		); err != nil {
			return nil, err
		}
	}
	items, err := s.inpatient.ListPreAdmissions(
		ctx, req.PatientId, req.WardId, req.Status, normalizedLimit(req.Limit), req.Offset,
	)
	if err != nil {
		return nil, err
	}
	visible := make([]*mra.PreAdmissionDTO, 0, len(items))
	for _, item := range items {
		if err := s.authorizeAdmissionActor(
			ctx, req.DoctorId, item.CaseNo, item.PreferredWardId,
		); err == nil {
			visible = append(visible, item)
		}
	}
	if err := s.auditRead(ctx, req.DoctorId, "PRE_ADMISSION_LIST", "pre_admission",
		"list"); err != nil {
		return nil, err
	}
	return &mra.ListPreAdmissionsResp{
		Base:          errno.OkBaseResp(),
		PreAdmissions: visible,
	}, nil
}

func (s *Service) ReservePreAdmissionBed(
	ctx context.Context, req *mra.ReservePreAdmissionBedReq,
) (*mra.ReservePreAdmissionBedResp, error) {
	if req == nil ||
		!validText(req.PreAdmissionNo, 64) ||
		!validText(req.BedId, 64) ||
		req.ExpectedVersion <= 0 ||
		!validText(req.Reason, 500) ||
		!validText(req.RequestId, 128) ||
		!validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid bed reservation request")
	}
	current, err := s.inpatient.GetPreAdmission(ctx, req.PreAdmissionNo)
	if err != nil {
		return nil, err
	}
	bed, err := s.facilities.GetBed(ctx, req.BedId)
	if err != nil {
		return nil, err
	}
	if err := s.authorizeAdmissionActor(
		ctx, req.DoctorId, current.CaseNo, bed.WardId,
	); err != nil {
		return nil, err
	}
	now := s.now().UnixMilli()
	expiresAt := req.ExpiresAtMs
	if expiresAt == 0 {
		expiresAt = now + int64(24*time.Hour/time.Millisecond)
	}
	if expiresAt <= now || expiresAt > now+int64(7*24*time.Hour/time.Millisecond) {
		return nil, errno.ErrInvalidParam.WithMsg("reservation expiry must be within seven days")
	}
	item, err := s.inpatient.ReservePreAdmissionBed(ctx, req.PreAdmissionNo, req.BedId,
		expiresAt, req.ExpectedVersion, strings.TrimSpace(req.Reason), req.DoctorId, req.RequestId)
	if err != nil {
		return nil, err
	}
	return &mra.ReservePreAdmissionBedResp{
		Base:         errno.OkBaseResp(),
		PreAdmission: item,
	}, nil
}

func (s *Service) CancelPreAdmission(
	ctx context.Context, req *mra.CancelPreAdmissionReq,
) (*mra.CancelPreAdmissionResp, error) {
	if req == nil ||
		!validText(req.PreAdmissionNo, 64) ||
		req.ExpectedVersion <= 0 ||
		!validText(req.Reason, 500) ||
		!validText(req.RequestId, 128) ||
		!validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid pre-admission cancellation")
	}
	current, err := s.inpatient.GetPreAdmission(ctx, req.PreAdmissionNo)
	if err != nil {
		return nil, err
	}
	if err := s.authorizeAdmissionActor(
		ctx, req.DoctorId, current.CaseNo, current.PreferredWardId,
	); err != nil {
		return nil, err
	}
	item, err := s.inpatient.CancelPreAdmission(ctx, req.PreAdmissionNo,
		req.ExpectedVersion, strings.TrimSpace(req.Reason), req.DoctorId, req.RequestId)
	if err != nil {
		return nil, err
	}
	return &mra.CancelPreAdmissionResp{
		Base:         errno.OkBaseResp(),
		PreAdmission: item,
	}, nil
}

func (s *Service) AdmitPreAdmission(
	ctx context.Context, req *mra.AdmitPreAdmissionReq,
) (*mra.AdmitPreAdmissionResp, error) {
	if req == nil ||
		!validText(req.PreAdmissionNo, 64) ||
		!validText(req.AttendingDoctorId, 64) ||
		!validText(req.NursingLevel, 32) ||
		!validText(req.ConditionLevel, 32) ||
		!validText(req.ChiefComplaint, 2000) ||
		!validText(req.AdmissionDiagnosis, 1000) ||
		!validText(req.Reason, 500) ||
		req.ExpectedVersion <= 0 ||
		!validText(req.RequestId, 128) ||
		!validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid pre-admission confirmation")
	}
	current, err := s.inpatient.GetPreAdmission(ctx, req.PreAdmissionNo)
	if err != nil {
		return nil, err
	}
	if err := s.authorizeAdmissionActor(
		ctx, req.DoctorId, current.CaseNo, current.PreferredWardId,
	); err != nil {
		return nil, err
	}
	if req.AttendingDoctorId != req.DoctorId {
		if err := s.requireWardAccess(ctx, req.AttendingDoctorId, current.PreferredWardId); err != nil {
			return nil, err
		}
	}
	now := s.now().UnixMilli()
	admittedAt := req.EffectiveAdmittedAtMs
	if admittedAt <= 0 {
		admittedAt = now
	}
	encounter, preAdmission, err := s.inpatient.AdmitPreAdmission(ctx, &mra.EncounterDTO{
		EncounterNo:                s.id("ENC_"),
		CaseNo:                     current.CaseNo,
		PatientId:                  current.PatientId,
		WardId:                     current.PreferredWardId,
		BedId:                      current.PreferredBedId,
		AttendingDoctorId:          req.AttendingDoctorId,
		ResponsibleNursingResource: strings.TrimSpace(req.ResponsibleNursingResource),
		NursingLevel:               strings.TrimSpace(req.NursingLevel),
		ConditionLevel:             strings.TrimSpace(req.ConditionLevel),
		ChiefComplaint:             strings.TrimSpace(req.ChiefComplaint),
		AdmissionDiagnosis:         strings.TrimSpace(req.AdmissionDiagnosis),
		Status:                     "IN_HOSPITAL",
		AdmittedAtMs:               admittedAt,
		RecordedAtMs:               now,
		Version:                    1,
		UpdatedAtMs:                now,
	}, req.PreAdmissionNo, req.ExpectedVersion, strings.TrimSpace(req.Reason),
		req.DoctorId, req.RequestId)
	if err != nil {
		return nil, err
	}
	return &mra.AdmitPreAdmissionResp{
		Base:         errno.OkBaseResp(),
		Encounter:    encounter,
		PreAdmission: preAdmission,
	}, nil
}

func (s *Service) ListBedWaitlist(
	ctx context.Context, req *mra.ListBedWaitlistReq,
) (*mra.ListBedWaitlistResp, error) {
	if req == nil ||
		!validText(req.DoctorId, 64) ||
		req.Offset < 0 ||
		(req.WardId != "" && !validText(req.WardId, 64)) ||
		(req.Status != "" && !slices.Contains([]string{"WAITING", "ALLOCATED", "CANCELLED", "EXPIRED"}, req.Status)) {
		return nil, errno.ErrInvalidParam
	}
	items, err := s.inpatient.ListBedWaitlist(
		ctx, req.WardId, req.Status, normalizedLimit(req.Limit), req.Offset,
	)
	if err != nil {
		return nil, err
	}
	visible := make([]*mra.BedWaitlistDTO, 0, len(items))
	for _, item := range items {
		if err := s.requireWardAccess(ctx, req.DoctorId, item.WardId); err == nil {
			visible = append(visible, item)
		}
	}
	if err := s.auditRead(ctx, req.DoctorId, "BED_WAITLIST_READ", "bed_waitlist",
		"list"); err != nil {
		return nil, err
	}
	return &mra.ListBedWaitlistResp{
		Base:    errno.OkBaseResp(),
		Entries: visible,
	}, nil
}

func (s *Service) ListBedCleaningTasks(
	ctx context.Context, req *mra.ListBedCleaningTasksReq,
) (*mra.ListBedCleaningTasksResp, error) {
	if req == nil ||
		!validText(req.DoctorId, 64) ||
		req.Offset < 0 ||
		(req.WardId != "" && !validText(req.WardId, 64)) ||
		(req.Status != "" && !slices.Contains(cleaningStatuses, req.Status)) {
		return nil, errno.ErrInvalidParam
	}
	items, err := s.inpatient.ListBedCleaningTasks(
		ctx, req.WardId, req.Status, normalizedLimit(req.Limit), req.Offset,
	)
	if err != nil {
		return nil, err
	}
	visible := make([]*mra.BedCleaningTaskDTO, 0, len(items))
	for _, item := range items {
		if err := s.requireWardAccess(ctx, req.DoctorId, item.WardId); err == nil {
			visible = append(visible, item)
		}
	}
	if err := s.auditRead(ctx, req.DoctorId, "BED_CLEANING_LIST", "bed_cleaning_task",
		"list"); err != nil {
		return nil, err
	}
	return &mra.ListBedCleaningTasksResp{
		Base:  errno.OkBaseResp(),
		Tasks: visible,
	}, nil
}

func (s *Service) CompleteBedCleaning(
	ctx context.Context, req *mra.CompleteBedCleaningReq,
) (*mra.CompleteBedCleaningResp, error) {
	if req == nil ||
		!validText(req.TaskId, 64) ||
		req.ExpectedVersion <= 0 ||
		!validText(req.Reason, 500) ||
		!validText(req.RequestId, 128) ||
		!validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid bed cleaning completion")
	}
	current, err := s.inpatient.GetBedCleaningTask(ctx, req.TaskId)
	if err != nil {
		return nil, err
	}
	if err := s.requireWardAccess(ctx, req.DoctorId, current.WardId); err != nil {
		return nil, err
	}
	task, bed, err := s.inpatient.CompleteBedCleaning(ctx, req.TaskId,
		req.ExpectedVersion, strings.TrimSpace(req.Reason), req.DoctorId, req.RequestId)
	if err != nil {
		return nil, err
	}
	return &mra.CompleteBedCleaningResp{
		Base: errno.OkBaseResp(),
		Task: task,
		Bed:  bed,
	}, nil
}

func (s *Service) ListBedOccupancyHistory(
	ctx context.Context, req *mra.ListBedOccupancyHistoryReq,
) (*mra.ListBedOccupancyHistoryResp, error) {
	if req == nil ||
		!validText(req.DoctorId, 64) ||
		req.Offset < 0 ||
		(req.BedId == "" && req.EncounterNo == "") ||
		(req.BedId != "" && !validText(req.BedId, 64)) ||
		(req.EncounterNo != "" && !validText(req.EncounterNo, 64)) {
		return nil, errno.ErrInvalidParam.WithMsg("bed_id or encounter_no is required")
	}
	if req.BedId != "" {
		bed, err := s.facilities.GetBed(ctx, req.BedId)
		if err != nil {
			return nil, err
		}
		if err := s.requireWardAccess(ctx, req.DoctorId, bed.WardId); err != nil {
			return nil, err
		}
	}
	if req.EncounterNo != "" {
		if err := s.requireEncounterAccess(ctx, req.DoctorId, req.EncounterNo); err != nil {
			return nil, err
		}
	}
	items, err := s.inpatient.ListBedOccupancyHistory(
		ctx, req.BedId, req.EncounterNo, normalizedLimit(req.Limit), req.Offset,
	)
	if err != nil {
		return nil, err
	}
	if err := s.auditRead(ctx, req.DoctorId, "BED_OCCUPANCY_READ", "bed_occupancy",
		"history"); err != nil {
		return nil, err
	}
	return &mra.ListBedOccupancyHistoryResp{
		Base:        errno.OkBaseResp(),
		Occupancies: items,
	}, nil
}

func (s *Service) RunInpatientLifecycleOnce(ctx context.Context) (bool, error) {
	processed := false
	var firstErr error
	if s.inpatient != nil {
		changed, err := s.inpatient.ExpireBedReservationsOnce(ctx)
		processed = processed || changed
		if err != nil {
			firstErr = err
		}
	}
	if s.organization != nil {
		changed, err := s.organization.ApplyDueAttendingDoctorChangesOnce(ctx)
		processed = processed || changed
		if firstErr == nil {
			firstErr = err
		}
	}
	return processed, firstErr
}
