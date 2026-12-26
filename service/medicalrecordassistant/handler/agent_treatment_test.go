package handler

import (
	"context"
	"strings"
	"testing"
	"time"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/agentcapability"
	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordassistant/biz"
)

type treatmentClinicalStore struct {
	biz.ClinicalWorkflowStore
	records      []*mra.InpatientRecordDTO
	observations []*mra.InpatientObservationDTO
}

func (s *treatmentClinicalStore) ListInpatientRecords(
	context.Context, string, string, string, string, string, int32, int32,
) ([]*mra.InpatientRecordDTO, error) {
	return s.records, nil
}

func (s *treatmentClinicalStore) ListInpatientObservations(
	context.Context, string, string, string, int32, int32,
) ([]*mra.InpatientObservationDTO, error) {
	return s.observations, nil
}

type treatmentDocumentStore struct {
	biz.DocumentStore
	documents []*mra.DocumentDTO
	templates []*mra.DocumentTemplateDTO
}

func (s *treatmentDocumentStore) ListDocuments(
	context.Context, string, string, string, int32, int32,
) ([]*mra.DocumentDTO, error) {
	return s.documents, nil
}

func (s *treatmentDocumentStore) ListDocumentTemplates(
	context.Context, string, int32, int32,
) ([]*mra.DocumentTemplateDTO, error) {
	return s.templates, nil
}

type treatmentResultStore struct {
	biz.ClinicalResultStore
	results []*mra.ClinicalResultDTO
}

type treatmentWritableDocumentStore struct {
	biz.DocumentStore
	savedSections  map[string]string
	savedCitations int
}

func (s *treatmentWritableDocumentStore) CreateDocument(
	_ context.Context, encounterNo, _, title, doctorID, reason, _ string, _ int64,
) (*mra.DocumentDTO, error) {
	return &mra.DocumentDTO{
		DocumentId: "DOC-GEN", EncounterNo: encounterNo,
		PatientId: "P1", Title: title, Status: "DRAFT",
		CurrentVersion: 1, CreatedBy: doctorID,
	}, nil
}

func (s *treatmentWritableDocumentStore) SaveAgentDocumentVersion(
	_ context.Context, documentID string, _ int64, sections map[string]string,
	_, _, _, _, _ string, citations []*mra.DocumentCitationDTO,
	_, _ string,
) (*mra.DocumentDTO, error) {
	s.savedSections = sections
	s.savedCitations = len(citations)
	return &mra.DocumentDTO{
		DocumentId: documentID, EncounterNo: "ENC-1", PatientId: "P1",
		Title: "今日病程", Status: "DRAFT", CurrentVersion: 2,
		Current: &mra.DocumentVersionDTO{
			VersionNo: 2, Sections: sections, Narrative: "患者服用阿莫西林后病情平稳。",
		},
	}, nil
}

type treatmentQualityStore struct {
	biz.QualityStore
}

func (treatmentQualityStore) CreateQualityRun(
	_ context.Context, runID, encounterNo, documentID, _, _ string,
) (*mra.QualityRunDTO, error) {
	return &mra.QualityRunDTO{
		RunId: runID, EncounterNo: encounterNo, DocumentId: documentID,
		Status: "COMPLETED", BlockerCount: 0, DefectCount: 0,
	}, nil
}

type treatmentArchiveStore struct {
	biz.ArchiveStore
	calls int
}

func (s *treatmentArchiveStore) CreateArchive(
	_ context.Context, archiveID, encounterNo, reason, doctorID, requestID string,
) (*mra.ArchiveDTO, error) {
	s.calls++
	return &mra.ArchiveDTO{
		ArchiveId: archiveID, EncounterNo: encounterNo,
		CreatedBy: doctorID, SnapshotVersion: 1, Status: "ARCHIVED",
	}, nil
}

func (s *treatmentResultStore) ListClinicalResults(
	context.Context, string, string, bool, int32, int32,
) ([]*mra.ClinicalResultDTO, error) {
	return s.results, nil
}

func treatmentHandlerCatalog() handlerAgentCatalog {
	return handlerAgentCatalog{versions: []*biz.AgentCapabilityVersion{
		{
			CapabilityID: "doctor.treatment_context.read", CapabilityVersion: 1,
			ActorRoles: []string{"DOCTOR"}, RiskLevel: "L0",
			State: "PUBLISHED", EffectiveFromMS: 1,
		},
	}}
}

func TestInvokeTreatmentContextReturnsCasePrescriptionsDocumentsAndEvidence(t *testing.T) {
	encounters := &capabilityEncounterStore{encounter: &mra.EncounterDTO{
		EncounterNo: "ENC-1", CaseNo: "CASE-1", PatientId: "P1",
		Status: "IN_HOSPITAL", Version: 4,
	}}
	documents := &treatmentDocumentStore{
		documents: []*mra.DocumentDTO{{
			DocumentId: "DOC-1", EncounterNo: "ENC-1", PatientId: "P1",
			CurrentVersion: 2, Status: "DRAFT",
		}},
		templates: []*mra.DocumentTemplateDTO{{
			DocType: "DAILY_PROGRESS_NOTE", Version: 1,
			Sections: []string{"病情变化", "诊疗计划"},
		}},
	}
	clinical := &treatmentClinicalStore{
		records: []*mra.InpatientRecordDTO{{
			RecordId: "MED-1", EncounterNo: "ENC-1", PatientId: "P1",
			ResourceType: "MEDICATION_ORDER", Status: "SUBMITTED", Version: 3,
			DataJson: `{"drug_name":"阿莫西林","dose":"0.5g"}`,
		}},
		observations: []*mra.InpatientObservationDTO{{
			ObservationId: "OBS-1", EncounterNo: "ENC-1", PatientId: "P1",
			Category: "VITAL_SIGNS",
		}},
	}
	results := &treatmentResultStore{results: []*mra.ClinicalResultDTO{{
		ResultId: "LAB-1", ReportVersion: 2, EncounterNo: "ENC-1", PatientId: "P1",
	}}}
	h := New(biz.NewService(biz.Dependencies{
		Encounters: encounters, Documents: documents, Clinical: clinical,
		Results: results, AgentCapabilities: treatmentHandlerCatalog(),
	})).WithAgentCredentialSecret("core-test-only-signing-secret")
	nowMS := time.Now().UnixMilli()
	grant, err := agentcapability.SignGrant(agentcapability.Grant{
		GrantID: "GRANT-TREATMENT-1", TaskID: "TASK-TREATMENT-1",
		DelegationID: "DELEGATION-TREATMENT-1",
		CapabilityID: "doctor.treatment_context.read", CapabilityVer: 1,
		ActorID: "DOC-1", ActorRole: "DOCTOR",
		ObjectType: "encounter", ObjectID: "ENC-1",
		PlanHash: "plan-treatment-1", IdempotencyKey: "TASK-TREATMENT-1:context-1",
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
		InputJson: `{"patient_id":"P1","encounter_no":"ENC-1","limit":100}`,
	})
	if callErr != nil {
		t.Fatal(callErr)
	}
	if resp.Base.Code != 0 || !resp.Authoritative ||
		!strings.Contains(resp.ResultJson, "阿莫西林") ||
		!strings.Contains(resp.ResultJson, "DOC-1") ||
		!strings.Contains(resp.ResultJson, "LAB-1") ||
		!strings.Contains(resp.EvidenceJson, "inpatient_record") {
		t.Fatalf("treatment context response=%+v", resp)
	}
}

func TestInvokeTreatmentRecordSavesUnconfirmedDraftAndRunsQuality(t *testing.T) {
	documents := &treatmentWritableDocumentStore{}
	quality := treatmentQualityStore{}
	h := New(biz.NewService(biz.Dependencies{
		Encounters: &capabilityEncounterStore{encounter: &mra.EncounterDTO{
			EncounterNo: "ENC-1", PatientId: "P1", Status: "IN_HOSPITAL", Version: 4,
		}},
		Documents: documents, Quality: quality,
		AgentCapabilities: handlerAgentCatalog{versions: []*biz.AgentCapabilityVersion{{
			CapabilityID:      "doctor.treatment_record.generate",
			CapabilityVersion: 1, ActorRoles: []string{"DOCTOR"},
			RiskLevel: "L1", State: "PUBLISHED", EffectiveFromMS: 1,
		}}},
	})).WithAgentCredentialSecret("core-test-only-signing-secret")
	nowMS := time.Now().UnixMilli()
	grant, err := agentcapability.SignGrant(agentcapability.Grant{
		GrantID: "GRANT-GENERATE", TaskID: "TASK-GENERATE",
		DelegationID: "DELEGATION-GENERATE",
		CapabilityID: "doctor.treatment_record.generate", CapabilityVer: 1,
		ActorID: "DOC-1", ActorRole: "DOCTOR",
		ObjectType: "encounter", ObjectID: "ENC-1", ExpectedVersion: 4,
		PlanHash: "plan-generate", IdempotencyKey: "TASK-GENERATE:generate-1",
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
		InputJson: `{
			"encounter_no":"ENC-1","expected_version":4,
			"doc_type":"DAILY_PROGRESS_NOTE","title":"今日病程",
			"sections":{"病情变化":"患者服用阿莫西林后病情平稳。","诊疗计划":"继续观察。"},
			"narrative":"患者服用阿莫西林后病情平稳。",
			"citations_json":"[{\"evidence_id\":\"inpatient_record:MED-1:3\",\"field\":\"prescription\",\"quote\":\"阿莫西林\"}]",
			"reason":"根据医生意图生成病程"
		}`,
	})
	if callErr != nil {
		t.Fatal(callErr)
	}
	if resp.Base.Code != 0 || !resp.Authoritative ||
		!strings.Contains(resp.ResultJson, "DOC-GEN") ||
		!strings.Contains(resp.ResultJson, "QRUN_") ||
		documents.savedCitations != 1 ||
		documents.savedSections["诊疗计划"] != "继续观察。" {
		t.Fatalf("generate response=%+v saved=%+v", resp, documents)
	}
}

func TestInvokeTreatmentArchiveRequiresExplicitDoctorRequest(t *testing.T) {
	archives := &treatmentArchiveStore{}
	h := New(biz.NewService(biz.Dependencies{
		Encounters: &capabilityEncounterStore{encounter: &mra.EncounterDTO{
			EncounterNo: "ENC-1", PatientId: "P1", Status: "DISCHARGED", Version: 5,
		}},
		Archives: archives,
		AgentCapabilities: handlerAgentCatalog{versions: []*biz.AgentCapabilityVersion{{
			CapabilityID:      "doctor.inpatient.archive",
			CapabilityVersion: 1, ActorRoles: []string{"DOCTOR"},
			RiskLevel: "L1", State: "PUBLISHED", EffectiveFromMS: 1,
		}}},
	})).WithAgentCredentialSecret("core-test-only-signing-secret")
	nowMS := time.Now().UnixMilli()
	for _, test := range []struct {
		name         string
		explicit     bool
		wantOutcome  string
		wantArchives int
	}{
		{name: "implicit archive denied", explicit: false, wantOutcome: "DENIED", wantArchives: 0},
		{name: "explicit doctor archive", explicit: true, wantOutcome: "SUCCEEDED", wantArchives: 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			grant, err := agentcapability.SignGrant(agentcapability.Grant{
				GrantID: "GRANT-ARCHIVE-" + test.name, TaskID: "TASK-ARCHIVE-" + test.name,
				DelegationID: "DELEGATION-ARCHIVE-" + test.name,
				CapabilityID: "doctor.inpatient.archive", CapabilityVer: 1,
				ActorID: "DOC-1", ActorRole: "DOCTOR",
				ObjectType: "encounter", ObjectID: "ENC-1", ExpectedVersion: 5,
				PlanHash: "plan-archive", IdempotencyKey: "TASK-ARCHIVE:archive-1",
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
				InputJson: `{"encounter_no":"ENC-1","patient_id":"P1","expected_version":5,"reason":"医生要求归档","explicit_doctor_request":` +
					map[bool]string{true: "true", false: "false"}[test.explicit] + `}`,
			})
			if callErr != nil {
				t.Fatal(callErr)
			}
			if resp.Outcome != test.wantOutcome || archives.calls != test.wantArchives {
				t.Fatalf("response=%+v archive calls=%d", resp, archives.calls)
			}
		})
	}
}
