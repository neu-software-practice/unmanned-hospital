package handler

import (
	"context"
	"testing"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordagent"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordagent/biz"
)

type unusedAgentStore struct{ biz.Store }

type unusedCapabilityGateway struct{}

func (unusedCapabilityGateway) Invoke(
	context.Context, biz.Invocation,
) (biz.CapabilityResult, error) {
	return biz.CapabilityResult{}, nil
}

func TestCreateTaskIgnoresBodyActorWithoutGatewayMetadata(t *testing.T) {
	h := New(biz.NewService(biz.Dependencies{
		Store: unusedAgentStore{}, Core: unusedCapabilityGateway{},
		Generator: noOpGenerator{}, Reviewer: noReviewer{},
		Options: biz.Options{CredentialSecret: "handler-test-secret"},
	}))
	resp, err := h.CreateTask(t.Context(), &mra.CreateTaskReq{
		Actor:    &mra.ActorContext{ActorId: "P1", Role: "PATIENT"},
		TaskKind: biz.TaskKindPatientSummary, PatientId: "P1",
		Goal: "总结住院资料", IdempotencyKey: "idem", ExpiresAtMs: 100_000,
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Base == nil || resp.Base.Code != errno.ErrUnauthorized.Code {
		t.Fatalf("forged request-body actor response=%+v", resp)
	}
}

type noOpGenerator struct{}

func (noOpGenerator) Generate(
	context.Context, biz.GenerationInput,
) (biz.GenerationResult, error) {
	return biz.GenerationResult{}, nil
}

type noReviewer struct{}

func (noReviewer) Review(
	context.Context, biz.ReviewRequest,
) (biz.ReviewRecord, error) {
	return biz.ReviewRecord{}, nil
}
