package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

var (
	ErrModelDisabled      = errors.New("document model disabled")
	ErrModelRateLimited   = errors.New("document model rate limited")
	ErrInvalidModelOutput = errors.New("invalid document model output")
)

type ModelConfig struct {
	Enabled  bool
	BaseURL  string
	APIKey   string
	Model    string
	Provider string
	Timeout  time.Duration
}

type ModelUsage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

type ModelResponse struct {
	Content  string
	Provider string
	Model    string
	Usage    ModelUsage
}

type DraftResult struct {
	Draft         GeneratedDraft
	PromptVersion string
	Provider      string
	Model         string
	Usage         ModelUsage
	Evidence      []Evidence
}

type ModelClient struct {
	config ModelConfig
	HTTP   *http.Client
}

// NormalizeModelConfig applies the model client's configuration normalization
// so readiness checks use exactly the same values as NewModelClient.
func NormalizeModelConfig(config ModelConfig) ModelConfig {
	return ModelConfig{
		Enabled:  config.Enabled,
		BaseURL:  strings.TrimRight(strings.TrimSpace(config.BaseURL), "/"),
		APIKey:   strings.TrimSpace(config.APIKey),
		Model:    strings.TrimSpace(config.Model),
		Provider: strings.TrimSpace(config.Provider),
		Timeout:  config.Timeout,
	}
}

func NewModelClient(config ModelConfig) *ModelClient {
	normalized := NormalizeModelConfig(config)
	timeout := normalized.Timeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	normalized.Timeout = timeout
	return &ModelClient{
		config: normalized,
		HTTP:   &http.Client{Timeout: timeout},
	}
}

func (c *ModelClient) Generate(ctx context.Context, prompt Prompt) (ModelResponse, error) {
	var zero ModelResponse
	if c == nil || !c.config.Enabled ||
		c.config.BaseURL == "" || c.config.APIKey == "" || c.config.Model == "" {
		return zero, ErrModelDisabled
	}
	payload := map[string]any{
		"model": c.config.Model,
		"messages": []map[string]string{
			{"role": "system", "content": prompt.System},
			{"role": "user", "content": prompt.User},
		},
		"temperature":     0.1,
		"max_tokens":      3000,
		"response_format": map[string]string{"type": "json_object"},
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return zero, err
	}
	callCtx, cancel := context.WithTimeout(ctx, c.config.Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(
		callCtx,
		http.MethodPost,
		c.config.BaseURL+"/chat/completions",
		bytes.NewReader(raw),
	)
	if err != nil {
		return zero, err
	}
	req.Header.Set("Authorization", "Bearer "+c.config.APIKey)
	req.Header.Set("Content-Type", "application/json")
	client := c.HTTP
	if client == nil {
		client = &http.Client{Timeout: c.config.Timeout}
	}
	resp, err := client.Do(req)
	if err != nil {
		return zero, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests {
		return zero, ErrModelRateLimited
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return zero, err
	}
	if resp.StatusCode != http.StatusOK {
		return zero, fmt.Errorf("document model HTTP %d", resp.StatusCode)
	}
	var decoded struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Usage ModelUsage `json:"usage"`
	}
	if err := json.Unmarshal(body, &decoded); err != nil {
		return zero, fmt.Errorf("%w: %w", ErrInvalidModelOutput, err)
	}
	if len(decoded.Choices) != 1 || strings.TrimSpace(decoded.Choices[0].Message.Content) == "" {
		return zero, fmt.Errorf("%w: expected one non-empty choice", ErrInvalidModelOutput)
	}
	return ModelResponse{
		Content:  decoded.Choices[0].Message.Content,
		Provider: c.config.Provider,
		Model:    c.config.Model,
		Usage:    decoded.Usage,
	}, nil
}

func (c *ModelClient) GenerateDraft(ctx context.Context, input GenerationInput) (DraftResult, error) {
	var zero DraftResult
	prompt, err := BuildPrompt(input)
	if err != nil {
		return zero, err
	}
	response, err := c.Generate(ctx, prompt)
	if err != nil {
		return zero, err
	}
	draft, err := ValidateGeneratedDraft(response.Content, input.Template, prompt.Evidence)
	if err != nil {
		return zero, fmt.Errorf("%w: %w", ErrInvalidModelOutput, err)
	}
	return DraftResult{
		Draft:         draft,
		PromptVersion: prompt.Version,
		Provider:      response.Provider,
		Model:         response.Model,
		Usage:         response.Usage,
		Evidence:      prompt.Evidence,
	}, nil
}
