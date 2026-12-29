package biz

import (
	"context"
	"slices"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

func (s *Service) UpsertDoctorWardAssignment(
	ctx context.Context, req *mra.UpsertDoctorWardAssignmentReq,
) (*mra.UpsertDoctorWardAssignmentResp, error) {
	if req == nil ||
		!isAdminActor(req.DoctorId) ||
		!validText(req.TargetDoctorId, 64) ||
		!validText(req.WardId, 64) ||
		!slices.Contains([]string{"ATTENDING", "COVERING", "CONSULTANT"}, req.AssignmentRole) ||
		!validText(req.Reason, 500) ||
		req.ValidFromMs < 0 ||
		req.ValidUntilMs < 0 ||
		(req.ValidUntilMs > 0 && req.ValidUntilMs <= req.ValidFromMs) ||
		!validText(req.RequestId, 128) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid doctor ward assignment")
	}
	if s.access == nil {
		return nil, errno.ErrInternal.WithMsg("access store is unavailable")
	}
	item, err := s.access.UpsertDoctorWardAssignment(
		ctx, req.TargetDoctorId, req.WardId, req.AssignmentRole, req.Active,
		req.ValidFromMs, req.ValidUntilMs, req.Reason, req.DoctorId, req.RequestId,
	)
	if err != nil {
		return nil, err
	}
	return &mra.UpsertDoctorWardAssignmentResp{
		Base: errno.OkBaseResp(), Assignment: item,
	}, nil
}

func (s *Service) ListDoctorWardAssignments(
	ctx context.Context, req *mra.ListDoctorWardAssignmentsReq,
) (*mra.ListDoctorWardAssignmentsResp, error) {
	if req == nil || !isAdminActor(req.OperatorId) || req.Offset < 0 {
		return nil, errno.ErrInvalidParam
	}
	items, err := s.access.ListDoctorWardAssignments(
		ctx, req.StaffId, req.WardId, req.IncludeDisabled,
		normalizedLimit(req.Limit), req.Offset,
	)
	if err != nil {
		return nil, err
	}
	return &mra.ListDoctorWardAssignmentsResp{
		Base: errno.OkBaseResp(), Assignments: items,
	}, nil
}

func (s *Service) UpsertDoctorPatientGrant(
	ctx context.Context, req *mra.UpsertDoctorPatientGrantReq,
) (*mra.UpsertDoctorPatientGrantResp, error) {
	if req == nil ||
		!isAdminActor(req.DoctorId) ||
		!validText(req.TargetDoctorId, 64) ||
		!validText(req.PatientId, 64) ||
		!validText(req.Reason, 500) ||
		req.ValidUntilMs < 0 ||
		!validText(req.RequestId, 128) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid doctor patient grant")
	}
	if s.access == nil {
		return nil, errno.ErrInternal.WithMsg("access store is unavailable")
	}
	if err := s.access.UpsertDoctorPatientGrant(
		ctx, req.TargetDoctorId, req.PatientId, req.Active,
		req.ValidUntilMs, req.Reason, req.DoctorId, req.RequestId,
	); err != nil {
		return nil, err
	}
	return &mra.UpsertDoctorPatientGrantResp{
		Base: errno.OkBaseResp(), TargetDoctorId: req.TargetDoctorId,
		PatientId: req.PatientId, Active: req.Active,
	}, nil
}

func (s *Service) ListDoctorPatientGrants(
	ctx context.Context, req *mra.ListDoctorPatientGrantsReq,
) (*mra.ListDoctorPatientGrantsResp, error) {
	if req == nil || !isAdminActor(req.OperatorId) || req.Offset < 0 {
		return nil, errno.ErrInvalidParam
	}
	items, err := s.access.ListDoctorPatientGrants(
		ctx, req.StaffId, req.PatientId, req.IncludeDisabled,
		normalizedLimit(req.Limit), req.Offset,
	)
	if err != nil {
		return nil, err
	}
	return &mra.ListDoctorPatientGrantsResp{
		Base: errno.OkBaseResp(), Grants: items,
	}, nil
}

func (s *Service) ListPatientArchives(
	ctx context.Context, req *mra.ListPatientArchivesReq,
) (*mra.ListPatientArchivesResp, error) {
	if req == nil || !validText(req.PatientId, 64) || req.Offset < 0 {
		return nil, errno.ErrInvalidParam
	}
	items, err := s.archives.ListPatientArchives(
		ctx, req.PatientId, normalizedLimit(req.Limit), req.Offset,
	)
	if err != nil {
		return nil, err
	}
	if err := s.auditRead(
		ctx, req.PatientId, "PATIENT_ARCHIVE_LIST", "patient_archive", req.PatientId,
	); err != nil {
		return nil, err
	}
	return &mra.ListPatientArchivesResp{Base: errno.OkBaseResp(), Archives: items}, nil
}
