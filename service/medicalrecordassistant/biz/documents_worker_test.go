package biz

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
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
	existing *mra.DocumentDTO
	created  *mra.DocumentGenerationTaskDTO
}

func (s *generationCreateStore) ListDocuments(
	context.Context, string, string, string, int32, int32,
) ([]*mra.DocumentDTO, error) {
	return []*mra.DocumentDTO{s.existing}, nil
}

func (s *generationCreateStore) CreateGenerationTask(
	_ context.Context, task *mra.DocumentGenerationTaskDTO, _, _ string,
) (*mra.DocumentGenerationTaskDTO, error) {
	s.created = task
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
		resp.Task.TaskId == "" {
		t.Fatalf("created=%+v response=%+v", store.created, resp)
	}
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
