package biz

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

func (s *Service) CreateInpatientCarePlan(
	ctx context.Context, req *mra.CreateInpatientCarePlanReq,
) (*mra.CreateInpatientCarePlanResp, error) {
	if req == nil || !validText(req.EncounterNo, 64) ||
		!validText(req.NursingDiagnosis, 1000) ||
		!json.Valid([]byte(req.GoalsJson)) ||
		!json.Valid([]byte(req.InterventionsJson)) ||
		req.EffectiveFromMs < 0 ||
		!validText(req.RequestId, 128) || !validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid nursing care plan")
	}
	encounter, err := s.encounters.GetEncounter(ctx, req.EncounterNo)
	if err != nil {
		return nil, err
	}
	if err := s.authorizeClinicalActor(ctx, req.DoctorId, "OBSERVATION",
		req.EncounterNo, encounter.WardId, "CARE_PLAN_MANAGE"); err != nil {
		return nil, err
	}
	effective := req.EffectiveFromMs
	if effective <= 0 {
		effective = s.now().UnixMilli()
	}
	plan, err := s.carePlans.CreateInpatientCarePlan(ctx, &mra.InpatientCarePlanDTO{
		CarePlanId: s.id("CPLAN_"), EncounterNo: req.EncounterNo,
		PatientId: encounter.PatientId, WardId: encounter.WardId,
		NursingDiagnosis: strings.TrimSpace(req.NursingDiagnosis),
		GoalsJson:        req.GoalsJson, InterventionsJson: req.InterventionsJson,
		Status: "ACTIVE", EffectiveFromMs: effective, Version: 1,
		CreatedBy: req.DoctorId, CreatedAtMs: s.now().UnixMilli(),
		UpdatedAtMs: s.now().UnixMilli(),
	}, req.DoctorId, req.RequestId)
	if err != nil {
		return nil, err
	}
	return &mra.CreateInpatientCarePlanResp{
		Base: errno.OkBaseResp(), Plan: plan,
	}, nil
}

func (s *Service) CompleteInpatientCarePlan(
	ctx context.Context, req *mra.CompleteInpatientCarePlanReq,
) (*mra.CompleteInpatientCarePlanResp, error) {
	if req == nil || !validText(req.CarePlanId, 64) ||
		!slices.Contains([]string{"COMPLETED", "CANCELLED"}, req.Status) ||
		req.ExpectedVersion <= 0 || !validText(req.Reason, 500) ||
		!validText(req.RequestId, 128) || !validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid care plan completion")
	}
	current, err := s.carePlans.GetInpatientCarePlan(ctx, req.CarePlanId)
	if err != nil {
		return nil, err
	}
	if err := s.authorizeClinicalActor(ctx, req.DoctorId, "OBSERVATION",
		current.EncounterNo, current.WardId, "CARE_PLAN_MANAGE"); err != nil {
		return nil, err
	}
	plan, err := s.carePlans.CompleteInpatientCarePlan(ctx, req.CarePlanId,
		req.Status, req.ExpectedVersion, strings.TrimSpace(req.Reason),
		req.DoctorId, req.RequestId)
	if err != nil {
		return nil, err
	}
	return &mra.CompleteInpatientCarePlanResp{
		Base: errno.OkBaseResp(), Plan: plan,
	}, nil
}

func (s *Service) ListInpatientCarePlans(
	ctx context.Context, req *mra.ListInpatientCarePlansReq,
) (*mra.ListInpatientCarePlansResp, error) {
	if req == nil || !validText(req.EncounterNo, 64) ||
		!validText(req.DoctorId, 64) || req.Offset < 0 {
		return nil, errno.ErrInvalidParam
	}
	encounter, err := s.encounters.GetEncounter(ctx, req.EncounterNo)
	if err != nil {
		return nil, err
	}
	if err := s.authorizeClinicalActor(ctx, req.DoctorId, "OBSERVATION",
		req.EncounterNo, encounter.WardId, "CARE_PLAN_VIEW"); err != nil {
		return nil, err
	}
	plans, err := s.carePlans.ListInpatientCarePlans(ctx, req.EncounterNo,
		req.IncludeEnded, normalizedLimit(req.Limit), req.Offset)
	if err != nil {
		return nil, err
	}
	return &mra.ListInpatientCarePlansResp{
		Base: errno.OkBaseResp(), Plans: plans,
	}, nil
}

func (s *Service) RecordInpatientEducation(
	ctx context.Context, req *mra.RecordInpatientEducationReq,
) (*mra.RecordInpatientEducationResp, error) {
	if req == nil || !validText(req.EncounterNo, 64) ||
		!validText(req.Topic, 256) ||
		!json.Valid([]byte(req.ContentJson)) ||
		req.DeliveredAtMs <= 0 || req.DeliveredAtMs > s.now().UnixMilli()+300_000 ||
		!slices.Contains([]string{
			"NOT_ASSESSED", "NOT_UNDERSTOOD", "PARTIAL", "UNDERSTOOD",
		}, req.UnderstandingLevel) ||
		!json.Valid([]byte(req.PatientResponseJson)) ||
		req.NextReviewAtMs < 0 ||
		!validText(req.RequestId, 128) || !validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid patient education")
	}
	encounter, err := s.encounters.GetEncounter(ctx, req.EncounterNo)
	if err != nil {
		return nil, err
	}
	if err := s.authorizeClinicalActor(ctx, req.DoctorId, "OBSERVATION",
		req.EncounterNo, encounter.WardId, "PATIENT_EDUCATION_MANAGE"); err != nil {
		return nil, err
	}
	education, err := s.carePlans.RecordInpatientEducation(ctx,
		&mra.InpatientEducationDTO{
			EducationId: s.id("EDU_"), EncounterNo: req.EncounterNo,
			PatientId: encounter.PatientId, WardId: encounter.WardId,
			Topic: strings.TrimSpace(req.Topic), ContentJson: req.ContentJson,
			DeliveredBy: req.DoctorId, DeliveredAtMs: req.DeliveredAtMs,
			UnderstandingLevel:  req.UnderstandingLevel,
			PatientResponseJson: req.PatientResponseJson,
			NextReviewAtMs:      req.NextReviewAtMs, CreatedAtMs: s.now().UnixMilli(),
		}, req.DoctorId, req.RequestId)
	if err != nil {
		return nil, err
	}
	return &mra.RecordInpatientEducationResp{
		Base: errno.OkBaseResp(), Education: education,
	}, nil
}

func (s *Service) ListInpatientEducation(
	ctx context.Context, req *mra.ListInpatientEducationReq,
) (*mra.ListInpatientEducationResp, error) {
	if req == nil || !validText(req.EncounterNo, 64) ||
		!validText(req.DoctorId, 64) || req.Offset < 0 {
		return nil, errno.ErrInvalidParam
	}
	encounter, err := s.encounters.GetEncounter(ctx, req.EncounterNo)
	if err != nil {
		return nil, err
	}
	if err := s.authorizeClinicalActor(ctx, req.DoctorId, "OBSERVATION",
		req.EncounterNo, encounter.WardId, "PATIENT_EDUCATION_VIEW"); err != nil {
		return nil, err
	}
	records, err := s.carePlans.ListInpatientEducation(ctx, req.EncounterNo,
		normalizedLimit(req.Limit), req.Offset)
	if err != nil {
		return nil, err
	}
	return &mra.ListInpatientEducationResp{
		Base: errno.OkBaseResp(), Records: records,
	}, nil
}
