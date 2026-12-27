package biz

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

func (s *Service) CreateInpatientCorrection(
	ctx context.Context, req *mra.CreateInpatientCorrectionReq,
) (*mra.CreateInpatientCorrectionResp, error) {
	if req == nil || !validText(req.EncounterNo, 64) ||
		!slices.Contains([]string{
			"WRONG_ADMISSION", "WRONG_BED", "WRONG_DOCTOR", "FINANCIAL",
			"CLINICAL", "DOCUMENT", "ARCHIVE",
		}, req.CorrectionType) ||
		!validText(req.Reason, 1000) ||
		!json.Valid([]byte(req.BeforeJson)) ||
		!json.Valid([]byte(req.AfterJson)) ||
		!json.Valid([]byte(req.EvidenceJson)) ||
		req.SecondaryActorId == "" || req.SecondaryActorId == req.OperatorId ||
		!validText(req.RequestId, 128) || !validText(req.OperatorId, 64) ||
		(req.CorrectionType != "WRONG_ADMISSION" &&
			!validText(req.TargetRecordId, 64)) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid correction request")
	}
	encounter, err := s.encounters.GetEncounter(ctx, req.EncounterNo)
	if err != nil {
		return nil, err
	}
	action := "CORRECTION_MANAGE"
	if req.CorrectionType == "ARCHIVE" {
		action = "ARCHIVE_CORRECTION"
	}
	authorize := func(actorID string) error {
		if slices.Contains([]string{"CLINICAL", "DOCUMENT"}, req.CorrectionType) {
			return s.requireEncounterAccess(ctx, actorID, req.EncounterNo)
		}
		return s.authorizeStaff(ctx, actorID, "", encounter.WardId, action)
	}
	if err := authorize(req.OperatorId); err != nil {
		return nil, err
	}
	if err := authorize(req.SecondaryActorId); err != nil {
		return nil, err
	}
	data := map[string]any{}
	if err := json.Unmarshal([]byte(req.AfterJson), &data); err != nil {
		return nil, errno.ErrInvalidParam.WithMsg("after_json must be an object")
	}
	before := map[string]any{}
	if err := json.Unmarshal([]byte(req.BeforeJson), &before); err != nil {
		return nil, errno.ErrInvalidParam.WithMsg("before_json must be an object")
	}
	evidence := map[string]any{}
	if err := json.Unmarshal([]byte(req.EvidenceJson), &evidence); err != nil {
		return nil, errno.ErrInvalidParam.WithMsg("evidence_json must be an object")
	}
	data["before"] = before
	data["evidence"] = evidence
	data["reason"] = strings.TrimSpace(req.Reason)
	data["target_record_id"] = req.TargetRecordId
	data["operator_id"] = req.OperatorId
	raw, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	record, updatedEncounter, err := s.corrections.CreateInpatientCorrection(ctx,
		&mra.InpatientRecordDTO{
			RecordId: s.id("IREC_"), ResourceType: "CORRECTION",
			BusinessNo:  "CORR_" + strings.ReplaceAll(s.id(""), "-", ""),
			EncounterNo: req.EncounterNo, PatientId: encounter.PatientId,
			WardId: encounter.WardId, Priority: "URGENT",
			EffectiveAtMs: s.now().UnixMilli(), DataJson: string(raw),
		}, req.CorrectionType, req.SecondaryActorId, req.OperatorId, req.RequestId)
	if err != nil {
		return nil, err
	}
	return &mra.CreateInpatientCorrectionResp{
		Base: errno.OkBaseResp(), Correction: record, Encounter: updatedEncounter,
	}, nil
}
