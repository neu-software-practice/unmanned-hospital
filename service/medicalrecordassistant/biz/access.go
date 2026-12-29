package biz

import (
	"context"

	"github.com/bytedance/gopkg/cloud/metainfo"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/pkg/idgen"
)

func (s *Service) auditRead(
	ctx context.Context, actorID, action, resourceType, resourceID string,
) error {
	if s.access == nil {
		return nil
	}
	requestID, _ := metainfo.GetPersistentValue(ctx, "x-request-id")
	if requestID == "" {
		requestID, _ = metainfo.GetValue(ctx, "x-request-id")
	}
	if requestID == "" {
		requestID = idgen.NewEventID()
	}
	return s.access.AuditAccess(
		ctx, actorID, action, resourceType, resourceID, requestID,
	)
}

func (s *Service) requireWardAccess(ctx context.Context, doctorID, wardID string) error {
	if s.access == nil {
		return nil
	}
	return s.access.RequireWardAccess(ctx, doctorID, wardID)
}

func (s *Service) requirePatientAccess(ctx context.Context, doctorID, patientID string) error {
	if s.access == nil {
		return nil
	}
	return s.access.RequirePatientAccess(ctx, doctorID, patientID)
}

func (s *Service) requireCaseAccess(ctx context.Context, doctorID, caseNo string) error {
	if s.access == nil {
		return nil
	}
	return s.access.RequireCaseAccess(ctx, doctorID, caseNo)
}

func (s *Service) requireEncounterAccess(ctx context.Context, doctorID, encounterNo string) error {
	if s.access == nil {
		return nil
	}
	return s.access.RequireEncounterAccess(ctx, doctorID, encounterNo)
}

func (s *Service) authorizeAdmissionActor(
	ctx context.Context, actorID, caseNo, wardID string,
) error {
	caseAllowed := caseNo == "" || s.requireCaseAccess(ctx, actorID, caseNo) == nil
	wardAllowed := wardID == "" || s.requireWardAccess(ctx, actorID, wardID) == nil
	if caseAllowed && wardAllowed {
		return nil
	}
	if wardID != "" &&
		s.authorizeStaff(
			ctx, actorID, "REGISTRAR", wardID, "ADMISSION_MANAGE",
		) == nil {
		return nil
	}
	return errno.ErrNotFound
}

func (s *Service) requireDocumentAccess(ctx context.Context, doctorID, documentID string) error {
	if s.access == nil {
		return nil
	}
	return s.access.RequireDocumentAccess(ctx, doctorID, documentID)
}

func (s *Service) requireCareTaskAccess(ctx context.Context, doctorID, taskID string) error {
	if s.access == nil {
		return nil
	}
	return s.access.RequireCareTaskAccess(ctx, doctorID, taskID)
}
