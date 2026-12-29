package biz

import (
	"context"
	"errors"
	"testing"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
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
