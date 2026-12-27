package biz

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

func (s *Service) TerminateInpatientStay(
	ctx context.Context, req *mra.TerminateInpatientStayReq,
) (*mra.TerminateInpatientStayResp, error) {
	if req == nil || !validText(req.EncounterNo, 64) ||
		!slices.Contains([]string{"DEATH", "TRANSFER", "AUTO_DISCHARGE"}, req.TerminationType) ||
		req.OccurredAtMs <= 0 || req.OccurredAtMs > s.now().UnixMilli()+300_000 ||
		!validText(req.Reason, 1000) ||
		!json.Valid([]byte(req.SummaryJson)) ||
		!json.Valid([]byte(req.NotificationEvidenceJson)) ||
		!validText(req.RequestId, 128) || !validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid terminal stay request")
	}
	encounter, err := s.encounters.GetEncounter(ctx, req.EncounterNo)
	if err != nil {
		return nil, err
	}
	if err := s.authorizeClinicalActor(ctx, req.DoctorId, "DEATH_RECORD",
		req.EncounterNo, encounter.WardId, "INPATIENT_TERMINATION"); err != nil {
		return nil, err
	}
	evidence := map[string]any{}
	if err := json.Unmarshal([]byte(req.NotificationEvidenceJson), &evidence); err != nil ||
		len(evidence) == 0 {
		return nil, errno.ErrInvalidParam.WithMsg("notification/risk evidence is required")
	}
	if req.TerminationType == "TRANSFER" {
		if !validText(req.ReceiverConfirmation, 128) {
			return nil, errno.ErrInvalidParam.WithMsg(
				"transfer requires receiving facility confirmation",
			)
		}
	} else {
		if req.SecondaryActorId == "" || req.SecondaryActorId == req.DoctorId {
			return nil, errno.ErrInvalidParam.WithMsg(
				"death and automatic discharge require an independent second reviewer",
			)
		}
		if err := s.authorizeClinicalActor(ctx, req.SecondaryActorId, "DEATH_RECORD",
			req.EncounterNo, encounter.WardId, "INPATIENT_TERMINATION"); err != nil {
			return nil, err
		}
	}
	if req.TerminationType == "AUTO_DISCHARGE" {
		explained, _ := evidence["risk_explained"].(bool)
		patientConfirmed, _ := evidence["patient_or_family_confirmed"].(bool)
		if !explained || !patientConfirmed {
			return nil, errno.ErrInvalidParam.WithMsg(
				"automatic discharge requires risk explanation and patient/family confirmation",
			)
		}
	}
	resourceType, status, prefix := "DEATH_RECORD", "DECEASED", "DEATH_"
	if req.TerminationType == "TRANSFER" {
		resourceType, status, prefix = "TRANSFER", "TRANSFERRED", "TRANSFER_"
	} else if req.TerminationType == "AUTO_DISCHARGE" {
		resourceType, status, prefix = "DISCHARGE_APPLICATION", "LEFT_AGAINST_ADVICE", "AUTO_DISCHARGE_"
	}
	data, err := json.Marshal(map[string]any{
		"termination_type": req.TerminationType, "reason": strings.TrimSpace(req.Reason),
		"summary":               json.RawMessage(req.SummaryJson),
		"notification_evidence": json.RawMessage(req.NotificationEvidenceJson),
		"receiver_confirmation": req.ReceiverConfirmation,
		"recorded_at_ms":        s.now().UnixMilli(),
	})
	if err != nil {
		return nil, err
	}
	updatedEncounter, record, err := s.terminalStays.TerminateInpatientStay(ctx,
		&mra.InpatientRecordDTO{
			RecordId: s.id("IREC_"), ResourceType: resourceType,
			BusinessNo:  prefix + strings.ReplaceAll(s.id(""), "-", ""),
			EncounterNo: req.EncounterNo, PatientId: encounter.PatientId,
			WardId: encounter.WardId, Priority: "URGENT",
			EffectiveAtMs: req.OccurredAtMs, DataJson: string(data),
		}, status, req.OccurredAtMs, req.DoctorId, req.SecondaryActorId, req.RequestId)
	if err != nil {
		return nil, err
	}
	return &mra.TerminateInpatientStayResp{
		Base: errno.OkBaseResp(), Encounter: updatedEncounter, Record: record,
	}, nil
}
