package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

const (
	AssistantChatPromptVersion = "medicalrecordassistant.doctor_assistant.chat.zh-CN.v1"

	assistantChatDefaultTemperature   = 0.2
	assistantChatDefaultMaxTokens     = 1200
	assistantChatMaxToolCalls         = 8
	assistantChatMaxToolArgumentsSize = 8192
)

type ChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type ChatTool struct {
	Name        string
	Description string
	Parameters  map[string]any
}

type ChatToolCall struct {
	ID        string
	Name      string
	Arguments string
}

type ChatRequest struct {
	System      string
	Messages    []ChatMessage
	Tools       []ChatTool
	Temperature float64
	MaxTokens   int
}

type ChatResponse struct {
	Content       string
	ToolCalls     []ChatToolCall
	FinishReason  string
	Provider      string
	Model         string
	PromptVersion string
	Usage         ModelUsage
}

// Chat performs a non-streaming OpenAI-compatible chat completion with optional
// function/tool declarations. Tool calls with unknown names, malformed
// arguments, or oversized arguments are dropped instead of being executed.
func (c *ModelClient) Chat(ctx context.Context, request ChatRequest) (ChatResponse, error) {
	var zero ChatResponse
	if c == nil || !c.config.Enabled ||
		c.config.BaseURL == "" || c.config.APIKey == "" || c.config.Model == "" {
		return zero, ErrModelDisabled
	}
	temperature := request.Temperature
	if temperature <= 0 || temperature > 2 {
		temperature = assistantChatDefaultTemperature
	}
	maxTokens := request.MaxTokens
	if maxTokens <= 0 {
		maxTokens = assistantChatDefaultMaxTokens
	}
	messages := make([]map[string]string, 0, len(request.Messages)+1)
	if strings.TrimSpace(request.System) != "" {
		messages = append(messages, map[string]string{
			"role": "system", "content": request.System,
		})
	}
	for _, message := range request.Messages {
		role := strings.TrimSpace(message.Role)
		if role != "user" && role != "assistant" && role != "system" {
			continue
		}
		messages = append(messages, map[string]string{
			"role": role, "content": message.Content,
		})
	}
	payload := map[string]any{
		"model":       c.config.Model,
		"messages":    messages,
		"temperature": temperature,
		"max_tokens":  maxTokens,
	}
	allowedTools := make(map[string]struct{}, len(request.Tools))
	if len(request.Tools) > 0 {
		tools := make([]map[string]any, 0, len(request.Tools))
		for _, definition := range request.Tools {
			name := strings.TrimSpace(definition.Name)
			if name == "" {
				continue
			}
			allowedTools[name] = struct{}{}
			parameters := definition.Parameters
			if parameters == nil {
				parameters = map[string]any{"type": "object", "properties": map[string]any{}}
			}
			tools = append(tools, map[string]any{
				"type": "function",
				"function": map[string]any{
					"name":        name,
					"description": definition.Description,
					"parameters":  parameters,
				},
			})
		}
		payload["tools"] = tools
		payload["tool_choice"] = "auto"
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
		return zero, fmt.Errorf("assistant chat model request failed: %w", err)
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
		return zero, fmt.Errorf("assistant chat model HTTP %d", resp.StatusCode)
	}
	var decoded struct {
		Choices []struct {
			FinishReason string `json:"finish_reason"`
			Message      struct {
				Content   *string `json:"content"`
				ToolCalls []struct {
					ID       string `json:"id"`
					Type     string `json:"type"`
					Function struct {
						Name      string          `json:"name"`
						Arguments json.RawMessage `json:"arguments"`
					} `json:"function"`
				} `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
		Usage ModelUsage `json:"usage"`
	}
	if err := json.Unmarshal(body, &decoded); err != nil {
		return zero, fmt.Errorf("%w: %w", ErrInvalidModelOutput, err)
	}
	if len(decoded.Choices) == 0 {
		return zero, fmt.Errorf("%w: expected a choice", ErrInvalidModelOutput)
	}
	choice := decoded.Choices[0]
	content := ""
	if choice.Message.Content != nil {
		content = *choice.Message.Content
	}
	rawCalls := choice.Message.ToolCalls
	calls := make([]ChatToolCall, 0, min(len(rawCalls), assistantChatMaxToolCalls))
	for index, call := range rawCalls {
		if len(calls) >= assistantChatMaxToolCalls {
			break
		}
		if call.Type != "" && call.Type != "function" {
			continue
		}
		name := strings.TrimSpace(call.Function.Name)
		if name == "" {
			continue
		}
		if len(allowedTools) > 0 {
			if _, ok := allowedTools[name]; !ok {
				continue
			}
		} else {
			continue
		}
		arguments, ok := decodeChatToolArguments(call.Function.Arguments)
		if !ok || len(arguments) > assistantChatMaxToolArgumentsSize {
			continue
		}
		id := strings.TrimSpace(call.ID)
		if id == "" {
			id = fmt.Sprintf("tool-call-%d", index+1)
		}
		calls = append(calls, ChatToolCall{
			ID: id, Name: name, Arguments: arguments,
		})
	}
	if strings.TrimSpace(content) == "" && len(calls) == 0 && len(rawCalls) == 0 {
		return zero, fmt.Errorf("%w: expected content or tool calls", ErrInvalidModelOutput)
	}
	return ChatResponse{
		Content:       content,
		ToolCalls:     calls,
		FinishReason:  choice.FinishReason,
		Provider:      c.config.Provider,
		Model:         c.config.Model,
		PromptVersion: AssistantChatPromptVersion,
		Usage:         decoded.Usage,
	}, nil
}

func decodeChatToolArguments(raw json.RawMessage) (string, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return "{}", true
	}
	var text string
	if trimmed[0] == '"' {
		if err := json.Unmarshal(trimmed, &text); err != nil {
			return "", false
		}
		trimmed = []byte(strings.TrimSpace(text))
	} else if trimmed[0] != '{' {
		return "", false
	}
	if len(trimmed) == 0 {
		return "{}", true
	}
	var object map[string]any
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	decoder.UseNumber()
	if err := decoder.Decode(&object); err != nil || object == nil {
		return "", false
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return "", false
	}
	return string(trimmed), true
}
