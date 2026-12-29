package biz

import (
	"context"

	"github.com/bytedance/gopkg/cloud/metainfo"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordassistant/authz"
)

const adminActorID = "TECH_ADMIN"

type actorKind string

const (
	actorDoctor  actorKind = "DOCTOR"
	actorStaff   actorKind = "STAFF"
	actorPatient actorKind = "PATIENT"
	actorAdmin   actorKind = "ADMIN"
	actorUnknown actorKind = "UNKNOWN"
)

type actorIdentity struct {
	ID   string
	Kind actorKind
}

type authorizationRequest struct {
	ActorID        string
	RequiredKind   string
	WardID         string
	PatientID      string
	CaseNo         string
	EncounterNo    string
	ResourceType   string
	Action         string
	DenyAdmin      bool
	AllowScopeOnly bool
	FallbackKind   actorKind
}

func actorFromContext(ctx context.Context, fallbackID string) (actorIdentity, error) {
	return actorFromContextWithFallback(ctx, fallbackID, actorUnknown)
}

func actorFromContextWithFallback(
	ctx context.Context, fallbackID string, fallbackKind actorKind,
) (actorIdentity, error) {
	for _, key := range []string{"x-patient-id", "x-staff-id", "x-doctor-id"} {
		value, _ := metainfo.GetPersistentValue(ctx, key)
		if value == "" {
			value, _ = metainfo.GetValue(ctx, key)
		}
		if value == "" || value != fallbackID {
			continue
		}
		switch key {
		case "x-patient-id":
			return actorIdentity{ID: value, Kind: actorPatient}, nil
		case "x-staff-id":
			if isAdminActor(value) {
				return actorIdentity{ID: value, Kind: actorAdmin}, nil
			}
			return actorIdentity{ID: value, Kind: actorStaff}, nil
		case "x-doctor-id":
			if isAdminActor(value) {
				return actorIdentity{ID: value, Kind: actorAdmin}, nil
			}
			return actorIdentity{ID: value, Kind: actorDoctor}, nil
		}
	}
	if isAdminActor(fallbackID) {
		return actorIdentity{ID: fallbackID, Kind: actorAdmin}, nil
	}
	if fallbackKind == "" {
		fallbackKind = actorUnknown
	}
	return actorIdentity{ID: fallbackID, Kind: fallbackKind}, nil
}

// authorize is the single decision point for inpatient staff and management
// actions. Actor identity comes from authenticated metainfo, action authority
// comes from the static authz matrix, and data scope comes from the three
// unified inpatient authorization tables.
func (s *Service) authorize(ctx context.Context, request authorizationRequest) error {
	actor, err := actorFromContextWithFallback(
		ctx, request.ActorID, request.FallbackKind,
	)
	if err != nil {
		return err
	}
	if actor.ID == "" {
		return errno.ErrUnauthorized
	}
	if actor.Kind == actorAdmin {
		if request.DenyAdmin || !adminActionAllowed(request.Action) {
			return errno.ErrForbidden
		}
		return nil
	}
	if actor.Kind == actorPatient {
		if request.AllowScopeOnly && request.PatientID != "" &&
			request.PatientID == actor.ID {
			return nil
		}
		return errno.ErrForbidden
	}
	if request.ResourceType != "" {
		decision := authz.ResolveClinical(request.ResourceType, request.Action)
		if actor.Kind == actorDoctor && decision.DoctorAllowed {
			if targetSpecified, allowed := s.scopeAllowed(ctx, actor.ID, request); targetSpecified {
				if allowed {
					return nil
				}
				return errno.ErrForbidden
			}
		}
		if decision.StaffForbidden {
			return errno.ErrForbidden
		}
		request.Action = decision.StaffAction
		request.RequiredKind = decision.RequiredKind
		request.AllowScopeOnly = false
	} else if request.AllowScopeOnly && actor.Kind == actorDoctor {
		if targetSpecified, allowed := s.scopeAllowed(ctx, actor.ID, request); targetSpecified && allowed {
			return nil
		}
	}
	if s.organization == nil {
		return errno.ErrForbidden
	}
	allowed, _, _, err := s.organization.GetStaffAuthorization(
		ctx, actor.ID, request.RequiredKind, request.WardID,
		request.Action, s.now().UnixMilli(),
	)
	if err != nil {
		if errno.CodeOf(err) == errno.ErrNotFound.Code {
			return errno.ErrForbidden
		}
		return err
	}
	if !allowed {
		return errno.ErrForbidden
	}
	return nil
}

func (s *Service) scopeAllowed(
	ctx context.Context, actorID string, request authorizationRequest,
) (bool, bool) {
	if request.CaseNo != "" && request.WardID != "" {
		return true, s.requireCaseAccess(ctx, actorID, request.CaseNo) == nil &&
			s.requireWardAccess(ctx, actorID, request.WardID) == nil
	}
	if request.CaseNo != "" {
		return true, s.requireCaseAccess(ctx, actorID, request.CaseNo) == nil
	}
	if request.EncounterNo != "" {
		return true, s.requireEncounterAccess(ctx, actorID, request.EncounterNo) == nil
	}
	if request.PatientID != "" {
		return true, s.requirePatientAccess(ctx, actorID, request.PatientID) == nil
	}
	if request.WardID != "" {
		return true, s.requireWardAccess(ctx, actorID, request.WardID) == nil
	}
	return false, false
}

func adminActionAllowed(action string) bool {
	switch action {
	case "PRICE_ITEM", "ORG_MASTER_MANAGE", "ORG_MASTER_VIEW",
		"PATIENT_MERGE_MANAGE", "PATIENT_MERGE_VIEW", "PATIENT_MERGE_APPROVE",
		"CASE_REVISION_VIEW", "AUDIT_VIEW", "WARD_CONFIG",
		"STAFF_CREDENTIAL_MANAGE", "STAFF_AUTHORIZATION_VIEW",
		"STAFF_COVERAGE_MANAGE", "WARD_STANDARD_MANAGE", "WARD_STANDARD_VIEW",
		"WARD_SHIFT_MANAGE", "WARD_SHIFT_VIEW", "NURSE_STATION_VIEW",
		"SCALE_RULE_MANAGE", "SCALE_RULE_VIEW",
		"CORRECTION_MANAGE", "ARCHIVE_CORRECTION",
		"CONSUMABLE_VIEW", "CONSUMABLE_MANAGE", "CONSUMABLE_RECALL":
		return true
	}
	if len(action) > len("WORKLOAD_") && action[:len("WORKLOAD_")] == "WORKLOAD_" {
		return true
	}
	return false
}

func isAdminActor(actorID string) bool {
	return actorID == adminActorID
}
