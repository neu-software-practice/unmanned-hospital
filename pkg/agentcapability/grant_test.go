package agentcapability

import (
	"encoding/json"
	"errors"
	"testing"
)

func signedTestGrant(t *testing.T, secret string) Grant {
	t.Helper()
	grant := Grant{
		GrantID:         "GRANT-1",
		TaskID:          "TASK-1",
		DelegationID:    "DELEGATION-1",
		AuthorizationID: "AUTH-1",
		CapabilityID:    "patient.inpatient_records.read",
		CapabilityVer:   1,
		ActorID:         "P10001",
		ActorRole:       "PATIENT",
		ObjectType:      "patient",
		ObjectID:        "P10001",
		ExpectedVersion: 3,
		PlanHash:        "4f6b7f4c3a5869b2f0d9c68b79c301a7ba66dc4f3df9f8652a4c8c9896b3ff34",
		IdempotencyKey:  "TASK-1:read",
		HospitalID:      "H1",
		DepartmentID:    "D1",
		WardID:          "WARD-1",
		NurseStationID:  "NS-1",
		AssignedStaffID: "NURSE-1",
		IssuedAtMS:      1_000,
		ExpiresAtMS:     2_000,
	}
	signed, err := SignGrant(grant, secret)
	if err != nil {
		t.Fatal(err)
	}
	return signed
}

func TestVerifyGrantRejectsAnyBoundFieldChange(t *testing.T) {
	signed := signedTestGrant(t, "a-test-only-signing-secret")
	if err := VerifyGrant(signed, "a-test-only-signing-secret", 1_500); err != nil {
		t.Fatalf("unchanged grant should verify: %v", err)
	}

	cases := []struct {
		name   string
		mutate func(*Grant)
	}{
		{name: "capability", mutate: func(g *Grant) { g.CapabilityID += ".tampered" }},
		{name: "object", mutate: func(g *Grant) { g.ObjectID = "P99999" }},
		{name: "version", mutate: func(g *Grant) { g.ExpectedVersion++ }},
		{name: "plan hash", mutate: func(g *Grant) { g.PlanHash = "00" }},
		{name: "idempotency key", mutate: func(g *Grant) { g.IdempotencyKey = "different" }},
		{name: "expiry", mutate: func(g *Grant) { g.ExpiresAtMS++ }},
		{name: "hospital scope", mutate: func(g *Grant) { g.HospitalID = "H2" }},
		{name: "ward scope", mutate: func(g *Grant) { g.WardID = "WARD-2" }},
		{name: "nurse station scope", mutate: func(g *Grant) { g.NurseStationID = "NS-2" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			changed := signed
			tc.mutate(&changed)
			if err := VerifyGrant(changed, "a-test-only-signing-secret", 1_500); !errors.Is(err, ErrGrantInvalid) {
				t.Fatalf("changed grant error = %v, want ErrGrantInvalid", err)
			}
		})
	}
}

func TestVerifyGrantRejectsExpiredOrFutureGrant(t *testing.T) {
	signed := signedTestGrant(t, "another-test-only-signing-secret")
	if err := VerifyGrant(signed, "another-test-only-signing-secret", 2_000); !errors.Is(err, ErrGrantExpired) {
		t.Fatalf("grant at expires_at error = %v, want ErrGrantExpired", err)
	}
	if err := VerifyGrant(signed, "another-test-only-signing-secret", 999); !errors.Is(err, ErrGrantNotYetValid) {
		t.Fatalf("grant before issued_at error = %v, want ErrGrantNotYetValid", err)
	}
}

func TestVerifyGrantRejectsDifferentSecret(t *testing.T) {
	signed := signedTestGrant(t, "first-test-only-signing-secret")
	if err := VerifyGrant(signed, "second-test-only-signing-secret", 1_500); !errors.Is(err, ErrGrantInvalid) {
		t.Fatalf("different secret error = %v, want ErrGrantInvalid", err)
	}
}

func TestGrantJSONNeverIncludesSignatureAsPayloadInput(t *testing.T) {
	signed := signedTestGrant(t, "json-test-only-signing-secret")
	raw, err := json.Marshal(signed)
	if err != nil {
		t.Fatal(err)
	}
	var decoded Grant
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Signature == "" || decoded != signed {
		t.Fatalf("grant JSON round trip changed the signed value")
	}
}
