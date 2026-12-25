package biz

import (
	"context"
	"strings"

	ca "github.com/neu-software-practice/unmanned-hospital/kitex_gen/caseassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

func (s *Service) authorizeOrganizationMaster(ctx context.Context, operatorID, action string) error {
	if operatorID == "TECH_ADMIN" {
		return nil
	}
	return s.authorizeStaff(ctx, operatorID, "", "", action)
}

func (s *Service) CreateCampus(
	ctx context.Context, req *ca.CreateCampusReq,
) (*ca.CreateCampusResp, error) {
	if req == nil || !validText(req.Name, 128) ||
		!validText(req.RequestId, 128) || !validText(req.OperatorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid campus request")
	}
	if err := s.authorizeOrganizationMaster(
		ctx, req.OperatorId, "ORG_MASTER_MANAGE",
	); err != nil {
		return nil, err
	}
	now := s.now().UnixMilli()
	item, err := s.organization.CreateCampus(ctx, &ca.CampusDTO{
		CampusId: s.id("CAMPUS_"), Name: strings.TrimSpace(req.Name),
		Status: "ACTIVE", Version: 1, CreatedAtMs: now, UpdatedAtMs: now,
	}, req.OperatorId, req.RequestId)
	if err != nil {
		return nil, err
	}
	return &ca.CreateCampusResp{Base: errno.OkBaseResp(), Campus: item}, nil
}

func (s *Service) ListCampuses(
	ctx context.Context, req *ca.ListCampusesReq,
) (*ca.ListCampusesResp, error) {
	if req == nil || !validText(req.OperatorId, 64) || req.Offset < 0 {
		return nil, errno.ErrInvalidParam
	}
	if err := s.authorizeOrganizationMaster(
		ctx, req.OperatorId, "ORG_MASTER_VIEW",
	); err != nil {
		return nil, err
	}
	items, err := s.organization.ListCampuses(
		ctx, req.IncludeDisabled, normalizedLimit(req.Limit), req.Offset,
	)
	if err != nil {
		return nil, err
	}
	return &ca.ListCampusesResp{Base: errno.OkBaseResp(), Campuses: items}, nil
}

func (s *Service) CreateDepartment(
	ctx context.Context, req *ca.CreateDepartmentReq,
) (*ca.CreateDepartmentResp, error) {
	if req == nil || !validText(req.CampusId, 64) ||
		!validText(req.Name, 128) || !validText(req.RequestId, 128) ||
		!validText(req.OperatorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid department request")
	}
	if err := s.authorizeOrganizationMaster(
		ctx, req.OperatorId, "ORG_MASTER_MANAGE",
	); err != nil {
		return nil, err
	}
	now := s.now().UnixMilli()
	item, err := s.organization.CreateDepartment(ctx, &ca.DepartmentDTO{
		DepartmentId: s.id("DEPT_"), CampusId: req.CampusId,
		Name: strings.TrimSpace(req.Name), Status: "ACTIVE", Version: 1,
		CreatedAtMs: now, UpdatedAtMs: now,
	}, req.OperatorId, req.RequestId)
	if err != nil {
		return nil, err
	}
	return &ca.CreateDepartmentResp{
		Base: errno.OkBaseResp(), Department: item,
	}, nil
}

func (s *Service) SetDepartmentDisabled(
	ctx context.Context, req *ca.SetDepartmentDisabledReq,
) (*ca.SetDepartmentDisabledResp, error) {
	if req == nil || !validText(req.DepartmentId, 64) ||
		req.ExpectedVersion <= 0 || !validText(req.Reason, 500) ||
		!validText(req.RequestId, 128) || !validText(req.OperatorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid department status request")
	}
	if err := s.authorizeOrganizationMaster(
		ctx, req.OperatorId, "ORG_MASTER_MANAGE",
	); err != nil {
		return nil, err
	}
	item, err := s.organization.SetDepartmentDisabled(ctx, req.DepartmentId,
		req.Disabled, req.ExpectedVersion, strings.TrimSpace(req.Reason),
		req.OperatorId, req.RequestId)
	if err != nil {
		return nil, err
	}
	return &ca.SetDepartmentDisabledResp{
		Base: errno.OkBaseResp(), Department: item,
	}, nil
}

func (s *Service) ListDepartments(
	ctx context.Context, req *ca.ListDepartmentsReq,
) (*ca.ListDepartmentsResp, error) {
	if req == nil || !validText(req.OperatorId, 64) || req.Offset < 0 ||
		(req.CampusId != "" && !validText(req.CampusId, 64)) {
		return nil, errno.ErrInvalidParam
	}
	if err := s.authorizeOrganizationMaster(
		ctx, req.OperatorId, "ORG_MASTER_VIEW",
	); err != nil {
		return nil, err
	}
	items, err := s.organization.ListDepartments(
		ctx, req.CampusId, req.IncludeDisabled, normalizedLimit(req.Limit), req.Offset,
	)
	if err != nil {
		return nil, err
	}
	return &ca.ListDepartmentsResp{
		Base: errno.OkBaseResp(), Departments: items,
	}, nil
}
