package biz

import (
	"context"

	"github.com/bytedance/gopkg/cloud/metainfo"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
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
	Action         string
	DenyAdmin      bool
	AllowScopeOnly bool
}

func actorFromContext(ctx context.Context, fallbackID string) (actorIdentity, error) {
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
	return actorIdentity{ID: fallbackID, Kind: actorUnknown}, nil
}

// authorize is the single decision point for inpatient staff and management
// actions. Actor identity comes from authenticated metainfo, action authority
// comes from the static authz matrix, and data scope comes from the three
// unified inpatient authorization tables.
func (s *Service) authorize(ctx context.Context, request authorizationRequest) error {
	actor, err := actorFromContext(ctx, request.ActorID)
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
	if request.AllowScopeOnly &&
		(actor.Kind == actorDoctor || actor.Kind == actorUnknown) {
		targetSpecified, scopeAllowed := false, true
		if request.CaseNo != "" && request.WardID != "" {
			targetSpecified = true
			scopeAllowed = scopeAllowed &&
				s.requireCaseAccess(ctx, actor.ID, request.CaseNo) == nil
			scopeAllowed = scopeAllowed &&
				s.requireWardAccess(ctx, actor.ID, request.WardID) == nil
		} else if request.CaseNo != "" {
			targetSpecified = true
			scopeAllowed = s.requireCaseAccess(ctx, actor.ID, request.CaseNo) == nil
		} else if request.EncounterNo != "" {
			targetSpecified = true
			scopeAllowed = s.requireEncounterAccess(
				ctx, actor.ID, request.EncounterNo,
			) == nil
		} else if request.PatientID != "" {
			targetSpecified = true
			scopeAllowed = s.requirePatientAccess(ctx, actor.ID, request.PatientID) == nil
		} else if request.WardID != "" {
			targetSpecified = true
			scopeAllowed = s.requireWardAccess(ctx, actor.ID, request.WardID) == nil
		}
		if targetSpecified && scopeAllowed {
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

func adminActionAllowed(action string) bool {
	switch action {
	case "PRICE_ITEM", "ORG_MASTER_MANAGE", "PATIENT_MERGE_MANAGE",
		"AUDIT_VIEW", "WARD_CONFIG", "STAFF_CREDENTIAL_MANAGE",
		"STAFF_AUTHORIZATION_VIEW", "STAFF_COVERAGE_MANAGE",
		"WARD_STANDARD_MANAGE", "WARD_STANDARD_VIEW",
		"WARD_SHIFT_MANAGE", "WARD_SHIFT_VIEW", "NURSE_STATION_VIEW":
		return true
	}
	return false
}

func isAdminActor(actorID string) bool {
	return actorID == adminActorID
}
