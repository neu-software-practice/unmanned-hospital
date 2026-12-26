package biz

import (
	"context"
	"encoding/json"
	"strings"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type AgentConfirmedOrderInput struct {
	DoctorID             string
	DoctorConfirmationID string
	GovernanceID         string
	EncounterNo          string
	ExpectedVersion      int64
	WardID               string
	NurseStationID       string
	OrderType            string
	BusinessNo           string
	Priority             string
	ItemsJSON            string
	Reason               string
	RequestID            string
}

func (s *Service) CreateAgentConfirmedOrder(
	ctx context.Context, input AgentConfirmedOrderInput,
) (*mra.InpatientRecordDTO, error) {
	if s.clinical == nil || s.organization == nil ||
		s.encounters == nil || s.facilities == nil ||
		!validText(input.DoctorID, 64) ||
		!validText(input.DoctorConfirmationID, 128) ||
		!validText(input.GovernanceID, 64) ||
		!validText(input.EncounterNo, 64) ||
		input.ExpectedVersion <= 0 ||
		!validText(input.WardID, 64) ||
		!validText(input.NurseStationID, 64) ||
		!validText(input.BusinessNo, 64) ||
		!validText(input.Reason, 500) ||
		!validText(input.RequestID, 128) ||
		(input.Priority != "NORMAL" && input.Priority != "URGENT") ||
		!json.Valid([]byte(input.ItemsJSON)) {
		return nil, errno.ErrInvalidParam
	}
	orderType := strings.ToUpper(strings.TrimSpace(input.OrderType))
	if orderType == "" || strings.Contains(orderType, "MEDICATION") {
		return nil, errno.ErrInvalidParam.WithMsg(
			"first controlled CPOE capability accepts non-drug orders only",
		)
	}
	var items []any
	if err := json.Unmarshal([]byte(input.ItemsJSON), &items); err != nil ||
		len(items) == 0 {
		return nil, errno.ErrInvalidParam.WithMsg("order items are required")
	}
	encounter, err := s.encounters.GetEncounter(ctx, input.EncounterNo)
	if err != nil {
		return nil, err
	}
	if encounter == nil || encounter.Version != input.ExpectedVersion ||
		encounter.WardId != input.WardID ||
		(encounter.Status != "ADMITTED" && encounter.Status != "IN_HOSPITAL") {
		return nil, errno.ErrSessionBusy.WithMsg(
			"encounter is stale or outside the authorized active ward",
		)
	}
	bed, err := s.facilities.GetBed(ctx, encounter.BedId)
	if err != nil {
		return nil, err
	}
	if bed == nil || bed.WardId != input.WardID ||
		bed.NurseStationId != input.NurseStationID {
		return nil, errno.ErrInvalidParam.WithMsg(
			"encounter is outside the authorized nurse station",
		)
	}
	allowed, reasons, credential, err := s.organization.GetStaffAuthorization(
		ctx, input.DoctorID, "DOCTOR", input.WardID,
		"INPATIENT_RECORD_CREATE", s.now().UnixMilli(),
	)
	if err != nil || !allowed || credential == nil {
		return nil, errno.ErrInvalidParam.WithMsg(
			"doctor is not current authorized to create the confirmed order: " +
				strings.Join(reasons, ","),
		)
	}
	data := map[string]any{
		"order_type":             orderType,
		"items":                  items,
		"reason":                 strings.TrimSpace(input.Reason),
		"doctor_confirmation_id": input.DoctorConfirmationID,
		"confirmed_by_doctor_id": input.DoctorID,
		"agent_governance_id":    input.GovernanceID,
		"source":                 "MEDICAL_RECORD_AGENT_CONFIRMED_ORDER",
	}
	rawData, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	nowMS := s.now().UnixMilli()
	record, err := s.clinical.CreateInpatientRecord(
		ctx, &mra.InpatientRecordDTO{
			RecordId: s.id("IREC_"), ResourceType: "ORDER",
			BusinessNo: input.BusinessNo, EncounterNo: encounter.EncounterNo,
			PatientId: encounter.PatientId, WardId: encounter.WardId,
			Priority: input.Priority, EffectiveAtMs: nowMS,
			DataJson: string(rawData),
		},
		"SUBMITTED",
		recordDedupeKey(
			"AGENT_CPOE", input.DoctorConfirmationID,
			input.EncounterNo, input.BusinessNo, input.GovernanceID,
		),
		input.DoctorID, input.RequestID,
	)
	if err != nil {
		return nil, err
	}
	return record, nil
}
