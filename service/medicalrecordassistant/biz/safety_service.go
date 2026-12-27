package biz

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

func (s *Service) ReportInpatientSafetyIncident(
	ctx context.Context, req *mra.ReportInpatientSafetyIncidentReq,
) (*mra.ReportInpatientSafetyIncidentResp, error) {
	if req == nil ||
		!slices.Contains([]string{"ADVERSE_EVENT", "OCCUPATIONAL_EXPOSURE"}, req.IncidentType) ||
		!validText(req.Category, 128) ||
		!slices.Contains([]string{"LOW", "MEDIUM", "HIGH", "CRITICAL"}, req.Severity) ||
		req.OccurredAtMs <= 0 || req.DiscoveredAtMs < req.OccurredAtMs ||
		req.DiscoveredAtMs > s.now().UnixMilli()+300_000 ||
		!validText(req.ReporterId, 64) ||
		!validText(req.Description, 4000) ||
		!validText(req.ImmediateAction, 2000) ||
		!validText(req.RequestId, 128) ||
		!validText(req.OperatorId, 64) ||
		(req.EncounterNo == "" && req.IncidentType == "ADVERSE_EVENT") {
		return nil, errno.ErrInvalidParam.WithMsg("invalid safety incident report")
	}
	wardID := ""
	if req.EncounterNo != "" {
		encounter, err := s.encounters.GetEncounter(ctx, req.EncounterNo)
		if err != nil {
			return nil, err
		}
		wardID = encounter.WardId
	}
	action := "SAFETY_EVENT_REPORT"
	if req.IncidentType == "OCCUPATIONAL_EXPOSURE" {
		action = "OCCUPATIONAL_EXPOSURE_REPORT"
	}
	if err := s.authorizeClinicalStaff(ctx, req.OperatorId, "", wardID, action); err != nil {
		return nil, err
	}
	if req.RelatedRecordId != "" {
		related, err := s.clinical.GetInpatientRecord(ctx, req.RelatedRecordId)
		if err != nil {
			return nil, err
		}
		if req.EncounterNo != "" && related.EncounterNo != req.EncounterNo {
			return nil, errno.ErrInvalidParam.WithMsg("related record does not belong to encounter")
		}
	}
	data, err := json.Marshal(map[string]any{
		"category": req.Category, "severity": req.Severity,
		"occurred_at_ms": req.OccurredAtMs, "discovered_at_ms": req.DiscoveredAtMs,
		"reporter_id": req.ReporterId, "description": req.Description,
		"immediate_action": req.ImmediateAction, "related_record_id": req.RelatedRecordId,
		"reported_at_ms": s.now().UnixMilli(), "source": "MANUAL_REPORT",
	})
	if err != nil {
		return nil, err
	}
	incident, err := s.clinical.CreateInpatientRecord(ctx, &mra.InpatientRecordDTO{
		RecordId: s.id("IREC_"), ResourceType: req.IncidentType,
		BusinessNo:  "SAFE_" + strings.ReplaceAll(s.id(""), "-", ""),
		EncounterNo: req.EncounterNo, Priority: "URGENT",
		EffectiveAtMs: req.OccurredAtMs, DataJson: string(data),
	}, "OPEN", "", req.OperatorId, req.RequestId)
	if err != nil {
		return nil, err
	}
	return &mra.ReportInpatientSafetyIncidentResp{
		Base: errno.OkBaseResp(), Incident: incident,
	}, nil
}

func (s *Service) InvestigateInpatientSafetyIncident(
	ctx context.Context, req *mra.InvestigateInpatientSafetyIncidentReq,
) (*mra.InvestigateInpatientSafetyIncidentResp, error) {
	if req == nil ||
		!validText(req.RecordId, 64) ||
		!validText(req.Investigation, 4000) ||
		!validText(req.RootCause, 4000) ||
		len(req.CorrectiveActions) == 0 ||
		req.DueAtMs <= s.now().UnixMilli() ||
		!validText(req.RequestId, 128) ||
		!validText(req.OperatorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid safety investigation")
	}
	actions := cleanList(req.CorrectiveActions)
	if len(actions) == 0 || len(actions) > 50 {
		return nil, errno.ErrInvalidParam.WithMsg("one to fifty corrective actions are required")
	}
	incident, err := s.clinical.GetInpatientRecord(ctx, req.RecordId)
	if err != nil {
		return nil, err
	}
	if incident.ResourceType != "ADVERSE_EVENT" &&
		incident.ResourceType != "OCCUPATIONAL_EXPOSURE" {
		return nil, errno.ErrInvalidParam.WithMsg("record is not a safety incident")
	}
	if err := s.authorizeClinicalStaff(ctx, req.OperatorId, "", incident.WardId,
		"SAFETY_EVENT_INVESTIGATE"); err != nil {
		return nil, err
	}
	data := map[string]any{}
	if err := json.Unmarshal([]byte(incident.DataJson), &data); err != nil {
		return nil, err
	}
	severity := stringValue(data["severity"])
	if slices.Contains([]string{"HIGH", "CRITICAL"}, severity) {
		if req.SecondaryActorId == "" || req.SecondaryActorId == req.OperatorId {
			return nil, errno.ErrInvalidParam.WithMsg(
				"high-severity investigation requires an independent second reviewer",
			)
		}
		if err := s.authorizeClinicalStaff(ctx, req.SecondaryActorId, "", incident.WardId,
			"SAFETY_EVENT_INVESTIGATE"); err != nil {
			return nil, err
		}
	}
	data["investigation"] = map[string]any{
		"investigator_id":    req.OperatorId,
		"investigation":      req.Investigation,
		"root_cause":         req.RootCause,
		"corrective_actions": actions,
		"due_at_ms":          req.DueAtMs,
		"secondary_actor_id": req.SecondaryActorId,
		"investigated_at_ms": s.now().UnixMilli(),
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	updated, followUps, err := s.safety.InvestigateInpatientSafetyIncident(ctx,
		req.RecordId, string(raw), actions, req.DueAtMs, req.OperatorId,
		req.SecondaryActorId, req.RequestId)
	if err != nil {
		return nil, err
	}
	return &mra.InvestigateInpatientSafetyIncidentResp{
		Base: errno.OkBaseResp(), Incident: updated, FollowUpRecordIds: followUps,
	}, nil
}
