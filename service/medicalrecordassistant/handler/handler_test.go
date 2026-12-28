package handler

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/bytedance/gopkg/cloud/metainfo"
	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/agentcapability"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordassistant/biz"
	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordassistant/convergence"
)

type handlerCaseStore struct {
	actor string
}

type handlerAgentCatalog struct {
	versions []*biz.AgentCapabilityVersion
}

type capabilityBedStore struct {
	biz.FacilityStore
	calls int
}

func (s *capabilityBedStore) ListBeds(
	_ context.Context, wardID, status string, _, _ int32,
) ([]*mra.BedDTO, error) {
	s.calls++
	return []*mra.BedDTO{
		{
			BedId: "BED-1", WardId: wardID, NurseStationId: "NS-1",
			Status: status, BedClass: "STANDARD", Version: 4,
		},
		{
			BedId: "BED-2", WardId: wardID, NurseStationId: "NS-2",
			Status: status, BedClass: "STANDARD", Version: 2,
		},
	}, nil
}

func (c handlerAgentCatalog) ListAgentCapabilityVersions(
	context.Context,
) ([]*biz.AgentCapabilityVersion, error) {
	return c.versions, nil
}

func defaultHandlerAgentCatalog() handlerAgentCatalog {
	return handlerAgentCatalog{versions: []*biz.AgentCapabilityVersion{
		{
			CapabilityID:      "patient.inpatient_records.read",
			CapabilityVersion: 1, ActorRoles: []string{"PATIENT"},
			RiskLevel: "L0", State: "PUBLISHED", EffectiveFromMS: 1,
		},
		{
			CapabilityID:      "doctor.inpatient_clinical.read",
			CapabilityVersion: 1, ActorRoles: []string{"DOCTOR"},
			RiskLevel: "L0", State: "PUBLISHED", EffectiveFromMS: 1,
		},
		{
			CapabilityID:      "inpatient.permission.change",
			CapabilityVersion: 1, ActorRoles: []string{"AGENT"},
			RiskLevel: "L3", State: "DISABLED",
			UnavailableReason: "R6_L3_GATE_NOT_APPROVED",
		},
	}}
}

func TestAgentCareCapabilitiesRejectScopeOutsideSignedGrant(t *testing.T) {
	const secret = "care-scope-test-signing-secret"
	tests := []struct {
		name         string
		capabilityID string
		objectType   string
		objectID     string
		inputJSON    string
	}{
		{
			name:         "care order list rejects a different nurse station",
			capabilityID: "inpatient.care_order.list_eligible",
			objectType:   "ward",
			objectID:     "WARD-1",
			inputJSON: `{
				"ward_id":"WARD-1","nurse_station_id":"NS-2",
				"assigned_staff_id":"NURSE-1","limit":10
			}`,
		},
		{
			name:         "care task create rejects a different ward and nurse station",
			capabilityID: "inpatient.care_task.create_from_order",
			objectType:   "inpatient_order",
			objectID:     "ORDER-1",
			inputJSON: `{
				"order_record_id":"ORDER-1","order_version":2,
				"assigned_staff_id":"NURSE-1","ward_id":"WARD-2",
				"nurse_station_id":"NS-2","authorization_id":"AUTH-1"
			}`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			h := New(biz.NewService(biz.Dependencies{
				AgentCapabilities: handlerAgentCatalog{versions: []*biz.AgentCapabilityVersion{{
					CapabilityID: test.capabilityID, CapabilityVersion: 1,
					ActorRoles: []string{"AGENT"}, RiskLevel: "L1",
					State: "PUBLISHED", EffectiveFromMS: 1,
				}}},
			})).WithAgentCredentialSecret(secret)
			nowMS := time.Now().UnixMilli()
			grant, err := agentcapability.SignGrant(agentcapability.Grant{
				GrantID: "GRANT-CARE-SCOPE", TaskID: "TASK-CARE-SCOPE",
				DelegationID: "DELEGATION-CARE-SCOPE", AuthorizationID: "AUTH-1",
				AuthorizationVer: 7, CapabilityID: test.capabilityID,
				CapabilityVer: 1, ActorID: "AGENT:AUTH-1", ActorRole: "AGENT",
				HospitalID: "HOSPITAL-1", DepartmentID: "DEPARTMENT-1",
				WardID: "WARD-1", NurseStationID: "NS-1",
				ObjectType: test.objectType, ObjectID: test.objectID,
				ExpectedVersion: 2, PlanHash: "plan-hash",
				IdempotencyKey: "TASK-CARE-SCOPE:action-1",
				IssuedAtMS:     nowMS, ExpiresAtMS: nowMS + 10_000,
			}, secret)
			if err != nil {
				t.Fatal(err)
			}
			resp, callErr := h.InvokeAgentCapability(t.Context(), &mra.AgentCapabilityReq{
				GrantId: grant.GrantID, TaskId: grant.TaskID,
				DelegationId:         grant.DelegationID,
				AuthorizationId:      grant.AuthorizationID,
				AuthorizationVersion: grant.AuthorizationVer,
				CapabilityId:         grant.CapabilityID, CapabilityVersion: grant.CapabilityVer,
				ActorId: grant.ActorID, ActorRole: grant.ActorRole,
				ActorHospitalId: grant.HospitalID, ActorDepartmentId: grant.DepartmentID,
				ActorWardId: grant.WardID, NurseStationId: grant.NurseStationID,
				ObjectType: grant.ObjectType, ObjectId: grant.ObjectID,
				ExpectedVersion: grant.ExpectedVersion, PlanHash: grant.PlanHash,
				IdempotencyKey: grant.IdempotencyKey,
				IssuedAtMs:     grant.IssuedAtMS, ExpiresAtMs: grant.ExpiresAtMS,
				Signature: grant.Signature, InputJson: test.inputJSON,
			})
			if callErr != nil {
				t.Fatal(callErr)
			}
			if resp.Outcome != "DENIED" ||
				resp.Base.Code != errno.ErrUnauthorized.Code {
				t.Fatalf("out-of-scope capability response=%+v", resp)
			}
		})
	}
}

func TestDemoConvergenceRejectsOptionalInpatientRequestAtHandlerBoundary(t *testing.T) {
	service := biz.NewService(biz.Dependencies{
		Convergence: convergence.New(convergence.ProfileDemo),
	})
	h := New(service)
	ctx := metainfo.WithPersistentValue(context.Background(), "x-doctor-id", "DOC_TRUSTED")

	resp, err := h.CreateCampus(ctx, &mra.CreateCampusReq{})
	if err != nil {
		t.Fatalf("CreateCampus returned transport error: %v", err)
	}
	if resp == nil || resp.Base == nil {
		t.Fatal("CreateCampus returned no base response")
	}
	if resp.Base.Code != errno.ErrInvalidParam.Code {
		t.Fatalf("code = %d, want %d (%s)", resp.Base.Code, errno.ErrInvalidParam.Code, resp.Base.Msg)
	}
	if !strings.Contains(resp.Base.Msg, string(convergence.GroupOrganizationStaffing)) {
		t.Fatalf("message %q does not identify hidden group", resp.Base.Msg)
	}
}

func TestInvokeAgentCapabilityRejectsTamperedGrantBeforeReadingData(t *testing.T) {
	archives := &patientArchiveStore{}
	h := New(biz.NewService(biz.Dependencies{
		Archives: archives, AgentCapabilities: defaultHandlerAgentCatalog(),
	})).
		WithAgentCredentialSecret("core-test-only-signing-secret")
	nowMS := time.Now().UnixMilli()
	grant, err := agentcapability.SignGrant(agentcapability.Grant{
		GrantID: "GRANT-1", TaskID: "TASK-1", DelegationID: "DELEGATION-1",
		CapabilityID: "patient.inpatient_records.read", CapabilityVer: 1,
		ActorID: "P1", ActorRole: "PATIENT", ObjectType: "patient", ObjectID: "P1",
		PlanHash: "plan-hash", IdempotencyKey: "P1:TASK-1:read-1",
		IssuedAtMS: nowMS, ExpiresAtMS: nowMS + 10_000,
	}, "core-test-only-signing-secret")
	if err != nil {
		t.Fatal(err)
	}
	req := &mra.AgentCapabilityReq{
		GrantId: grant.GrantID, TaskId: grant.TaskID,
		DelegationId: grant.DelegationID, CapabilityId: grant.CapabilityID,
		CapabilityVersion: grant.CapabilityVer, ActorId: grant.ActorID,
		ActorRole: grant.ActorRole, ObjectType: grant.ObjectType,
		ObjectId: "P_FORGED", ExpectedVersion: grant.ExpectedVersion,
		PlanHash: grant.PlanHash, IdempotencyKey: grant.IdempotencyKey,
		IssuedAtMs: grant.IssuedAtMS, ExpiresAtMs: grant.ExpiresAtMS,
		Signature: grant.Signature,
		InputJson: `{"patient_id":"P1","limit":10}`,
	}
	resp, callErr := h.InvokeAgentCapability(t.Context(), req)
	if callErr != nil {
		t.Fatal(callErr)
	}
	if resp.Base.Code == 0 || archives.patientID != "" {
		t.Fatalf("tampered grant response=%+v patient_read=%q", resp, archives.patientID)
	}
}

type patientArchiveStore struct {
	biz.ArchiveStore
	patientID string
}

type patientCapabilityClinicalStore struct {
	biz.ClinicalWorkflowStore
	records []*mra.InpatientRecordDTO
}

type capabilityEncounterStore struct {
	biz.EncounterStore
	encounter *mra.EncounterDTO
}

func (s *capabilityEncounterStore) GetEncounter(
	context.Context, string,
) (*mra.EncounterDTO, error) {
	return s.encounter, nil
}

type capabilityDocumentStore struct {
	biz.DocumentStore
	documents []*mra.DocumentDTO
}

func (s *capabilityDocumentStore) ListDocuments(
	context.Context, string, string, string, int32, int32,
) ([]*mra.DocumentDTO, error) {
	return s.documents, nil
}

func (s *patientCapabilityClinicalStore) ListInpatientRecords(
	context.Context, string, string, string, string, string, int32, int32,
) ([]*mra.InpatientRecordDTO, error) {
	return s.records, nil
}

func (s *patientArchiveStore) ListPatientArchives(
	_ context.Context, patientID string, _, _ int32,
) ([]*mra.ArchiveDTO, error) {
	s.patientID = patientID
	return []*mra.ArchiveDTO{{ArchiveId: "ARC_1"}}, nil
}

func TestInvokeAgentCapabilityReturnsOnlyGrantedPatientRecordsAndEvidence(t *testing.T) {
	archives := &patientArchiveStore{}
	clinical := &patientCapabilityClinicalStore{records: []*mra.InpatientRecordDTO{{
		RecordId: "REC-1", PatientId: "P1", ResourceType: "PATIENT_CONFIRMATION",
		Status: "PUBLISHED", Version: 2,
	}}}
	h := New(biz.NewService(biz.Dependencies{
		Archives: archives, Clinical: clinical,
		AgentCapabilities: defaultHandlerAgentCatalog(),
	})).
		WithAgentCredentialSecret("core-test-only-signing-secret")
	nowMS := time.Now().UnixMilli()
	grant, err := agentcapability.SignGrant(agentcapability.Grant{
		GrantID: "GRANT-2", TaskID: "TASK-2", DelegationID: "DELEGATION-2",
		CapabilityID: "patient.inpatient_records.read", CapabilityVer: 1,
		ActorID: "P1", ActorRole: "PATIENT", ObjectType: "patient", ObjectID: "P1",
		PlanHash: "plan-hash-2", IdempotencyKey: "P1:TASK-2:read-1",
		IssuedAtMS: nowMS, ExpiresAtMS: nowMS + 10_000,
	}, "core-test-only-signing-secret")
	if err != nil {
		t.Fatal(err)
	}
	resp, callErr := h.InvokeAgentCapability(t.Context(), &mra.AgentCapabilityReq{
		GrantId: grant.GrantID, TaskId: grant.TaskID,
		DelegationId: grant.DelegationID, CapabilityId: grant.CapabilityID,
		CapabilityVersion: grant.CapabilityVer, ActorId: grant.ActorID,
		ActorRole: grant.ActorRole, ObjectType: grant.ObjectType,
		ObjectId: grant.ObjectID, PlanHash: grant.PlanHash,
		IdempotencyKey: grant.IdempotencyKey, IssuedAtMs: grant.IssuedAtMS,
		ExpiresAtMs: grant.ExpiresAtMS, Signature: grant.Signature,
		InputJson: `{"patient_id":"P1","limit":10}`,
	})
	if callErr != nil {
		t.Fatal(callErr)
	}
	if resp.Base.Code != 0 || !resp.Authoritative ||
		resp.Outcome != "SUCCEEDED" ||
		!strings.Contains(resp.ResultJson, "REC-1") ||
		!strings.Contains(resp.ResultJson, "ARC_1") ||
		!strings.Contains(resp.EvidenceJson, "inpatient_record") {
		t.Fatalf("patient capability response=%+v", resp)
	}
}

func TestInvokeAgentCapabilityDoctorReadUsesTrustedGrantIdentity(t *testing.T) {
	encounters := &capabilityEncounterStore{encounter: &mra.EncounterDTO{
		EncounterNo: "ENC-1", PatientId: "P1", Status: "IN_HOSPITAL", Version: 4,
	}}
	documents := &capabilityDocumentStore{documents: []*mra.DocumentDTO{{
		DocumentId: "DOC-1", EncounterNo: "ENC-1", PatientId: "P1",
		CurrentVersion: 3, Status: "DRAFT",
		Current: &mra.DocumentVersionDTO{VersionNo: 3, Narrative: "病程记录"},
	}}}
	h := New(biz.NewService(biz.Dependencies{
		Encounters: encounters, Documents: documents,
		AgentCapabilities: defaultHandlerAgentCatalog(),
	})).WithAgentCredentialSecret("core-test-only-signing-secret")
	nowMS := time.Now().UnixMilli()
	grant, err := agentcapability.SignGrant(agentcapability.Grant{
		GrantID: "GRANT-3", TaskID: "TASK-3", DelegationID: "DELEGATION-3",
		CapabilityID: "doctor.inpatient_clinical.read", CapabilityVer: 1,
		ActorID: "DOC-1", ActorRole: "DOCTOR", ObjectType: "encounter", ObjectID: "ENC-1",
		ExpectedVersion: 4, PlanHash: "plan-hash-3", IdempotencyKey: "DOC:TASK-3:read-1",
		IssuedAtMS: nowMS, ExpiresAtMS: nowMS + 10_000,
	}, "core-test-only-signing-secret")
	if err != nil {
		t.Fatal(err)
	}
	resp, callErr := h.InvokeAgentCapability(t.Context(), &mra.AgentCapabilityReq{
		GrantId: grant.GrantID, TaskId: grant.TaskID,
		DelegationId: grant.DelegationID, CapabilityId: grant.CapabilityID,
		CapabilityVersion: grant.CapabilityVer, ActorId: grant.ActorID,
		ActorRole: grant.ActorRole, ObjectType: grant.ObjectType,
		ObjectId: grant.ObjectID, ExpectedVersion: grant.ExpectedVersion,
		PlanHash: grant.PlanHash, IdempotencyKey: grant.IdempotencyKey,
		IssuedAtMs: grant.IssuedAtMS, ExpiresAtMs: grant.ExpiresAtMS,
		Signature: grant.Signature,
		InputJson: `{"patient_id":"P1","encounter_no":"ENC-1","limit":20}`,
	})
	if callErr != nil {
		t.Fatal(callErr)
	}
	if resp.Base.Code != 0 || !resp.Authoritative ||
		!strings.Contains(resp.ResultJson, "ENC-1") ||
		!strings.Contains(resp.ResultJson, "DOC-1") ||
		!strings.Contains(resp.EvidenceJson, "encounter") {
		t.Fatalf("doctor capability response=%+v", resp)
	}
}

func TestListAgentCapabilitiesFiltersByActorRoleAndHidesClosedCapabilities(t *testing.T) {
	h := New(biz.NewService(biz.Dependencies{
		AgentCapabilities: defaultHandlerAgentCatalog(),
	}))
	resp, err := h.ListAgentCapabilities(t.Context(),
		&mra.ListAgentCapabilitiesReq{ActorRole: "PATIENT"})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Base.Code != 0 || len(resp.Capabilities) != 1 ||
		resp.Capabilities[0].CapabilityId != "patient.inpatient_records.read" ||
		!resp.Capabilities[0].Enabled {
		t.Fatalf("patient capability catalog=%+v", resp)
	}
	admin, err := h.ListAgentCapabilities(t.Context(),
		&mra.ListAgentCapabilitiesReq{ActorRole: "ADMIN"})
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range admin.Capabilities {
		if strings.Contains(item.CapabilityId, "permission") &&
			(item.Enabled || item.UnavailableReason != "R6_L3_GATE_NOT_APPROVED") {
			t.Fatalf("closed permission capability is not safely explained: %+v", item)
		}
	}
}

func TestInvokeAgentCapabilityRejectsDisabledCatalogCapability(t *testing.T) {
	h := New(biz.NewService(biz.Dependencies{
		AgentCapabilities: defaultHandlerAgentCatalog(),
	})).WithAgentCredentialSecret("core-test-only-signing-secret")
	nowMS := time.Now().UnixMilli()
	grant, err := agentcapability.SignGrant(agentcapability.Grant{
		GrantID: "GRANT-4", TaskID: "TASK-4", DelegationID: "DELEGATION-4",
		AuthorizationID: "AUTH-4", CapabilityID: "inpatient.permission.change",
		CapabilityVer: 1, ActorID: "AGENT:AUTH-4", ActorRole: "AGENT",
		ObjectType: "staff", ObjectID: "STAFF-1", ExpectedVersion: 2,
		PlanHash: "plan-hash-4", IdempotencyKey: "AUTH-4:TASK-4:change-1",
		IssuedAtMS: nowMS, ExpiresAtMS: nowMS + 10_000,
	}, "core-test-only-signing-secret")
	if err != nil {
		t.Fatal(err)
	}
	resp, callErr := h.InvokeAgentCapability(t.Context(), &mra.AgentCapabilityReq{
		GrantId: grant.GrantID, TaskId: grant.TaskID,
		DelegationId: grant.DelegationID, AuthorizationId: grant.AuthorizationID,
		CapabilityId: grant.CapabilityID, CapabilityVersion: grant.CapabilityVer,
		ActorId: grant.ActorID, ActorRole: grant.ActorRole,
		ObjectType: grant.ObjectType, ObjectId: grant.ObjectID,
		ExpectedVersion: grant.ExpectedVersion, PlanHash: grant.PlanHash,
		IdempotencyKey: grant.IdempotencyKey, IssuedAtMs: grant.IssuedAtMS,
		ExpiresAtMs: grant.ExpiresAtMS, Signature: grant.Signature,
		InputJson: `{}`,
	})
	if callErr != nil {
		t.Fatal(callErr)
	}
	if resp.Base.Code == 0 || resp.Outcome != "CAPABILITY_NOT_OPEN" ||
		!strings.Contains(resp.Base.Msg, "R6_L3_GATE_NOT_APPROVED") {
		t.Fatalf("disabled capability response=%+v", resp)
	}
}

func TestInvokeBedCandidatesIsBoundToSignedWardAndNurseStationScope(t *testing.T) {
	beds := &capabilityBedStore{}
	catalog := defaultHandlerAgentCatalog()
	catalog.versions = append(catalog.versions, &biz.AgentCapabilityVersion{
		CapabilityID: "inpatient.bed.candidates.read", CapabilityVersion: 1,
		ActorRoles: []string{"AGENT"}, RiskLevel: "L0", State: "PUBLISHED",
		EffectiveFromMS: 1,
	})
	h := New(biz.NewService(biz.Dependencies{
		AgentCapabilities: catalog, Facilities: beds,
	})).WithAgentCredentialSecret("core-test-only-signing-secret")
	nowMS := time.Now().UnixMilli()
	baseGrant := agentcapability.Grant{
		GrantID: "GRANT-BED-1", TaskID: "TASK-BED-1",
		DelegationID: "AUTH-BED-1", AuthorizationID: "AUTH-BED-1",
		AuthorizationVer: 3, CapabilityID: "inpatient.bed.candidates.read",
		CapabilityVer: 1, ActorID: "AGENT:AUTH-BED-1", ActorRole: "AGENT",
		HospitalID: "H1", DepartmentID: "D1", WardID: "WARD-1",
		NurseStationID: "NS-1", AssignedStaffID: "NURSE-1",
		ObjectType: "ward", ObjectID: "WARD-1", ExpectedVersion: 3,
		PlanHash: "bed-plan", IdempotencyKey: "bed-read-1",
		IssuedAtMS: nowMS, ExpiresAtMS: nowMS + 10_000,
	}
	grant, err := agentcapability.SignGrant(baseGrant, "core-test-only-signing-secret")
	if err != nil {
		t.Fatal(err)
	}
	request := &mra.AgentCapabilityReq{
		GrantId: grant.GrantID, TaskId: grant.TaskID,
		DelegationId: grant.DelegationID, AuthorizationId: grant.AuthorizationID,
		AuthorizationVersion: grant.AuthorizationVer,
		CapabilityId:         grant.CapabilityID, CapabilityVersion: grant.CapabilityVer,
		ActorId: grant.ActorID, ActorRole: grant.ActorRole,
		ActorHospitalId: grant.HospitalID, ActorDepartmentId: grant.DepartmentID,
		ActorWardId: grant.WardID, NurseStationId: grant.NurseStationID,
		AssignedStaffId: grant.AssignedStaffID,
		ObjectType:      grant.ObjectType, ObjectId: grant.ObjectID,
		ExpectedVersion: grant.ExpectedVersion, PlanHash: grant.PlanHash,
		IdempotencyKey: grant.IdempotencyKey, IssuedAtMs: grant.IssuedAtMS,
		ExpiresAtMs: grant.ExpiresAtMS, Signature: grant.Signature,
		InputJson: `{"ward_id":"WARD-1","nurse_station_id":"NS-1","status":"AVAILABLE","limit":20}`,
	}
	resp, callErr := h.InvokeAgentCapability(t.Context(), request)
	if callErr != nil {
		t.Fatal(callErr)
	}
	if resp.Base.Code != 0 || !resp.Authoritative ||
		!strings.Contains(resp.ResultJson, "BED-1") ||
		strings.Contains(resp.ResultJson, "BED-2") ||
		beds.calls != 1 {
		t.Fatalf("bed candidates response=%+v store calls=%d", resp, beds.calls)
	}
	request.InputJson = `{"ward_id":"WARD-1","nurse_station_id":"NS-2","status":"AVAILABLE"}`
	denied, callErr := h.InvokeAgentCapability(t.Context(), request)
	if callErr != nil {
		t.Fatal(callErr)
	}
	if denied.Base.Code == 0 || denied.Outcome != "DENIED" || beds.calls != 1 {
		t.Fatalf("cross-station response=%+v store calls=%d", denied, beds.calls)
	}
}

func (s *handlerCaseStore) CreateCase(
	_ context.Context, item *mra.InpatientCaseDTO, actor, _, _ string,
) (*mra.InpatientCaseDTO, error) {
	s.actor = actor
	out := *item
	out.CaseNo = "CASE_STORED"
	return &out, nil
}

func TestPatientArchiveHandlerUsesTrustedPatientIdentity(t *testing.T) {
	archives := &patientArchiveStore{}
	h := New(biz.NewService(biz.Dependencies{Archives: archives}))
	ctx := metainfo.WithPersistentValue(context.Background(), "x-patient-id", "P_TRUSTED")
	resp, err := h.ListPatientArchives(ctx, &mra.ListPatientArchivesReq{PatientId: "P_FORGED"})
	if err != nil || resp.Base.Code != 0 || archives.patientID != "P_TRUSTED" {
		t.Fatalf("patient archives = %+v, %v; patient=%q", resp, err, archives.patientID)
	}
}
func (*handlerCaseStore) GetCase(context.Context, string) (*mra.InpatientCaseDTO, error) {
	return nil, errno.ErrNotFound
}
func (*handlerCaseStore) GetCaseByPatient(context.Context, string) (*mra.InpatientCaseDTO, error) {
	return nil, errno.ErrNotFound
}
func (*handlerCaseStore) ListCases(context.Context, string, int32, int32) ([]*mra.InpatientCaseDTO, error) {
	return []*mra.InpatientCaseDTO{}, nil
}
func (*handlerCaseStore) UpdateCase(
	context.Context, string, int64, *mra.CaseProfile, map[string]string, []string, string, string, string,
) (*mra.InpatientCaseDTO, error) {
	return nil, errno.ErrNotFound
}
func (*handlerCaseStore) SaveImportCandidate(
	context.Context, *mra.ImportCandidateDTO, string, string,
) (*mra.ImportCandidateDTO, error) {
	return nil, errno.ErrNotFound
}
func (*handlerCaseStore) GetImportCandidate(context.Context, string) (*mra.ImportCandidateDTO, error) {
	return nil, errno.ErrNotFound
}
func (*handlerCaseStore) DiscardImportCandidate(context.Context, string, string, string, string) error {
	return errno.ErrNotFound
}
func (*handlerCaseStore) AcceptImportCandidate(
	context.Context, string, string, int64, *mra.CaseProfile, map[string]string, []string, string, string, string,
) (*mra.InpatientCaseDTO, error) {
	return nil, errno.ErrNotFound
}

func TestHandlerUsesTrustedGatewayIdentityAndMapsBusinessErrors(t *testing.T) {
	store := &handlerCaseStore{}
	h := New(biz.NewService(biz.Dependencies{Cases: store}))
	ctx := metainfo.WithPersistentValue(context.Background(), "x-doctor-id", "DOC_TRUSTED")
	resp, err := h.CreateCase(ctx, &mra.CreateCaseReq{
		PatientId: "P1",
		DoctorId:  "DOC_FORGED",
		RequestId: "REQ_1",
		Reason:    "建档",
		Profile:   &mra.CaseProfile{PatientId: "P1", DisplayName: "患者"},
	})
	if err != nil || resp.Base.Code != 0 || store.actor != "DOC_TRUSTED" {
		t.Fatalf("create case = %+v, %v; actor=%q", resp, err, store.actor)
	}
	missing, err := h.GetCase(ctx, &mra.GetCaseReq{CaseNo: "missing"})
	if err != nil || missing.Base.Code != 40401 {
		t.Fatalf("missing case = %+v, %v", missing, err)
	}
}
