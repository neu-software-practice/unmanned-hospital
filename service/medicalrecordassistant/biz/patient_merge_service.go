package biz

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

func (s *Service) authorizePatientMerge(
	ctx context.Context, actorID, action string,
) error {
	if actorID == "TECH_ADMIN" {
		return nil
	}
	return s.authorizeStaff(ctx, actorID, "", "", action)
}

func (s *Service) CreatePatientMergeCandidate(
	ctx context.Context, req *mra.CreatePatientMergeCandidateReq,
) (*mra.CreatePatientMergeCandidateResp, error) {
	if req == nil || !validText(req.SourcePatientId, 64) ||
		!validText(req.TargetPatientId, 64) ||
		req.SourcePatientId == req.TargetPatientId ||
		!validText(req.Reason, 1000) || !json.Valid([]byte(req.EvidenceJson)) ||
		!validText(req.RequestId, 128) || !validText(req.OperatorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid patient merge candidate")
	}
	if err := s.authorizePatientMerge(
		ctx, req.OperatorId, "PATIENT_MERGE_MANAGE",
	); err != nil {
		return nil, err
	}
	if s.patientMerges == nil {
		return nil, errno.ErrNotFound.WithMsg("patient merge storage is not configured")
	}
	now := s.now().UnixMilli()
	item, err := s.patientMerges.CreatePatientMergeCandidate(
		ctx, &mra.PatientMergeCandidateDTO{
			CandidateId: s.id("PMERGE_"), SourcePatientId: req.SourcePatientId,
			TargetPatientId: req.TargetPatientId,
			Reason:          strings.TrimSpace(req.Reason),
			EvidenceJson:    req.EvidenceJson, Status: "PENDING", Version: 1,
			CreatedBy: req.OperatorId, CreatedAtMs: now,
		}, req.RequestId,
	)
	if err != nil {
		return nil, err
	}
	return &mra.CreatePatientMergeCandidateResp{
		Base: errno.OkBaseResp(), Candidate: item,
	}, nil
}

func (s *Service) DecidePatientMergeCandidate(
	ctx context.Context, req *mra.DecidePatientMergeCandidateReq,
) (*mra.DecidePatientMergeCandidateResp, error) {
	if req == nil || !validText(req.CandidateId, 64) ||
		!slices.Contains([]string{"APPROVE", "REJECT"}, req.Action) ||
		req.ExpectedVersion <= 0 || !validText(req.Reason, 1000) ||
		!validText(req.SecondaryActorId, 64) ||
		req.SecondaryActorId == req.OperatorId ||
		!validText(req.RequestId, 128) || !validText(req.OperatorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid patient merge decision")
	}
	if err := s.authorizePatientMerge(
		ctx, req.OperatorId, "PATIENT_MERGE_APPROVE",
	); err != nil {
		return nil, err
	}
	if err := s.authorizePatientMerge(
		ctx, req.SecondaryActorId, "PATIENT_MERGE_APPROVE",
	); err != nil {
		return nil, err
	}
	if s.patientMerges == nil {
		return nil, errno.ErrNotFound.WithMsg("patient merge storage is not configured")
	}
	item, err := s.patientMerges.DecidePatientMergeCandidate(
		ctx, req.CandidateId, req.Action, req.ExpectedVersion,
		strings.TrimSpace(req.Reason), req.SecondaryActorId,
		req.OperatorId, req.RequestId,
	)
	if err != nil {
		return nil, err
	}
	return &mra.DecidePatientMergeCandidateResp{
		Base: errno.OkBaseResp(), Candidate: item,
	}, nil
}

func (s *Service) ListPatientMergeCandidates(
	ctx context.Context, req *mra.ListPatientMergeCandidatesReq,
) (*mra.ListPatientMergeCandidatesResp, error) {
	if req == nil || !validText(req.OperatorId, 64) || req.Offset < 0 ||
		(req.Status != "" && !slices.Contains(
			[]string{"PENDING", "APPROVED", "REJECTED"}, req.Status,
		)) {
		return nil, errno.ErrInvalidParam
	}
	if err := s.authorizePatientMerge(
		ctx, req.OperatorId, "PATIENT_MERGE_VIEW",
	); err != nil {
		return nil, err
	}
	if s.patientMerges == nil {
		return nil, errno.ErrNotFound.WithMsg("patient merge storage is not configured")
	}
	items, err := s.patientMerges.ListPatientMergeCandidates(
		ctx, req.Status, normalizedLimit(req.Limit), req.Offset,
	)
	if err != nil {
		return nil, err
	}
	return &mra.ListPatientMergeCandidatesResp{
		Base: errno.OkBaseResp(), Candidates: items,
	}, nil
}
