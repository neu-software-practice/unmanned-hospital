package biz

import (
	"context"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordassistant/engine"
)

const (
	AssistantAIReasonReady                 = "READY"
	AssistantAIReasonModelEnabledFalse     = "MODEL_ENABLED_FALSE"
	AssistantAIReasonModelConfigIncomplete = "MODEL_CONFIG_INCOMPLETE"

	AssistantDocumentGenerationProvider = "openai-compatible"
	AssistantQualityAIProvider          = "openai-compatible-qc"
)

// AssistantModelConfig mirrors the process model configuration without exposing
// secret values through the status API.
type AssistantModelConfig struct {
	Enabled bool
	BaseURL string
	APIKey  string
	Model   string
}

type AssistantAIConfig struct {
	DocumentGeneration AssistantModelConfig
	QualityAI          AssistantModelConfig
}

func (s *Service) GetAssistantAiStatus(
	_ context.Context, req *mra.GetAssistantAiStatusReq,
) (*mra.GetAssistantAiStatusResp, error) {
	if req == nil || !validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam
	}
	return &mra.GetAssistantAiStatusResp{
		Base:               errno.OkBaseResp(),
		DocumentGeneration: assistantModelStatus(s.assistantAI.DocumentGeneration, AssistantDocumentGenerationProvider),
		QualityAi:          assistantModelStatus(s.assistantAI.QualityAI, AssistantQualityAIProvider),
	}, nil
}

func assistantModelStatus(
	config AssistantModelConfig, provider string,
) *mra.AssistantAiModelStatusDTO {
	normalized := engine.NormalizeModelConfig(engine.ModelConfig{
		Enabled: config.Enabled,
		BaseURL: config.BaseURL,
		APIKey:  config.APIKey,
		Model:   config.Model,
	})
	ready := normalized.Enabled && normalized.BaseURL != "" &&
		normalized.APIKey != "" && normalized.Model != ""
	reason := AssistantAIReasonModelConfigIncomplete
	switch {
	case !normalized.Enabled:
		reason = AssistantAIReasonModelEnabledFalse
	case ready:
		reason = AssistantAIReasonReady
	}
	visibleModel := ""
	if normalized.Enabled && normalized.Model != "" {
		visibleModel = normalized.Model
	}
	return &mra.AssistantAiModelStatusDTO{
		Enabled:  normalized.Enabled,
		Ready:    ready,
		Reason:   reason,
		Provider: provider,
		Model:    visibleModel,
	}
}
