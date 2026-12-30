package biz

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordassistant/engine"
)

type workerDocumentStore struct {
	DocumentStore
	task       *mra.DocumentGenerationTaskDTO
	input      *engine.GenerationInput
	completed  engine.DraftResult
	failCode   string
	failCalled bool
}

func (s *workerDocumentStore) ClaimGenerationTask(
	context.Context,
) (*mra.DocumentGenerationTaskDTO, *engine.GenerationInput, error) {
	return s.task, s.input, nil
}
func (s *workerDocumentStore) CompleteGenerationTask(
	_ context.Context, _ string, _ int32, result engine.DraftResult,
) (*mra.DocumentGenerationTaskDTO, error) {
	s.completed = result
	s.task.Status = "READY"
	return s.task, nil
}
func (s *workerDocumentStore) FailGenerationTask(
	_ context.Context, _ string, _ int32, code, _ string,
) (*mra.DocumentGenerationTaskDTO, error) {
	s.failCalled = true
	s.failCode = code
	s.task.Status = "FAILED"
	return s.task, nil
}

type fakeDocumentGenerator struct {
	result engine.DraftResult
	err    error
	calls  int
}

type signDocumentStore struct {
	DocumentStore
	document      *mra.DocumentDTO
	signedVersion int64
	contentHash   string
}

type generationCreateStore struct {
	DocumentStore
	existing          *mra.DocumentDTO
	document          *mra.DocumentDTO
	created           *mra.DocumentGenerationTaskDTO
	createNewDocument bool
	listCalls         int
}

func (s *generationCreateStore) GetDocument(
	context.Context, string,
) (*mra.DocumentDTO, error) {
	return s.document, nil
}

func (s *generationCreateStore) ListDocuments(
	context.Context, string, string, string, int32, int32,
) ([]*mra.DocumentDTO, error) {
	s.listCalls++
	if s.existing == nil {
		return []*mra.DocumentDTO{}, nil
	}
	return []*mra.DocumentDTO{s.existing}, nil
}

func (s *generationCreateStore) CreateGenerationTask(
	_ context.Context, task *mra.DocumentGenerationTaskDTO, _, _ string, createNewDocument bool,
) (*mra.DocumentGenerationTaskDTO, error) {
	s.created = task
	s.createNewDocument = createNewDocument
	return task, nil
}

func TestCreateGenerationTaskTargetsExistingDraftVersion(t *testing.T) {
	store := &generationCreateStore{existing: &mra.DocumentDTO{
		DocumentId:     "DOC_1",
		EncounterNo:    "ENC_1",
		DocType:        "FIRST_PROGRESS_NOTE",
		CurrentVersion: 4,
		Status:         documentDraft,
	}}
	service := NewService(Dependencies{Documents: store})
	resp, err := service.CreateDocumentGenerationTask(
		t.Context(),
		&mra.CreateDocumentGenerationTaskReq{
			EncounterNo: "ENC_1",
			DocType:     "FIRST_PROGRESS_NOTE",
			RequestId:   "REQ_GEN",
			DoctorId:    "DOC_1",
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if store.created.DocumentId != "DOC_1" ||
		store.created.BaseDocumentVersion != 4 ||
		store.createNewDocument ||
		store.listCalls != 1 ||
		resp.Task.TaskId == "" {
		t.Fatalf("created=%+v response=%+v", store.created, resp)
	}
}

func TestCreateGenerationTaskCreateNewDocumentSkipsExistingDraft(t *testing.T) {
	store := &generationCreateStore{existing: &mra.DocumentDTO{
		DocumentId:     "DOC_1",
		EncounterNo:    "ENC_1",
		DocType:        "FIRST_PROGRESS_NOTE",
		CurrentVersion: 4,
		Status:         documentDraft,
	}}
	service := NewService(Dependencies{Documents: store})
	createNew := true
	resp, err := service.CreateDocumentGenerationTask(
		t.Context(),
		&mra.CreateDocumentGenerationTaskReq{
			EncounterNo:       "ENC_1",
			DocType:           "FIRST_PROGRESS_NOTE",
			RequestId:         "REQ_GEN_NEW",
			DoctorId:          "DOC_1",
			CreateNewDocument: &createNew,
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if store.created == nil || store.created.DocumentId != "" ||
		store.created.BaseDocumentVersion != 0 ||
		!store.createNewDocument || store.listCalls != 0 ||
		resp.Task.TaskId == "" {
		t.Fatalf("created=%+v response=%+v listCalls=%d", store.created, resp, store.listCalls)
	}
}

func TestCreateGenerationTaskRejectsCreateNewDocumentWithDocumentID(t *testing.T) {
	store := &generationCreateStore{document: &mra.DocumentDTO{
		DocumentId:     "DOC_1",
		EncounterNo:    "ENC_1",
		DocType:        "FIRST_PROGRESS_NOTE",
		CurrentVersion: 4,
		Status:         documentDraft,
	}}
	service := NewService(Dependencies{Documents: store})
	createNew := true
	_, err := service.CreateDocumentGenerationTask(
		t.Context(),
		&mra.CreateDocumentGenerationTaskReq{
			EncounterNo:       "ENC_1",
			DocumentId:        "DOC_1",
			DocType:           "FIRST_PROGRESS_NOTE",
			RequestId:         "REQ_GEN_CONFLICT",
			DoctorId:          "DOC_1",
			CreateNewDocument: &createNew,
		},
	)
	if err == nil || errno.CodeOf(err) != errno.ErrInvalidParam.Code ||
		!strings.Contains(err.Error(), "create_new_document cannot be combined with document_id") {
		t.Fatalf("error = %v", err)
	}
	if store.created != nil {
		t.Fatalf("task was created: %+v", store.created)
	}
}

func TestCreateGenerationTaskExplicitFalsePreservesExistingDraftTarget(t *testing.T) {
	store := &generationCreateStore{existing: &mra.DocumentDTO{
		DocumentId:     "DOC_1",
		EncounterNo:    "ENC_1",
		DocType:        "FIRST_PROGRESS_NOTE",
		CurrentVersion: 4,
		Status:         documentDraft,
	}}
	service := NewService(Dependencies{Documents: store})
	createNew := false
	resp, err := service.CreateDocumentGenerationTask(
		t.Context(),
		&mra.CreateDocumentGenerationTaskReq{
			EncounterNo:       "ENC_1",
			DocType:           "FIRST_PROGRESS_NOTE",
			RequestId:         "REQ_GEN_EXPLICIT_FALSE",
			DoctorId:          "DOC_1",
			CreateNewDocument: &createNew,
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if store.created == nil || store.created.DocumentId != "DOC_1" ||
		store.created.BaseDocumentVersion != 4 ||
		store.createNewDocument || store.listCalls != 1 ||
		resp.Task.TaskId == "" {
		t.Fatalf("created=%+v response=%+v listCalls=%d", store.created, resp, store.listCalls)
	}
}

func TestCreateGenerationTaskTargetsExplicitSignedDocument(t *testing.T) {
	store := &generationCreateStore{document: &mra.DocumentDTO{
		DocumentId:     "DOC_SIGNED",
		EncounterNo:    "ENC_1",
		DocType:        "FIRST_PROGRESS_NOTE",
		CurrentVersion: 3,
		Status:         documentSigned,
	}}
	service := NewService(Dependencies{Documents: store})
	resp, err := service.CreateDocumentGenerationTask(
		t.Context(),
		&mra.CreateDocumentGenerationTaskReq{
			EncounterNo: "ENC_1",
			DocumentId:  "DOC_SIGNED",
			DocType:     "FIRST_PROGRESS_NOTE",
			RequestId:   "REQ_GEN_SIGNED",
			DoctorId:    "DOC_1",
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if store.created == nil || store.created.DocumentId != "DOC_SIGNED" ||
		store.created.BaseDocumentVersion != 3 || resp.Task.TaskId == "" {
		t.Fatalf("created=%+v response=%+v", store.created, resp)
	}
}

func TestCreateGenerationTaskRejectsImplicitSignedDocument(t *testing.T) {
	store := &generationCreateStore{existing: &mra.DocumentDTO{
		DocumentId:     "DOC_SIGNED",
		EncounterNo:    "ENC_1",
		DocType:        "FIRST_PROGRESS_NOTE",
		CurrentVersion: 2,
		Status:         documentSigned,
	}}
	service := NewService(Dependencies{Documents: store})
	_, err := service.CreateDocumentGenerationTask(
		t.Context(),
		&mra.CreateDocumentGenerationTaskReq{
			EncounterNo: "ENC_1",
			DocType:     "FIRST_PROGRESS_NOTE",
			RequestId:   "REQ_GEN_IMPLICIT_SIGNED",
			DoctorId:    "DOC_1",
		},
	)
	if err == nil || errno.CodeOf(err) != errno.ErrInvalidParam.Code ||
		!strings.Contains(err.Error(), "signed documents require explicit document_id") {
		t.Fatalf("error = %v", err)
	}
	if store.created != nil {
		t.Fatalf("task was created: %+v", store.created)
	}
}

func TestCreateGenerationTaskAllowsEditableExplicitTargetStates(t *testing.T) {
	for _, status := range []string{
		documentDraft, documentGenerated, documentQcBlocked, documentReady,
	} {
		t.Run(status, func(t *testing.T) {
			store := &generationCreateStore{document: &mra.DocumentDTO{
				DocumentId:     "DOC_EDIT",
				EncounterNo:    "ENC_1",
				DocType:        "FIRST_PROGRESS_NOTE",
				CurrentVersion: 5,
				Status:         status,
			}}
			service := NewService(Dependencies{Documents: store})
			resp, err := service.CreateDocumentGenerationTask(
				t.Context(),
				&mra.CreateDocumentGenerationTaskReq{
					EncounterNo: "ENC_1",
					DocumentId:  "DOC_EDIT",
					DocType:     "FIRST_PROGRESS_NOTE",
					RequestId:   "REQ_GEN_" + status,
					DoctorId:    "DOC_1",
				},
			)
			if err != nil {
				t.Fatal(err)
			}
			if store.created == nil || store.created.DocumentId != "DOC_EDIT" ||
				store.created.BaseDocumentVersion != 5 || resp.Task.TaskId == "" {
				t.Fatalf("created=%+v response=%+v", store.created, resp)
			}
		})
	}
}

func TestCreateGenerationTaskRejectsLockedOrHomepageTargets(t *testing.T) {
	for _, status := range []string{documentSubmitted, documentArchived, documentRevised} {
		t.Run(status, func(t *testing.T) {
			store := &generationCreateStore{document: &mra.DocumentDTO{
				DocumentId:     "DOC_LOCKED",
				EncounterNo:    "ENC_1",
				DocType:        "FIRST_PROGRESS_NOTE",
				CurrentVersion: 2,
				Status:         status,
			}}
			service := NewService(Dependencies{Documents: store})
			_, err := service.CreateDocumentGenerationTask(
				t.Context(),
				&mra.CreateDocumentGenerationTaskReq{
					EncounterNo: "ENC_1",
					DocumentId:  "DOC_LOCKED",
					DocType:     "FIRST_PROGRESS_NOTE",
					RequestId:   "REQ_GEN_LOCKED_" + status,
					DoctorId:    "DOC_1",
				},
			)
			if err == nil || errno.CodeOf(err) != errno.ErrInvalidParam.Code ||
				!strings.Contains(err.Error(), "only draft, generated or signed documents can be edited by AI") {
				t.Fatalf("error = %v", err)
			}
			if store.created != nil {
				t.Fatalf("task was created: %+v", store.created)
			}
		})
	}
	t.Run("homepage", func(t *testing.T) {
		store := &generationCreateStore{document: &mra.DocumentDTO{
			DocumentId: "HOME_ENC_1", EncounterNo: "ENC_1",
			DocType: "HOMEPAGE", CurrentVersion: 1, Status: documentDraft,
		}}
		service := NewService(Dependencies{Documents: store})
		_, err := service.CreateDocumentGenerationTask(
			t.Context(),
			&mra.CreateDocumentGenerationTaskReq{
				EncounterNo: "ENC_1",
				DocumentId:  "HOME_ENC_1",
				DocType:     "HOMEPAGE",
				RequestId:   "REQ_GEN_HOMEPAGE",
				DoctorId:    "DOC_1",
			},
		)
		if err == nil || errno.CodeOf(err) != errno.ErrInvalidParam.Code {
			t.Fatalf("error = %v", err)
		}
		if store.created != nil {
			t.Fatalf("task was created: %+v", store.created)
		}
	})
}

func (s *signDocumentStore) GetDocument(context.Context, string) (*mra.DocumentDTO, error) {
	return s.document, nil
}

func (s *signDocumentStore) SignDocument(
	_ context.Context,
	_ string,
	expectedVersion int64,
	statement, contentHash, signerID, _ string,
	signedAtMS int64,
) (*mra.DocumentDTO, error) {
	s.signedVersion = expectedVersion
	s.contentHash = contentHash
	out := *s.document
	out.Status = documentSigned
	out.Current = &mra.DocumentVersionDTO{
		VersionId: "VER_1",
		VersionNo: 1,
		Signed:    true,
		Signature: &mra.DocumentSignatureDTO{
			SignatureId: "SIG_1",
			VersionId:   "VER_1",
			SignerId:    signerID,
			Statement:   statement,
			ContentHash: contentHash,
			SignedAtMs:  signedAtMS,
		},
	}
	s.document = &out
	return &out, nil
}

func TestSignDocumentBindsCurrentVersionAndCanonicalHash(t *testing.T) {
	store := &signDocumentStore{document: &mra.DocumentDTO{
		DocumentId:     "DOC_1",
		CurrentVersion: 1,
		Status:         documentSubmitted,
		Current: &mra.DocumentVersionDTO{
			VersionId: "VER_1",
			VersionNo: 1,
			Sections:  map[string]string{"chief_complaint": "胸闷", "plan": "观察"},
			Narrative: "n",
		},
	}}
	service := NewService(Dependencies{Documents: store})
	resp, err := service.SignDocument(t.Context(), &mra.SignDocumentReq{
		DocumentId:      "DOC_1",
		ExpectedVersion: 1,
		Statement:       "本人已审核",
		DoctorId:        "DOC_1",
		RequestId:       "REQ_SIGN",
	})
	if err != nil {
		t.Fatal(err)
	}
	if store.signedVersion != 1 ||
		store.contentHash != "970c2b219255cdc9761dbbd520779ad7df7d095dcdeb4ba9c49004528d9e9fcd" ||
		resp.Document.Current.Signature.SignerId != "DOC_1" {
		t.Fatalf("version=%d hash=%s signature=%+v", store.signedVersion, store.contentHash, resp.Document.Current.Signature)
	}
}

func (g *fakeDocumentGenerator) GenerateDraft(
	context.Context, engine.GenerationInput,
) (engine.DraftResult, error) {
	g.calls++
	return g.result, g.err
}

func TestRunGenerationOnceCompletesTask(t *testing.T) {
	store := &workerDocumentStore{
		task:  &mra.DocumentGenerationTaskDTO{TaskId: "GEN_1", Status: "PROCESSING"},
		input: &engine.GenerationInput{DocType: "ADMISSION_RECORD"},
	}
	generator := &fakeDocumentGenerator{result: engine.DraftResult{
		PromptVersion: engine.PromptVersionAdmissionRecord,
		Draft: engine.GeneratedDraft{
			Sections: map[string]string{"chief_complaint": "胸闷[EV:ENC_CHIEF_COMPLAINT]"},
		},
	}}
	service := NewService(Dependencies{Documents: store, Generator: generator})
	processed, err := service.RunGenerationOnce(t.Context())
	if err != nil || !processed || generator.calls != 1 ||
		store.completed.Draft.Sections["chief_complaint"] == "" {
		t.Fatalf("processed=%v err=%v calls=%d completed=%+v", processed, err, generator.calls, store.completed)
	}
}

func TestRunGenerationOncePersistsFailClosedValidationError(t *testing.T) {
	store := &workerDocumentStore{
		task:  &mra.DocumentGenerationTaskDTO{TaskId: "GEN_2", Status: "PROCESSING"},
		input: &engine.GenerationInput{DocType: "FIRST_PROGRESS_NOTE"},
	}
	generator := &fakeDocumentGenerator{err: engine.ErrInvalidModelOutput}
	service := NewService(Dependencies{Documents: store, Generator: generator})
	processed, err := service.RunGenerationOnce(t.Context())
	if err != nil || !processed || !store.failCalled || store.failCode != "INVALID_MODEL_OUTPUT" {
		t.Fatalf("processed=%v err=%v fail=%v code=%q", processed, err, store.failCalled, store.failCode)
	}
	if store.completed.Draft.Sections != nil {
		t.Fatal("invalid model output reached the stored document")
	}
}

func TestRunGenerationOnceUsesRealPromptAndModelClient(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"sections\":{\"condition_summary\":\"胸闷两天[EV:ENC_CHIEF_COMPLAINT]。\",\"assessment\":\"胸闷待查[EV:ENC_ADMISSION_DIAGNOSIS]。\",\"plan\":\"资料不足\"},\"missing_information\":[\"缺少生命体征\"],\"safety_flags\":[\"NEEDS_CLINICIAN\"]}"}}],"usage":{"total_tokens":30}}`))
	}))
	defer server.Close()
	input := &engine.GenerationInput{
		DocType:  "FIRST_PROGRESS_NOTE",
		Template: []string{"condition_summary", "assessment", "plan"},
		CaseProfile: &mra.CaseProfile{
			PatientId: "P1", DisplayName: "患者", Gender: "MALE", Age: 55,
			Allergies: []string{"青霉素"}, ChronicDiseases: []string{"高血压"},
		},
		FieldStates: map[string]string{
			"display_name": "AVAILABLE", "gender": "AVAILABLE", "age": "AVAILABLE",
			"allergies": "AVAILABLE", "chronic_diseases": "AVAILABLE",
		},
		Encounter: &mra.EncounterDTO{
			PatientId: "P1", ChiefComplaint: "胸闷两天", AdmissionDiagnosis: "胸闷待查",
		},
		ClinicianNotes: "完善心电图并观察。",
		NowMS:          1_700_000_000_000,
	}
	store := &workerDocumentStore{
		task:  &mra.DocumentGenerationTaskDTO{TaskId: "GEN_REAL", Status: "PROCESSING"},
		input: input,
	}
	client := engine.NewModelClient(engine.ModelConfig{
		Enabled: true, BaseURL: server.URL, APIKey: "k", Model: "m",
		Provider: "test", Timeout: 2 * time.Second,
	})
	client.HTTP = server.Client()
	service := NewService(Dependencies{Documents: store, Generator: client})
	processed, err := service.RunGenerationOnce(t.Context())
	if err != nil || !processed || store.completed.Draft.Narrative == "" ||
		len(store.completed.Draft.Citations) != 2 ||
		store.completed.PromptVersion != engine.PromptVersionFirstProgress {
		t.Fatalf("processed=%v err=%v result=%+v", processed, err, store.completed)
	}
}

var _ DocumentStore = (*workerDocumentStore)(nil)
