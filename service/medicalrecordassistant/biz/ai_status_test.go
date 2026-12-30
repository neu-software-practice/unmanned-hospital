package biz

import (
	"encoding/json"
	"strings"
	"testing"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
)

func TestAssistantModelStatus(t *testing.T) {
	tests := []struct {
		name         string
		config       AssistantModelConfig
		provider     string
		wantEnabled  bool
		wantReady    bool
		wantReason   string
		wantModel    string
		wantProvider string
	}{
		{
			name: "disabled even with complete configuration",
			config: AssistantModelConfig{
				Enabled: false, BaseURL: "https://llm.example/v1",
				APIKey: "secret-key", Model: "doc-model",
			},
			provider:     AssistantDocumentGenerationProvider,
			wantReason:   AssistantAIReasonModelEnabledFalse,
			wantProvider: AssistantDocumentGenerationProvider,
		},
		{
			name: "enabled without any model configuration",
			config: AssistantModelConfig{
				Enabled: true,
			},
			provider:     AssistantDocumentGenerationProvider,
			wantEnabled:  true,
			wantReason:   AssistantAIReasonModelConfigIncomplete,
			wantProvider: AssistantDocumentGenerationProvider,
		},
		{
			name: "enabled missing base url",
			config: AssistantModelConfig{
				Enabled: true, APIKey: "secret-key", Model: "doc-model",
			},
			provider:     AssistantDocumentGenerationProvider,
			wantEnabled:  true,
			wantReason:   AssistantAIReasonModelConfigIncomplete,
			wantModel:    "doc-model",
			wantProvider: AssistantDocumentGenerationProvider,
		},
		{
			name: "enabled missing api key",
			config: AssistantModelConfig{
				Enabled: true, BaseURL: "https://llm.example/v1", Model: "doc-model",
			},
			provider:     AssistantDocumentGenerationProvider,
			wantEnabled:  true,
			wantReason:   AssistantAIReasonModelConfigIncomplete,
			wantModel:    "doc-model",
			wantProvider: AssistantDocumentGenerationProvider,
		},
		{
			name: "enabled missing model",
			config: AssistantModelConfig{
				Enabled: true, BaseURL: "https://llm.example/v1", APIKey: "secret-key",
			},
			provider:     AssistantDocumentGenerationProvider,
			wantEnabled:  true,
			wantReason:   AssistantAIReasonModelConfigIncomplete,
			wantProvider: AssistantDocumentGenerationProvider,
		},
		{
			name: "enabled with only model name",
			config: AssistantModelConfig{
				Enabled: true, Model: "quality-model",
			},
			provider:     AssistantQualityAIProvider,
			wantEnabled:  true,
			wantReason:   AssistantAIReasonModelConfigIncomplete,
			wantModel:    "quality-model",
			wantProvider: AssistantQualityAIProvider,
		},
		{
			name: "slash only base url is incomplete",
			config: AssistantModelConfig{
				Enabled: true, BaseURL: "/",
				APIKey: "secret-key", Model: "doc-model",
			},
			provider:     AssistantDocumentGenerationProvider,
			wantEnabled:  true,
			wantReason:   AssistantAIReasonModelConfigIncomplete,
			wantModel:    "doc-model",
			wantProvider: AssistantDocumentGenerationProvider,
		},
		{
			name: "multiple slashes base url is incomplete",
			config: AssistantModelConfig{
				Enabled: true, BaseURL: "///",
				APIKey: "secret-key", Model: "doc-model",
			},
			provider:     AssistantDocumentGenerationProvider,
			wantEnabled:  true,
			wantReason:   AssistantAIReasonModelConfigIncomplete,
			wantModel:    "doc-model",
			wantProvider: AssistantDocumentGenerationProvider,
		},
		{
			name: "ready with complete configuration",
			config: AssistantModelConfig{
				Enabled: true, BaseURL: " https://llm.example/v1/ ",
				APIKey: " secret-key ", Model: " doc-model ",
			},
			provider:     AssistantDocumentGenerationProvider,
			wantEnabled:  true,
			wantReady:    true,
			wantReason:   AssistantAIReasonReady,
			wantModel:    "doc-model",
			wantProvider: AssistantDocumentGenerationProvider,
		},
		{
			name: "ready with trailing slashes base url",
			config: AssistantModelConfig{
				Enabled: true, BaseURL: "https://llm.example/v1///",
				APIKey: "secret-key", Model: "doc-model",
			},
			provider:     AssistantDocumentGenerationProvider,
			wantEnabled:  true,
			wantReady:    true,
			wantReason:   AssistantAIReasonReady,
			wantModel:    "doc-model",
			wantProvider: AssistantDocumentGenerationProvider,
		},
		{
			name: "whitespace configuration is incomplete",
			config: AssistantModelConfig{
				Enabled: true, BaseURL: " ", APIKey: " ", Model: " ",
			},
			provider:     AssistantDocumentGenerationProvider,
			wantEnabled:  true,
			wantReason:   AssistantAIReasonModelConfigIncomplete,
			wantProvider: AssistantDocumentGenerationProvider,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := assistantModelStatus(test.config, test.provider)
			if got.Enabled != test.wantEnabled || got.Ready != test.wantReady ||
				got.Reason != test.wantReason || got.Model != test.wantModel ||
				got.Provider != test.wantProvider {
				t.Fatalf("status = %+v, want enabled=%v ready=%v reason=%q model=%q provider=%q",
					got, test.wantEnabled, test.wantReady, test.wantReason,
					test.wantModel, test.wantProvider)
			}
		})
	}
}

func TestGetAssistantAiStatusReturnsBothModelStatusesWithoutSecrets(t *testing.T) {
	service := NewService(Dependencies{AssistantAI: AssistantAIConfig{
		DocumentGeneration: AssistantModelConfig{
			Enabled: true, BaseURL: "https://doc.internal/v1",
			APIKey: "doc-secret-key", Model: "doc-model",
		},
		QualityAI: AssistantModelConfig{
			Enabled: false, BaseURL: "https://qc.internal/v1",
			APIKey: "qc-secret-key", Model: "qc-model",
		},
	}})
	resp, err := service.GetAssistantAiStatus(t.Context(), &mra.GetAssistantAiStatusReq{
		DoctorId: "DOC_1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Base == nil || resp.Base.Code != 0 {
		t.Fatalf("base = %+v", resp.Base)
	}
	doc := resp.DocumentGeneration
	if doc == nil || !doc.Enabled || !doc.Ready || doc.Reason != "READY" ||
		doc.Provider != "openai-compatible" || doc.Model != "doc-model" {
		t.Fatalf("document_generation = %+v", doc)
	}
	qc := resp.QualityAi
	if qc == nil || qc.Enabled || qc.Ready || qc.Reason != "MODEL_ENABLED_FALSE" ||
		qc.Provider != "openai-compatible-qc" || qc.Model != "" {
		t.Fatalf("quality_ai = %+v", qc)
	}
	raw, err := json.Marshal(resp)
	if err != nil {
		t.Fatal(err)
	}
	body := string(raw)
	for _, secret := range []string{
		"doc-secret-key", "qc-secret-key", "doc.internal", "qc.internal",
	} {
		if strings.Contains(body, secret) {
			t.Fatalf("status response leaked %q: %s", secret, body)
		}
	}
	for _, key := range []string{`"document_generation"`, `"quality_ai"`, `"reason"`} {
		if !strings.Contains(body, key) {
			t.Fatalf("status response missing %s: %s", key, body)
		}
	}
	if _, err := service.GetAssistantAiStatus(
		t.Context(), &mra.GetAssistantAiStatusReq{},
	); err == nil {
		t.Fatal("empty doctor id must be rejected")
	}
}
