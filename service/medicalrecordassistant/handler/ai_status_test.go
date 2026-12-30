package handler

import (
	"testing"

	"github.com/bytedance/gopkg/cloud/metainfo"
	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordassistant/biz"
)

func TestGetAssistantAiStatusUsesDoctorIdentityAndConfiguredStatus(t *testing.T) {
	h := New(biz.NewService(biz.Dependencies{
		AssistantAI: biz.AssistantAIConfig{
			DocumentGeneration: biz.AssistantModelConfig{
				Enabled: true, BaseURL: "https://doc.example/v1",
				APIKey: "doc-key", Model: "doc-model",
			},
			QualityAI: biz.AssistantModelConfig{Enabled: true, Model: "qc-model"},
		},
	}))
	ctx := metainfo.WithPersistentValue(t.Context(), "x-doctor-id", "DOC_1")
	resp, err := h.GetAssistantAiStatus(ctx, &mra.GetAssistantAiStatusReq{})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Base == nil || resp.Base.Code != 0 {
		t.Fatalf("base = %+v", resp.Base)
	}
	if resp.DocumentGeneration == nil || !resp.DocumentGeneration.Ready ||
		resp.DocumentGeneration.Reason != "READY" ||
		resp.DocumentGeneration.Provider != "openai-compatible" ||
		resp.DocumentGeneration.Model != "doc-model" {
		t.Fatalf("document_generation = %+v", resp.DocumentGeneration)
	}
	if resp.QualityAi == nil || !resp.QualityAi.Enabled || resp.QualityAi.Ready ||
		resp.QualityAi.Reason != "MODEL_CONFIG_INCOMPLETE" ||
		resp.QualityAi.Provider != "openai-compatible-qc" ||
		resp.QualityAi.Model != "qc-model" {
		t.Fatalf("quality_ai = %+v", resp.QualityAi)
	}

	unauthorized, err := h.GetAssistantAiStatus(
		t.Context(), &mra.GetAssistantAiStatusReq{},
	)
	if err != nil {
		t.Fatal(err)
	}
	if unauthorized.Base == nil || unauthorized.Base.Code != errno.ErrUnauthorized.Code {
		t.Fatalf("unauthorized base = %+v", unauthorized.Base)
	}
}
