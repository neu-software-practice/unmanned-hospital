package biz

import (
	"context"
	"testing"
	"time"

	"github.com/bytedance/gopkg/cloud/metainfo"
	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

func TestActorFromContextUsesAuthenticatedPrincipal(t *testing.T) {
	tests := []struct {
		key  string
		id   string
		kind actorKind
	}{
		{key: "x-doctor-id", id: "DOC_1", kind: actorDoctor},
		{key: "x-staff-id", id: "NURSE_1", kind: actorStaff},
		{key: "x-patient-id", id: "P_1", kind: actorPatient},
		{key: "x-staff-id", id: adminActorID, kind: actorAdmin},
	}
	for _, test := range tests {
		ctx := metainfo.WithPersistentValue(context.Background(), test.key, test.id)
		actor, err := actorFromContext(ctx, test.id)
		if err != nil || actor.ID != test.id || actor.Kind != test.kind {
			t.Fatalf("%s actor=%+v err=%v", test.key, actor, err)
		}
	}
}

func TestAdminRetainedManagementActionsAllowed(t *testing.T) {
	for _, action := range []string{
		"ORG_MASTER_VIEW", "PATIENT_MERGE_VIEW", "PATIENT_MERGE_APPROVE",
		"CASE_REVISION_VIEW", "WORKLOAD_VIEW", "WORKLOAD_SNAPSHOT",
		"WORKLOAD_EXPORT", "WARD_CONFIG", "SCALE_RULE_MANAGE",
	} {
		if !adminActionAllowed(action) {
			t.Fatalf("admin action %s was denied", action)
		}
	}
	if adminActionAllowed("OBSERVATION_RECORD") {
		t.Fatal("admin was granted clinical observation authority")
	}
}

func TestClinicalAuthorizationRejectsAdminAndReturnsForbidden(t *testing.T) {
	service := &Service{now: time.Now}
	err := service.authorize(context.Background(), authorizationRequest{
		ActorID: adminActorID, Action: "OBSERVATION_RECORD",
		DenyAdmin: true,
	})
	if errno.CodeOf(err) != errno.ErrForbidden.Code {
		t.Fatalf("admin clinical authorization code=%d, want %d",
			errno.CodeOf(err), errno.ErrForbidden.Code)
	}
}

type encounterAccessAllowed struct {
	AccessStore
}

func (encounterAccessAllowed) RequireEncounterAccess(context.Context, string, string) error {
	return nil
}

type staffAuthorizationStub struct {
	OrganizationStore
	kind       string
	permission string
}

func (s staffAuthorizationStub) GetStaffAuthorization(
	_ context.Context, _ string, requestedKind, _ string, action string, _ int64,
) (bool, []string, *mra.StaffCredentialDTO, error) {
	if requestedKind != "" && requestedKind != s.kind {
		return false, []string{"staff_kind_mismatch"}, &mra.StaffCredentialDTO{StaffKind: s.kind}, nil
	}
	allowed := action == s.permission
	return allowed, []string{"test"}, &mra.StaffCredentialDTO{
		StaffKind: s.kind, Permissions: []string{s.permission},
	}, nil
}

func TestDoctorEncounterAccessDoesNotAuthorizeNursingAdministration(t *testing.T) {
	service := &Service{access: encounterAccessAllowed{}, now: time.Now}
	err := service.authorizeClinicalActor(
		context.Background(), "DOC_WITH_ACCESS", "MEDICATION_ADMINISTRATION",
		"ENC_1", "WARD_1", "INPATIENT_RECORD_TRANSITION",
	)
	if errno.CodeOf(err) == 0 {
		t.Fatal("doctor encounter access authorized medication administration")
	}

	if err := service.authorizeClinicalActor(
		context.Background(), "DOC_WITH_ACCESS", "MEDICATION_ORDER",
		"ENC_1", "WARD_1", "INPATIENT_RECORD_CREATE",
	); err != nil {
		t.Fatalf("doctor order creation was rejected: %v", err)
	}
}

func TestDoctorEncounterAccessAuthorizesObservationsWithoutStaffCredential(t *testing.T) {
	service := &Service{access: encounterAccessAllowed{}, now: time.Now}
	for _, action := range []string{"OBSERVATION_RECORD", "OBSERVATION_VIEW"} {
		if err := service.authorizeClinicalActor(
			context.Background(), "DOC_WITH_ACCESS", "OBSERVATION",
			"ENC_1", "WARD_1", action,
		); err != nil {
			t.Fatalf("doctor observation %s was rejected without a staff credential: %v", action, err)
		}
	}
}

func TestStaffPermissionDoesNotAuthorizePhysicianOrderCreation(t *testing.T) {
	service := &Service{
		access: denyEncounterAccess{AccessStore: nil},
		organization: staffAuthorizationStub{
			kind: "PHARMACIST", permission: "ORDER_EXECUTE",
		},
		now: time.Now,
	}
	err := service.authorizeClinicalActor(
		context.Background(), "STAFF_1", "MEDICATION_ORDER",
		"ENC_1", "WARD_1", "INPATIENT_RECORD_CREATE",
	)
	if errno.CodeOf(err) == 0 {
		t.Fatal("staff permission authorized physician order creation")
	}
	if errno.CodeOf(err) != errno.ErrForbidden.Code {
		t.Fatalf("denied clinical action code=%d, want %d", errno.CodeOf(err), errno.ErrForbidden.Code)
	}
}

type denyEncounterAccess struct {
	AccessStore
}

func (denyEncounterAccess) RequireEncounterAccess(context.Context, string, string) error {
	return errno.ErrNotFound
}

type denyAdmissionAccess struct {
	AccessStore
}

func (denyAdmissionAccess) RequireCaseAccess(context.Context, string, string) error {
	return errno.ErrNotFound
}

func (denyAdmissionAccess) RequireWardAccess(context.Context, string, string) error {
	return errno.ErrNotFound
}

func TestRegistrarCredentialAuthorizesExistingAdmissionOperations(t *testing.T) {
	service := &Service{
		access: denyAdmissionAccess{AccessStore: nil},
		organization: staffAuthorizationStub{
			kind: "REGISTRAR", permission: "ADMISSION_MANAGE",
		},
		now: time.Now,
	}
	if err := service.authorizeAdmissionActor(
		context.Background(), "REGISTRAR_1", "CASE_1", "WARD_1",
	); err != nil {
		t.Fatalf("registrar admission permission was rejected: %v", err)
	}
}
