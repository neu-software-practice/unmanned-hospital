// Package agentcapability defines the signed execution grant shared by the
// medical record agent and the authoritative inpatient core.
package agentcapability

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
)

var (
	ErrGrantInvalid     = errors.New("agent execution grant is invalid")
	ErrGrantExpired     = errors.New("agent execution grant has expired")
	ErrGrantNotYetValid = errors.New("agent execution grant is not yet valid")
)

type Grant struct {
	GrantID          string `json:"grant_id"`
	TaskID           string `json:"task_id"`
	DelegationID     string `json:"delegation_id"`
	AuthorizationID  string `json:"authorization_id,omitempty"`
	AuthorizationVer int64  `json:"authorization_version,omitempty"`
	CapabilityID     string `json:"capability_id"`
	CapabilityVer    int32  `json:"capability_version"`
	ActorID          string `json:"actor_id"`
	ActorRole        string `json:"actor_role"`
	HospitalID       string `json:"hospital_id,omitempty"`
	DepartmentID     string `json:"department_id,omitempty"`
	WardID           string `json:"ward_id,omitempty"`
	NurseStationID   string `json:"nurse_station_id,omitempty"`
	AssignedStaffID  string `json:"assigned_staff_id,omitempty"`
	ResponsibleDept  string `json:"responsible_department,omitempty"`
	CampusID         string `json:"campus_id,omitempty"`
	ShiftID          string `json:"shift_id,omitempty"`
	GovernanceID     string `json:"governance_id,omitempty"`
	GovernanceVer    int64  `json:"governance_version,omitempty"`
	ModelName        string `json:"model_name,omitempty"`
	PromptVersion    string `json:"prompt_version,omitempty"`
	CatalogVersion   string `json:"catalog_version,omitempty"`
	PolicyVersion    string `json:"policy_version,omitempty"`
	ObjectType       string `json:"object_type"`
	ObjectID         string `json:"object_id"`
	ExpectedVersion  int64  `json:"expected_version"`
	PlanHash         string `json:"plan_hash"`
	IdempotencyKey   string `json:"idempotency_key"`
	IssuedAtMS       int64  `json:"issued_at_ms"`
	ExpiresAtMS      int64  `json:"expires_at_ms"`
	Signature        string `json:"signature"`
}

func SignGrant(grant Grant, secret string) (Grant, error) {
	if strings.TrimSpace(secret) == "" {
		return Grant{}, ErrGrantInvalid
	}
	grant.Signature = ""
	payload, err := canonicalPayload(grant)
	if err != nil {
		return Grant{}, err
	}
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(payload)
	grant.Signature = hex.EncodeToString(mac.Sum(nil))
	return grant, nil
}

func VerifyGrant(grant Grant, secret string, nowMS int64) error {
	if strings.TrimSpace(secret) == "" || grant.Signature == "" {
		return ErrGrantInvalid
	}
	if nowMS < grant.IssuedAtMS {
		return ErrGrantNotYetValid
	}
	if nowMS >= grant.ExpiresAtMS {
		return ErrGrantExpired
	}
	expected, err := SignGrant(grant, secret)
	if err != nil {
		return ErrGrantInvalid
	}
	want, err := hex.DecodeString(expected.Signature)
	if err != nil {
		return ErrGrantInvalid
	}
	got, err := hex.DecodeString(grant.Signature)
	if err != nil || !hmac.Equal(got, want) {
		return ErrGrantInvalid
	}
	return nil
}

func canonicalPayload(grant Grant) ([]byte, error) {
	grant.Signature = ""
	return json.Marshal(grant)
}
