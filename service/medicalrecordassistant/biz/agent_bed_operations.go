package biz

import (
	"context"
	"strings"
	"time"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type AgentBedReserveInput struct {
	PreAdmissionNo          string
	ExpectedPreAdmissionVer int64
	BedID                   string
	ExpectedBedVersion      int64
	WardID                  string
	NurseStationID          string
	RequiredBedClass        string
	RequiredIsolationKind   string
	ExpiresAtMS             int64
	AuthorizationID         string
	Reason                  string
	RequestID               string
}

type AgentBedTransferInput struct {
	EncounterNo           string
	ExpectedEncounterVer  int64
	BedID                 string
	ExpectedBedVersion    int64
	WardID                string
	NurseStationID        string
	RequiredBedClass      string
	RequiredIsolationKind string
	AuthorizationID       string
	Reason                string
	RequestID             string
}

type AgentBedRearrangeInput struct {
	WardID          string
	NurseStationID  string
	PlanHash        string
	Transfers       []AgentBedTransferInput
	AuthorizationID string
	Reason          string
	RequestID       string
}

type agentBedReservationStore interface {
	ReserveAgentBed(
		context.Context, string, string, int64, int64, int64,
		string, string, string, string, string, string, string,
	) (*mra.PreAdmissionDTO, error)
}

type agentBedTransferStore interface {
	TransferAgentBed(
		context.Context, string, string, string, int64, int64,
		string, string, string, string, string, string,
	) (*mra.EncounterDTO, error)
}

func (s *Service) ReserveAgentBed(
	ctx context.Context, input AgentBedReserveInput,
) (*mra.PreAdmissionDTO, error) {
	if s.inpatient == nil || s.facilities == nil ||
		!validText(input.PreAdmissionNo, 64) ||
		input.ExpectedPreAdmissionVer <= 0 ||
		!validText(input.BedID, 64) || input.ExpectedBedVersion <= 0 ||
		!validText(input.WardID, 64) ||
		!validText(input.NurseStationID, 64) ||
		!validText(input.RequiredBedClass, 64) ||
		!validText(input.RequiredIsolationKind, 64) ||
		!validText(input.AuthorizationID, 64) ||
		!validText(input.Reason, 500) ||
		!validText(input.RequestID, 128) {
		return nil, errno.ErrInvalidParam
	}
	current, err := s.inpatient.GetPreAdmission(ctx, input.PreAdmissionNo)
	if err != nil {
		return nil, err
	}
	if current == nil || current.Version != input.ExpectedPreAdmissionVer ||
		(current.PreferredWardId != "" &&
			current.PreferredWardId != input.WardID) ||
		(current.Status != "PENDING" && current.Status != "WAITING") {
		return nil, errno.ErrSessionBusy.WithMsg(
			"pre-admission is stale or outside the authorized ward",
		)
	}
	bed, err := s.facilities.GetBed(ctx, input.BedID)
	if err != nil {
		return nil, err
	}
	if bed == nil || bed.Version != input.ExpectedBedVersion ||
		bed.WardId != input.WardID ||
		bed.NurseStationId != input.NurseStationID ||
		bed.Status != "AVAILABLE" ||
		bed.BedClass != strings.ToUpper(strings.TrimSpace(input.RequiredBedClass)) ||
		bed.IsolationKind != strings.ToUpper(strings.TrimSpace(input.RequiredIsolationKind)) {
		return nil, errno.ErrSessionBusy.WithMsg(
			"bed no longer satisfies the fixed reservation plan",
		)
	}
	nowMS := s.now().UnixMilli()
	expiresAt := input.ExpiresAtMS
	if expiresAt == 0 {
		expiresAt = nowMS + int64(24*time.Hour/time.Millisecond)
	}
	if expiresAt <= nowMS || expiresAt > nowMS+int64(7*24*time.Hour/time.Millisecond) {
		return nil, errno.ErrInvalidParam.WithMsg(
			"reservation expiry must be within seven days",
		)
	}
	reservations, ok := s.inpatient.(agentBedReservationStore)
	if !ok {
		return nil, errno.ErrInternal.WithMsg(
			"agent bed reservation is unavailable",
		)
	}
	_, err = reservations.ReserveAgentBed(
		ctx, input.PreAdmissionNo, input.BedID, expiresAt,
		input.ExpectedPreAdmissionVer, input.ExpectedBedVersion,
		input.WardID, input.NurseStationID,
		strings.ToUpper(strings.TrimSpace(input.RequiredBedClass)),
		strings.ToUpper(strings.TrimSpace(input.RequiredIsolationKind)),
		strings.TrimSpace(input.Reason),
		"AGENT:"+input.AuthorizationID, input.RequestID,
	)
	if err != nil {
		return nil, err
	}
	readback, err := s.inpatient.GetPreAdmission(ctx, input.PreAdmissionNo)
	if err != nil {
		return nil, err
	}
	if readback == nil || readback.ReservedBedId != input.BedID ||
		readback.Status != "RESERVED" ||
		readback.Version != input.ExpectedPreAdmissionVer+1 {
		return nil, errno.ErrSessionBusy.WithMsg(
			"bed reservation readback did not match committed state",
		)
	}
	return readback, nil
}

func (s *Service) TransferAgentBed(
	ctx context.Context, input AgentBedTransferInput,
) (*mra.EncounterDTO, error) {
	if s.encounters == nil || s.facilities == nil ||
		!validText(input.EncounterNo, 64) ||
		input.ExpectedEncounterVer <= 0 ||
		!validText(input.BedID, 64) || input.ExpectedBedVersion <= 0 ||
		!validText(input.WardID, 64) ||
		!validText(input.NurseStationID, 64) ||
		!validText(input.RequiredBedClass, 64) ||
		!validText(input.RequiredIsolationKind, 64) ||
		!validText(input.AuthorizationID, 64) ||
		!validText(input.Reason, 500) ||
		!validText(input.RequestID, 128) {
		return nil, errno.ErrInvalidParam
	}
	current, err := s.encounters.GetEncounter(ctx, input.EncounterNo)
	if err != nil {
		return nil, err
	}
	if current == nil || current.Version != input.ExpectedEncounterVer ||
		current.WardId != input.WardID ||
		(current.Status != "ADMITTED" && current.Status != "IN_HOSPITAL") {
		return nil, errno.ErrSessionBusy.WithMsg(
			"encounter is stale or outside the authorized ward",
		)
	}
	bed, err := s.facilities.GetBed(ctx, input.BedID)
	if err != nil {
		return nil, err
	}
	bedClass := strings.ToUpper(strings.TrimSpace(input.RequiredBedClass))
	isolationKind := strings.ToUpper(
		strings.TrimSpace(input.RequiredIsolationKind),
	)
	if bed == nil || bed.Version != input.ExpectedBedVersion ||
		bed.WardId != input.WardID ||
		bed.NurseStationId != input.NurseStationID ||
		bed.Status != "AVAILABLE" ||
		bed.BedClass != bedClass || bed.IsolationKind != isolationKind {
		return nil, errno.ErrSessionBusy.WithMsg(
			"target bed no longer satisfies the fixed transfer plan",
		)
	}
	transfers, ok := s.encounters.(agentBedTransferStore)
	if !ok {
		return nil, errno.ErrInternal.WithMsg(
			"agent bed transfer is unavailable",
		)
	}
	_, err = transfers.TransferAgentBed(
		ctx, input.EncounterNo, input.BedID,
		strings.TrimSpace(input.Reason), input.ExpectedEncounterVer,
		input.ExpectedBedVersion, input.WardID, input.NurseStationID,
		bedClass, isolationKind, "AGENT:"+input.AuthorizationID,
		input.RequestID,
	)
	if err != nil {
		return nil, err
	}
	readback, err := s.encounters.GetEncounter(ctx, input.EncounterNo)
	if err != nil {
		return nil, err
	}
	if readback == nil || readback.BedId != input.BedID ||
		readback.WardId != input.WardID ||
		readback.Version != input.ExpectedEncounterVer+1 {
		return nil, errno.ErrSessionBusy.WithMsg(
			"bed transfer readback did not match committed state",
		)
	}
	return readback, nil
}

func (s *Service) RearrangeAgentBeds(
	ctx context.Context, input AgentBedRearrangeInput,
) ([]*mra.EncounterDTO, error) {
	if !validText(input.WardID, 64) ||
		!validText(input.NurseStationID, 64) ||
		!validText(input.PlanHash, 128) ||
		len(input.Transfers) == 0 || len(input.Transfers) > 50 ||
		!validText(input.AuthorizationID, 64) ||
		!validText(input.Reason, 500) ||
		!validText(input.RequestID, 128) {
		return nil, errno.ErrInvalidParam
	}
	encounters := map[string]struct{}{}
	beds := map[string]struct{}{}
	for _, transfer := range input.Transfers {
		if transfer.WardID != input.WardID ||
			transfer.NurseStationID != input.NurseStationID ||
			transfer.AuthorizationID != input.AuthorizationID {
			return nil, errno.ErrInvalidParam.WithMsg(
				"bed rearrangement item is outside the fixed scope",
			)
		}
		if _, duplicate := encounters[transfer.EncounterNo]; duplicate {
			return nil, errno.ErrInvalidParam.WithMsg(
				"duplicate encounter in bed rearrangement",
			)
		}
		if _, duplicate := beds[transfer.BedID]; duplicate {
			return nil, errno.ErrInvalidParam.WithMsg(
				"duplicate target bed in bed rearrangement",
			)
		}
		encounters[transfer.EncounterNo] = struct{}{}
		beds[transfer.BedID] = struct{}{}
	}
	applied := make([]*mra.EncounterDTO, 0, len(input.Transfers))
	for _, transfer := range input.Transfers {
		transfer.RequestID = recordDedupeKey(
			"AGENT_BED_REARRANGE", input.PlanHash, transfer.EncounterNo,
			transfer.BedID, formatInt64(transfer.ExpectedBedVersion),
		)
		encounter, err := s.TransferAgentBed(ctx, transfer)
		if err != nil {
			return applied, err
		}
		applied = append(applied, encounter)
	}
	return applied, nil
}
