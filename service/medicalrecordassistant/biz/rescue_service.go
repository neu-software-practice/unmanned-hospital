package biz

import (
	"context"
	"encoding/json"
	"strings"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

func (s *Service) CreateInpatientRescue(
	ctx context.Context, req *mra.CreateInpatientRescueReq,
) (*mra.CreateInpatientRescueResp, error) {
	if req == nil || !validText(req.EncounterNo, 64) ||
		!validText(req.Reason, 2000) || len(req.TeamIds) == 0 ||
		req.StartedAtMs <= 0 || req.StartedAtMs > s.now().UnixMilli()+300_000 ||
		!json.Valid([]byte(req.InitialJson)) ||
		!validText(req.RequestId, 128) || !validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid rescue request")
	}
	encounter, err := s.encounters.GetEncounter(ctx, req.EncounterNo)
	if err != nil {
		return nil, err
	}
	if err := s.requireEncounterAccess(ctx, req.DoctorId, req.EncounterNo); err != nil {
		if err := s.authorizeClinicalStaff(ctx, req.DoctorId, "", encounter.WardId,
			"RESCUE_MANAGE"); err != nil {
			return nil, err
		}
	}
	data, _ := json.Marshal(map[string]any{
		"reason": req.Reason, "team_ids": cleanList(req.TeamIds),
		"started_at_ms": req.StartedAtMs, "initial": json.RawMessage(req.InitialJson),
		"entries": []any{},
	})
	record, err := s.clinical.CreateInpatientRecord(ctx, &mra.InpatientRecordDTO{
		RecordId: s.id("IREC_"), ResourceType: "RESCUE",
		BusinessNo:  "RESCUE_" + strings.ReplaceAll(s.id(""), "-", ""),
		EncounterNo: req.EncounterNo, PatientId: encounter.PatientId,
		WardId: encounter.WardId, Priority: "RESCUE",
		EffectiveAtMs: req.StartedAtMs, DataJson: string(data),
	}, "IN_PROGRESS", "", req.DoctorId, req.RequestId)
	if err != nil {
		return nil, err
	}
	return &mra.CreateInpatientRescueResp{
		Base: errno.OkBaseResp(), Rescue: record,
	}, nil
}

func (s *Service) AppendInpatientRescue(
	ctx context.Context, req *mra.AppendInpatientRescueReq,
) (*mra.AppendInpatientRescueResp, error) {
	if req == nil || !validText(req.RecordId, 64) ||
		req.OccurredAtMs <= 0 || req.OccurredAtMs > s.now().UnixMilli()+300_000 ||
		len(req.ParticipantIds) == 0 ||
		!json.Valid([]byte(req.ContentJson)) ||
		req.ExpectedVersion <= 0 || !validText(req.RequestId, 128) ||
		!validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid rescue entry")
	}
	current, err := s.clinical.GetInpatientRecord(ctx, req.RecordId)
	if err != nil {
		return nil, err
	}
	if current.ResourceType != "RESCUE" || current.Status != "IN_PROGRESS" {
		return nil, errno.ErrInvalidParam.WithMsg("rescue is not in progress")
	}
	if err := s.requireEncounterAccess(ctx, req.DoctorId, current.EncounterNo); err != nil {
		return nil, err
	}
	rescue, err := s.rescues.AppendInpatientRescue(ctx, req.RecordId,
		req.OccurredAtMs, cleanList(req.ParticipantIds), req.ContentJson,
		req.ExpectedVersion, req.DoctorId, req.RequestId)
	if err != nil {
		return nil, err
	}
	return &mra.AppendInpatientRescueResp{
		Base: errno.OkBaseResp(), Rescue: rescue,
	}, nil
}

func (s *Service) CompleteInpatientRescue(
	ctx context.Context, req *mra.CompleteInpatientRescueReq,
) (*mra.CompleteInpatientRescueResp, error) {
	if req == nil || !validText(req.RecordId, 64) ||
		req.EndedAtMs <= 0 || req.EndedAtMs > s.now().UnixMilli()+300_000 ||
		!validText(req.Outcome, 128) || !validText(req.Summary, 8000) ||
		len(req.ReviewerIds) == 0 || req.ExpectedVersion <= 0 ||
		!validText(req.RequestId, 128) || !validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid rescue completion")
	}
	current, err := s.clinical.GetInpatientRecord(ctx, req.RecordId)
	if err != nil {
		return nil, err
	}
	if current.ResourceType != "RESCUE" || current.Status != "IN_PROGRESS" {
		return nil, errno.ErrInvalidParam.WithMsg("rescue is not in progress")
	}
	currentData := map[string]any{}
	_ = json.Unmarshal([]byte(current.DataJson), &currentData)
	startedAt := int64Value(currentData["started_at_ms"])
	if req.EndedAtMs < startedAt {
		return nil, errno.ErrInvalidParam.WithMsg("rescue cannot end before it started")
	}
	reviewers := cleanList(req.ReviewerIds)
	if len(reviewers) == 0 {
		return nil, errno.ErrInvalidParam.WithMsg("at least one participating doctor must review")
	}
	if err := s.requireEncounterAccess(ctx, req.DoctorId, current.EncounterNo); err != nil {
		return nil, err
	}
	patch, _ := json.Marshal(map[string]any{
		"ended_at_ms": req.EndedAtMs, "outcome": req.Outcome, "summary": req.Summary,
		"reviewer_ids": reviewers, "completed_by": req.DoctorId,
	})
	result, err := s.TransitionInpatientRecord(ctx, &mra.TransitionInpatientRecordReq{
		RecordId: req.RecordId, Action: "COMPLETE", ExpectedVersion: req.ExpectedVersion,
		Reason: "抢救结束复核", DataJson: string(patch), RequestId: req.RequestId,
		DoctorId: req.DoctorId,
	})
	if err != nil {
		return nil, err
	}
	return &mra.CompleteInpatientRescueResp{
		Base: errno.OkBaseResp(), Rescue: result.Record,
	}, nil
}
