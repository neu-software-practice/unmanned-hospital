package biz

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordassistant/engine"
)

type qualityWorkerStore struct {
	claimTaskID   string
	input         *engine.QualityInput
	failedCode    string
	failedMessage string
	completed     bool
}

func (s *qualityWorkerStore) CreateQualityRun(
	context.Context, string, string, string, string, string,
) (*mra.QualityRunDTO, error) {
	return nil, errors.New("not used")
}

func (s *qualityWorkerStore) GetQualityRun(
	context.Context, string, string,
) (*mra.QualityRunDTO, error) {
	return nil, errors.New("not used")
}

func (s *qualityWorkerStore) ListQualityRunsByDocument(
	context.Context, string, int32, int32,
) ([]*mra.QualityRunDTO, error) {
	return nil, errors.New("not used")
}

func (s *qualityWorkerStore) ListQualityDefects(
	context.Context, string, string, string, string, int32, int32,
) ([]*mra.QualityDefectDTO, error) {
	return nil, errors.New("not used")
}

func (s *qualityWorkerStore) SubmitDefectRemediation(
	context.Context, string, string, string, string, string,
) (*mra.QualityDefectDTO, error) {
	return nil, errors.New("not used")
}

func (s *qualityWorkerStore) AdjudicateQualityDefect(
	context.Context, string, string, string, int64, string, string,
) (*mra.QualityDefectDTO, error) {
	return nil, errors.New("not used")
}

func (s *qualityWorkerStore) ClaimQualityAITask(
	context.Context,
) (string, *engine.QualityInput, error) {
	return s.claimTaskID, s.input, nil
}

func (s *qualityWorkerStore) CompleteQualityAITask(
	context.Context, string, int32, engine.QualityAIResult,
) (*mra.QualityRunDTO, error) {
	s.completed = true
	return &mra.QualityRunDTO{}, nil
}

func (s *qualityWorkerStore) FailQualityAITask(
	_ context.Context, _ string, _ int32, code, message string,
) (*mra.QualityRunDTO, error) {
	s.failedCode = code
	s.failedMessage = message
	return &mra.QualityRunDTO{}, nil
}

type failingQualityAnalyzer struct {
	err error
}

func (a failingQualityAnalyzer) AnalyzeQuality(
	context.Context, engine.QualityInput,
) (engine.QualityAIResult, error) {
	return engine.QualityAIResult{}, a.err
}

func TestQualityWorkerFailsClosedWithoutModelOrIndependentTask(t *testing.T) {
	store := &qualityWorkerStore{
		claimTaskID: "QAI_1",
		input:       &engine.QualityInput{SourceTaskID: "QAI_1", SourceGeneration: "GEN_0"},
	}
	service := NewService(Dependencies{Quality: store})
	processed, err := service.RunQualityAIOnce(t.Context())
	if err != nil || !processed || store.failedCode != "MODEL_DISABLED" ||
		store.failedMessage != "quality model is disabled or not configured" || store.completed {
		t.Fatalf("disabled worker processed=%v err=%v failed=%q message=%q completed=%v",
			processed, err, store.failedCode, store.failedMessage, store.completed)
	}

	self := &qualityWorkerStore{
		claimTaskID: "TASK_1",
		input:       &engine.QualityInput{SourceTaskID: "TASK_1", SourceGeneration: "TASK_1"},
	}
	service = NewService(Dependencies{Quality: self})
	processed, err = service.RunQualityAIOnce(t.Context())
	if err != nil || !processed || self.failedCode != "SELF_QC_FORBIDDEN" || self.completed {
		t.Fatalf("self-QC worker processed=%v err=%v failed=%q completed=%v",
			processed, err, self.failedCode, self.completed)
	}
}

type qualityListStore struct {
	qualityWorkerStore
	runs       []*mra.QualityRunDTO
	listErr    error
	listCalls  int
	documentID string
	limit      int32
	offset     int32
}

func (s *qualityListStore) ListQualityRunsByDocument(
	_ context.Context, documentID string, limit, offset int32,
) ([]*mra.QualityRunDTO, error) {
	s.listCalls++
	s.documentID, s.limit, s.offset = documentID, limit, offset
	if s.listErr != nil {
		return nil, s.listErr
	}
	return s.runs, nil
}

type qualityAccessStore struct {
	AccessStore
	doctorID   string
	documentID string
	calls      int
	err        error
}

func (s *qualityAccessStore) RequireDocumentAccess(
	_ context.Context, doctorID, documentID string,
) error {
	s.calls++
	s.doctorID, s.documentID = doctorID, documentID
	return s.err
}

func (s *qualityAccessStore) AuditAccess(
	context.Context, string, string, string, string, string,
) error {
	return nil
}

func int32Pointer(value int32) *int32 {
	return &value
}

func stringPointer(value string) *string {
	return &value
}

func TestListDocumentQualityRunsValidatesRequest(t *testing.T) {
	tests := []struct {
		name string
		req  *mra.ListDocumentQualityRunsReq
	}{
		{name: "nil request", req: nil},
		{name: "empty document", req: &mra.ListDocumentQualityRunsReq{
			DocumentId: " ",
			DoctorId:   stringPointer("DOC_1"),
		}},
		{name: "empty doctor", req: &mra.ListDocumentQualityRunsReq{
			DocumentId: "DOC_1",
		}},
		{name: "negative offset", req: &mra.ListDocumentQualityRunsReq{
			DocumentId: "DOC_1",
			DoctorId:   stringPointer("DOC_1"),
			Offset:     int32Pointer(-1),
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			store := &qualityListStore{}
			access := &qualityAccessStore{}
			service := NewService(Dependencies{Quality: store, Access: access})
			_, err := service.ListDocumentQualityRuns(t.Context(), test.req)
			if err == nil || errno.CodeOf(err) != errno.ErrInvalidParam.Code {
				t.Fatalf("error = %v, want invalid param", err)
			}
			if store.listCalls != 0 || access.calls != 0 {
				t.Fatalf("invalid request reached access=%d store=%d",
					access.calls, store.listCalls)
			}
		})
	}
}

func TestListDocumentQualityRunsChecksDocumentAccess(t *testing.T) {
	store := &qualityListStore{}
	access := &qualityAccessStore{err: errno.ErrForbidden}
	service := NewService(Dependencies{Quality: store, Access: access})
	_, err := service.ListDocumentQualityRuns(
		t.Context(),
		&mra.ListDocumentQualityRunsReq{
			DocumentId: "DOC_1",
			DoctorId:   stringPointer("DOC_1"),
		},
	)
	if !errors.Is(err, errno.ErrForbidden) {
		t.Fatalf("error = %v, want forbidden", err)
	}
	if access.calls != 1 || access.doctorID != "DOC_1" || access.documentID != "DOC_1" ||
		store.listCalls != 0 {
		t.Fatalf("access calls=%d doctor=%q document=%q store=%d",
			access.calls, access.doctorID, access.documentID, store.listCalls)
	}
}

func TestListDocumentQualityRunsMapsRunsAndLimits(t *testing.T) {
	runs := []*mra.QualityRunDTO{
		{
			RunId: "QRUN_3", DocumentId: "DOC_1", DocumentVersionId: "VER_3",
			DocumentVersion: 3, Status: "COMPLETE", DeterministicStatus: "PASS",
			AiStatus: "READY", AiTaskId: "QAI_3", BlockerCount: 0, DefectCount: 1,
			CreatedAtMs: 3000, CompletedAtMs: 3100,
		},
		{
			RunId: "QRUN_2", DocumentId: "DOC_1", DocumentVersionId: "VER_2",
			DocumentVersion: 2, Status: "DETERMINISTIC_COMPLETE", DeterministicStatus: "FAIL",
			AiStatus: "FAILED", AiTaskId: "QAI_2", BlockerCount: 1, DefectCount: 2,
			AiErrorCode: "MODEL_DISABLED", AiErrorMessage: "quality model is disabled",
			CreatedAtMs: 2000, CompletedAtMs: 2100,
		},
	}
	tests := []struct {
		name       string
		limit      *int32
		offset     *int32
		wantLimit  int32
		wantOffset int32
	}{
		{name: "default limit", wantLimit: 20},
		{name: "zero limit", limit: int32Pointer(0), wantLimit: 20},
		{name: "negative limit", limit: int32Pointer(-3), wantLimit: 20},
		{name: "limit capped", limit: int32Pointer(500), wantLimit: 100},
		{name: "explicit limit", limit: int32Pointer(15), offset: int32Pointer(2), wantLimit: 15, wantOffset: 2},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			store := &qualityListStore{runs: runs}
			access := &qualityAccessStore{}
			service := NewService(Dependencies{Quality: store, Access: access})
			resp, err := service.ListDocumentQualityRuns(
				t.Context(),
				&mra.ListDocumentQualityRunsReq{
					DocumentId: " DOC_1 ",
					Limit:      test.limit,
					Offset:     test.offset,
					DoctorId:   stringPointer("DOC_1"),
				},
			)
			if err != nil {
				t.Fatal(err)
			}
			if access.calls != 1 || access.documentID != "DOC_1" ||
				store.documentID != "DOC_1" || store.limit != test.wantLimit ||
				store.offset != test.wantOffset ||
				len(resp.Runs) != 2 || resp.Runs[0].RunId != "QRUN_3" ||
				resp.Runs[1].AiErrorCode != "MODEL_DISABLED" ||
				resp.Runs[1].AiErrorMessage != "quality model is disabled" ||
				resp.Runs[1].BlockerCount != 1 || resp.Runs[1].DefectCount != 2 ||
				resp.Runs[1].DocumentVersionId != "VER_2" ||
				resp.Runs[1].DocumentVersion != 2 ||
				resp.Runs[1].DeterministicStatus != "FAIL" ||
				resp.Runs[1].AiStatus != "FAILED" ||
				resp.Runs[1].CreatedAtMs != 2000 || resp.Runs[1].CompletedAtMs != 2100 {
				t.Fatalf("access=%+v store=%+v resp=%+v", access, store, resp)
			}
		})
	}
}

type qualityDefectStore struct {
	qualityWorkerStore
	remediationCalls    int
	remediationDefectID string
	remediationEvidence string
	remediationReason   string
	remediationDoctorID string
	remediationRequest  string
	adjudicateCalls     int
	adjudicateDefectID  string
	adjudicateDecision  string
	adjudicateReason    string
	adjudicateExpiresAt int64
	adjudicateDoctorID  string
	adjudicateRequest   string
}

func (s *qualityDefectStore) SubmitDefectRemediation(
	_ context.Context, defectID, evidence, reason, actorID, requestID string,
) (*mra.QualityDefectDTO, error) {
	s.remediationCalls++
	s.remediationDefectID = defectID
	s.remediationEvidence = evidence
	s.remediationReason = reason
	s.remediationDoctorID = actorID
	s.remediationRequest = requestID
	return &mra.QualityDefectDTO{
		DefectId: defectID, Status: "REMEDIATION_SUBMITTED",
		ClosureEvidence: evidence, DoctorReason: reason,
	}, nil
}

func (s *qualityDefectStore) AdjudicateQualityDefect(
	_ context.Context, defectID, decision, reason string, waiverExpiresAtMS int64,
	actorID, requestID string,
) (*mra.QualityDefectDTO, error) {
	s.adjudicateCalls++
	s.adjudicateDefectID = defectID
	s.adjudicateDecision = decision
	s.adjudicateReason = reason
	s.adjudicateExpiresAt = waiverExpiresAtMS
	s.adjudicateDoctorID = actorID
	s.adjudicateRequest = requestID
	status := "OPEN"
	switch decision {
	case "DISMISS":
		status = "DISMISSED"
	case "RESOLVE":
		status = "RESOLVED"
	case "WAIVE":
		status = "WAIVED"
	}
	return &mra.QualityDefectDTO{
		DefectId: defectID, Status: status,
		DoctorDecision: decision, DoctorReason: reason,
	}, nil
}

func TestSubmitDefectRemediationAllowsEmptyEvidenceAndReason(t *testing.T) {
	tests := []struct {
		name     string
		evidence string
		reason   string
	}{
		{name: "empty strings", evidence: "", reason: ""},
		{name: "whitespace only", evidence: "  \t ", reason: "  "},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			store := &qualityDefectStore{}
			service := NewService(Dependencies{Quality: store})
			resp, err := service.SubmitDefectRemediation(
				t.Context(),
				&mra.SubmitDefectRemediationReq{
					DefectId:  "QDF_1",
					Evidence:  test.evidence,
					Reason:    test.reason,
					RequestId: "REQ_REMEDIATE_1",
					DoctorId:  "DOC_1",
				},
			)
			if err != nil || resp == nil || resp.Base == nil || resp.Base.Code != 0 ||
				resp.Defect == nil {
				t.Fatalf("response=%+v err=%v", resp, err)
			}
			if store.remediationCalls != 1 ||
				store.remediationDefectID != "QDF_1" ||
				store.remediationEvidence != "" || store.remediationReason != "" ||
				store.remediationDoctorID != "DOC_1" ||
				store.remediationRequest != "REQ_REMEDIATE_1" {
				t.Fatalf("store=%+v", store)
			}
		})
	}
}

func TestSubmitDefectRemediationRejectsInvalidRequest(t *testing.T) {
	tests := []struct {
		name string
		req  *mra.SubmitDefectRemediationReq
	}{
		{name: "nil request", req: nil},
		{name: "missing defect", req: &mra.SubmitDefectRemediationReq{
			RequestId: "REQ_1", DoctorId: "DOC_1",
		}},
		{name: "missing request", req: &mra.SubmitDefectRemediationReq{
			DefectId: "QDF_1", DoctorId: "DOC_1",
		}},
		{name: "missing doctor", req: &mra.SubmitDefectRemediationReq{
			DefectId: "QDF_1", RequestId: "REQ_1",
		}},
		{name: "evidence too long", req: &mra.SubmitDefectRemediationReq{
			DefectId: "QDF_1", Evidence: strings.Repeat("证", 2001),
			RequestId: "REQ_1", DoctorId: "DOC_1",
		}},
		{name: "reason too long", req: &mra.SubmitDefectRemediationReq{
			DefectId: "QDF_1", Reason: strings.Repeat("因", 501),
			RequestId: "REQ_1", DoctorId: "DOC_1",
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			store := &qualityDefectStore{}
			service := NewService(Dependencies{Quality: store})
			_, err := service.SubmitDefectRemediation(t.Context(), test.req)
			if err == nil || errno.CodeOf(err) != errno.ErrInvalidParam.Code {
				t.Fatalf("error = %v, want invalid param", err)
			}
			if store.remediationCalls != 0 {
				t.Fatalf("invalid request reached store %d times", store.remediationCalls)
			}
		})
	}
}

func TestAdjudicateQualityDefectAllowsEmptyReason(t *testing.T) {
	waiverExpiresAt := time.Now().Add(time.Hour).UnixMilli()
	tests := []struct {
		name            string
		decision        string
		reason          string
		waiverExpiresAt int64
		wantStatus      string
	}{
		{
			name: "dismiss with empty reason", decision: "DISMISS", reason: "",
			wantStatus: "DISMISSED",
		},
		{
			name: "resolve with empty reason", decision: "RESOLVE", reason: "",
			wantStatus: "RESOLVED",
		},
		{
			name: "dismiss with whitespace reason", decision: "DISMISS", reason: "  \t ",
			wantStatus: "DISMISSED",
		},
		{
			name: "waive with empty reason", decision: "WAIVE", reason: "",
			waiverExpiresAt: waiverExpiresAt, wantStatus: "WAIVED",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			store := &qualityDefectStore{}
			service := NewService(Dependencies{Quality: store})
			resp, err := service.AdjudicateQualityDefect(
				t.Context(),
				&mra.AdjudicateQualityDefectReq{
					DefectId:          "QDF_1",
					Decision:          test.decision,
					Reason:            test.reason,
					WaiverExpiresAtMs: test.waiverExpiresAt,
					RequestId:         "REQ_ADJUDICATE_1",
					DoctorId:          "DOC_1",
				},
			)
			if err != nil || resp == nil || resp.Base == nil || resp.Base.Code != 0 ||
				resp.Defect == nil || resp.Defect.Status != test.wantStatus {
				t.Fatalf("response=%+v err=%v", resp, err)
			}
			if store.adjudicateCalls != 1 ||
				store.adjudicateDefectID != "QDF_1" ||
				store.adjudicateDecision != test.decision ||
				store.adjudicateReason != "" ||
				store.adjudicateExpiresAt != test.waiverExpiresAt ||
				store.adjudicateDoctorID != "DOC_1" ||
				store.adjudicateRequest != "REQ_ADJUDICATE_1" {
				t.Fatalf("store=%+v", store)
			}
		})
	}
}

func TestAdjudicateQualityDefectRejectsInvalidRequest(t *testing.T) {
	tests := []struct {
		name string
		req  *mra.AdjudicateQualityDefectReq
	}{
		{name: "nil request", req: nil},
		{name: "missing defect", req: &mra.AdjudicateQualityDefectReq{
			Decision: "DISMISS", RequestId: "REQ_1", DoctorId: "DOC_1",
		}},
		{name: "invalid decision", req: &mra.AdjudicateQualityDefectReq{
			DefectId: "QDF_1", Decision: "IGNORE", RequestId: "REQ_1", DoctorId: "DOC_1",
		}},
		{name: "missing request", req: &mra.AdjudicateQualityDefectReq{
			DefectId: "QDF_1", Decision: "DISMISS", DoctorId: "DOC_1",
		}},
		{name: "missing doctor", req: &mra.AdjudicateQualityDefectReq{
			DefectId: "QDF_1", Decision: "DISMISS", RequestId: "REQ_1",
		}},
		{name: "reason too long", req: &mra.AdjudicateQualityDefectReq{
			DefectId: "QDF_1", Decision: "DISMISS", Reason: strings.Repeat("因", 1001),
			RequestId: "REQ_1", DoctorId: "DOC_1",
		}},
		{name: "waive without future expiry", req: &mra.AdjudicateQualityDefectReq{
			DefectId: "QDF_1", Decision: "WAIVE",
			RequestId: "REQ_1", DoctorId: "DOC_1",
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			store := &qualityDefectStore{}
			service := NewService(Dependencies{Quality: store})
			_, err := service.AdjudicateQualityDefect(t.Context(), test.req)
			if err == nil || errno.CodeOf(err) != errno.ErrInvalidParam.Code {
				t.Fatalf("error = %v, want invalid param", err)
			}
			if store.adjudicateCalls != 0 {
				t.Fatalf("invalid request reached store %d times", store.adjudicateCalls)
			}
		})
	}
}

func TestQualityWorkerReportsQualitySpecificFailureMessages(t *testing.T) {
	tests := []struct {
		name        string
		err         error
		wantCode    string
		wantMessage string
	}{
		{
			name:        "model disabled",
			err:         engine.ErrModelDisabled,
			wantCode:    "MODEL_DISABLED",
			wantMessage: "quality model is disabled or not configured",
		},
		{
			name:        "model rate limited",
			err:         engine.ErrModelRateLimited,
			wantCode:    "MODEL_RATE_LIMITED",
			wantMessage: "quality model rate limited the request",
		},
		{
			name:        "invalid model output",
			err:         engine.ErrInvalidModelOutput,
			wantCode:    "INVALID_MODEL_OUTPUT",
			wantMessage: "quality model output failed schema validation",
		},
		{
			name:        "model timeout",
			err:         context.DeadlineExceeded,
			wantCode:    "MODEL_TIMEOUT",
			wantMessage: "quality model timed out",
		},
		{
			name:        "generic failure",
			err:         errors.New("upstream failed"),
			wantCode:    "QC_MODEL_FAILED",
			wantMessage: "quality model failed",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			store := &qualityWorkerStore{
				claimTaskID: "QAI_ERR",
				input: &engine.QualityInput{
					SourceTaskID: "QAI_ERR", SourceGeneration: "GEN_OTHER",
				},
			}
			service := NewService(Dependencies{
				Quality: store, QualityAI: failingQualityAnalyzer{err: test.err},
			})
			processed, err := service.RunQualityAIOnce(t.Context())
			if err != nil || !processed || store.completed {
				t.Fatalf("processed=%v err=%v completed=%v", processed, err, store.completed)
			}
			if store.failedCode != test.wantCode || store.failedMessage != test.wantMessage {
				t.Fatalf("failure = %q/%q, want %q/%q",
					store.failedCode, store.failedMessage, test.wantCode, test.wantMessage)
			}
		})
	}
}
