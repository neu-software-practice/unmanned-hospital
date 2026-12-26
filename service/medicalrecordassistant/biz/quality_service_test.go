package biz

import (
	"context"
	"errors"
	"testing"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordassistant/engine"
)

type qualityWorkerStore struct {
	claimTaskID string
	input       *engine.QualityInput
	failedCode  string
	completed   bool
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
	_ context.Context, _ string, _ int32, code, _ string,
) (*mra.QualityRunDTO, error) {
	s.failedCode = code
	return &mra.QualityRunDTO{}, nil
}

func TestQualityWorkerFailsClosedWithoutModelOrIndependentTask(t *testing.T) {
	store := &qualityWorkerStore{
		claimTaskID: "QAI_1",
		input:       &engine.QualityInput{SourceTaskID: "QAI_1", SourceGeneration: "GEN_0"},
	}
	service := NewService(Dependencies{Quality: store})
	processed, err := service.RunQualityAIOnce(t.Context())
	if err != nil || !processed || store.failedCode != "MODEL_DISABLED" || store.completed {
		t.Fatalf("disabled worker processed=%v err=%v failed=%q completed=%v",
			processed, err, store.failedCode, store.completed)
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
