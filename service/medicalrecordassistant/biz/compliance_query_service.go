package biz

import (
	"context"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

func (s *Service) authorizeComplianceQuery(
	ctx context.Context, operatorID, action string,
) error {
	if operatorID == "TECH_ADMIN" {
		return nil
	}
	return s.authorizeStaff(ctx, operatorID, "", "", action)
}

func (s *Service) ListInpatientAudit(
	ctx context.Context, req *mra.ListInpatientAuditReq,
) (*mra.ListInpatientAuditResp, error) {
	if req == nil || req.FromMs < 0 || req.ToMs < req.FromMs ||
		!validText(req.OperatorId, 64) || req.Offset < 0 {
		return nil, errno.ErrInvalidParam
	}
	if err := s.authorizeComplianceQuery(
		ctx, req.OperatorId, "AUDIT_VIEW",
	); err != nil {
		return nil, err
	}
	if s.complianceQueries == nil {
		return nil, errno.ErrNotFound.WithMsg("compliance query store is not configured")
	}
	events, err := s.complianceQueries.ListInpatientAudit(
		ctx, req.FromMs, req.ToMs, req.Action, req.ResourceType,
		req.ResourceId, normalizedLimit(req.Limit), req.Offset,
	)
	if err != nil {
		return nil, err
	}
	return &mra.ListInpatientAuditResp{
		Base: errno.OkBaseResp(), Events: events,
	}, nil
}

func (s *Service) ListCaseRevisions(
	ctx context.Context, req *mra.ListCaseRevisionsReq,
) (*mra.ListCaseRevisionsResp, error) {
	if req == nil || !validText(req.CaseNo, 64) ||
		!validText(req.OperatorId, 64) || req.Offset < 0 {
		return nil, errno.ErrInvalidParam
	}
	if err := s.authorizeComplianceQuery(
		ctx, req.OperatorId, "CASE_REVISION_VIEW",
	); err != nil {
		return nil, err
	}
	if s.complianceQueries == nil {
		return nil, errno.ErrNotFound.WithMsg("compliance query store is not configured")
	}
	revisions, err := s.complianceQueries.ListCaseRevisions(
		ctx, req.CaseNo, normalizedLimit(req.Limit), req.Offset,
	)
	if err != nil {
		return nil, err
	}
	return &mra.ListCaseRevisionsResp{
		Base: errno.OkBaseResp(), Revisions: revisions,
	}, nil
}
