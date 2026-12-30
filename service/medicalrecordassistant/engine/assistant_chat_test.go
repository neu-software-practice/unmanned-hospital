package engine

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestAssistantChatSendsToolsAndParsesContent(t *testing.T) {
	var captured map[string]any
	var authorization string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/chat/completions" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		authorization = r.Header.Get("Authorization")
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(raw, &captured); err != nil {
			t.Fatalf("decode request: %v %s", err, raw)
		}
		_, _ = w.Write([]byte(`{
			"choices": [{
				"finish_reason": "stop",
				"message": {"role": "assistant", "content": "患者目前生命体征平稳。"}
			}],
			"usage": {"prompt_tokens": 10, "completion_tokens": 5, "total_tokens": 15}
		}`))
	}))
	defer server.Close()

	client := NewModelClient(ModelConfig{
		Enabled: true, BaseURL: server.URL + "/", APIKey: "test-key",
		Model: "chat-model", Provider: "openai-compatible", Timeout: 2 * time.Second,
	})
	response, err := client.Chat(t.Context(), ChatRequest{
		System: "系统提示词",
		Messages: []ChatMessage{
			{Role: "user", Content: "之前的问题"},
			{Role: "assistant", Content: "之前的回答"},
			{Role: "user", Content: "现在的问题"},
		},
		Tools: []ChatTool{
			{
				Name:        "summarize_inpatient_records",
				Description: "汇总住院资料",
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"goal": map[string]any{"type": "string"},
					},
				},
			},
			{
				Name:        "archive_inpatient_record",
				Description: "检查并办理归档",
			},
		},
		Temperature: 0.2,
		MaxTokens:   1200,
	})
	if err != nil {
		t.Fatal(err)
	}
	if authorization != "Bearer test-key" {
		t.Fatalf("authorization = %q", authorization)
	}
	if captured["model"] != "chat-model" || captured["temperature"] != 0.2 ||
		captured["max_tokens"] != float64(1200) || captured["tool_choice"] != "auto" {
		t.Fatalf("request payload = %+v", captured)
	}
	tools, ok := captured["tools"].([]any)
	if !ok || len(tools) != 2 {
		t.Fatalf("tools = %+v", captured["tools"])
	}
	first, _ := tools[0].(map[string]any)
	function, _ := first["function"].(map[string]any)
	if first["type"] != "function" ||
		function["name"] != "summarize_inpatient_records" {
		t.Fatalf("first tool = %+v", first)
	}
	second, _ := tools[1].(map[string]any)
	secondFunction, _ := second["function"].(map[string]any)
	secondParameters, _ := secondFunction["parameters"].(map[string]any)
	if secondParameters["type"] != "object" {
		t.Fatalf("default parameters = %+v", secondFunction)
	}
	messages, ok := captured["messages"].([]any)
	if !ok || len(messages) != 4 {
		t.Fatalf("messages = %+v", captured["messages"])
	}
	firstMessage, _ := messages[0].(map[string]any)
	if firstMessage["role"] != "system" || firstMessage["content"] != "系统提示词" {
		t.Fatalf("system message = %+v", firstMessage)
	}
	if response.Content != "患者目前生命体征平稳。" ||
		response.Model != "chat-model" ||
		response.Provider != "openai-compatible" ||
		response.PromptVersion != AssistantChatPromptVersion ||
		response.Usage.TotalTokens != 15 || len(response.ToolCalls) != 0 {
		t.Fatalf("response = %+v", response)
	}
}

func TestAssistantChatParsesAndFiltersToolCalls(t *testing.T) {
	var body string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(body))
	}))
	defer server.Close()
	client := NewModelClient(ModelConfig{
		Enabled: true, BaseURL: server.URL, APIKey: "key", Model: "chat-model",
		Timeout: 2 * time.Second,
	})
	request := ChatRequest{
		System:   "system",
		Messages: []ChatMessage{{Role: "user", Content: "帮我汇总并归档"}},
		Tools: []ChatTool{
			{Name: "summarize_inpatient_records", Description: "汇总"},
			{Name: "check_document_quality", Description: "检查"},
		},
	}
	tests := []struct {
		name      string
		body      string
		wantErr   error
		wantText  string
		wantCalls int
		wantNames []string
		wantArgs  []string
	}{
		{
			name: "multiple valid tool calls",
			body: `{"choices":[{"message":{"content":"","tool_calls":[
				{"id":"call_1","type":"function","function":{"name":"summarize_inpatient_records","arguments":"{\"goal\":\"汇总用药\"}"}},
				{"id":"call_2","type":"function","function":{"name":"check_document_quality","arguments":"{\"document_id\":\"DOC_1\"}"}}
			]}}]}`,
			wantCalls: 2,
			wantNames: []string{"summarize_inpatient_records", "check_document_quality"},
			wantArgs:  []string{`{"goal":"汇总用药"}`, `{"document_id":"DOC_1"}`},
		},
		{
			name: "unknown invalid and oversized calls are dropped",
			body: `{"choices":[{"message":{"content":"保留的说明","tool_calls":[
				{"id":"call_1","type":"function","function":{"name":"summarize_inpatient_records","arguments":"{\"goal\":\"ok\"}"}},
				{"id":"call_2","type":"function","function":{"name":"unknown_tool","arguments":"{}"}},
				{"id":"call_3","type":"function","function":{"name":"check_document_quality","arguments":"{bad json"}},
				{"id":"call_4","type":"function","function":{"name":"check_document_quality","arguments":"[]"}},
				{"id":"call_5","type":"function","function":{"name":"check_document_quality","arguments":"{\"document_id\":\"` + strings.Repeat("a", 9000) + `\"}"}},
				{"id":"call_6","type":"other","function":{"name":"check_document_quality","arguments":"{}"}}
			]}}]}`,
			wantCalls: 1,
			wantNames: []string{"summarize_inpatient_records"},
			wantArgs:  []string{`{"goal":"ok"}`},
		},
		{
			name: "empty and null arguments normalize to empty object",
			body: `{"choices":[{"message":{"content":null,"tool_calls":[
				{"id":"call_1","type":"function","function":{"name":"summarize_inpatient_records","arguments":""}},
				{"id":"call_2","type":"function","function":{"name":"check_document_quality","arguments":null}}
			]}}]}`,
			wantCalls: 2,
			wantNames: []string{"summarize_inpatient_records", "check_document_quality"},
			wantArgs:  []string{"{}", "{}"},
		},
		{
			name: "only unknown tool with content keeps content",
			body: `{"choices":[{"message":{"content":"我无法直接执行该操作","tool_calls":[
				{"id":"call_1","type":"function","function":{"name":"unknown_tool","arguments":"{}"}}
			]}}]}`,
			wantCalls: 0,
			wantText:  "我无法直接执行该操作",
		},
		{
			name: "only malformed tool without content returns empty response",
			body: `{"choices":[{"message":{"content":"","tool_calls":[
				{"id":"call_1","type":"function","function":{"name":"summarize_inpatient_records","arguments":"{bad"}}
			]}}]}`,
			wantCalls: 0,
			wantText:  "",
		},
		{
			name:    "malformed response body",
			body:    `{"choices":`,
			wantErr: ErrInvalidModelOutput,
		},
		{
			name:    "missing choices",
			body:    `{"choices":[]}`,
			wantErr: ErrInvalidModelOutput,
		},
		{
			name:    "empty content and no tool calls",
			body:    `{"choices":[{"message":{"content":"  "}}]}`,
			wantErr: ErrInvalidModelOutput,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			body = test.body
			response, err := client.Chat(t.Context(), request)
			if test.wantErr != nil {
				if !errors.Is(err, test.wantErr) {
					t.Fatalf("error = %v, want %v", err, test.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(response.ToolCalls) != test.wantCalls {
				t.Fatalf("tool calls = %+v, want %d", response.ToolCalls, test.wantCalls)
			}
			for index, call := range response.ToolCalls {
				if call.Name != test.wantNames[index] ||
					call.Arguments != test.wantArgs[index] {
					t.Fatalf("tool call[%d] = %+v", index, call)
				}
			}
			if test.wantText != "" && response.Content != test.wantText {
				t.Fatalf("content = %q, want %q", response.Content, test.wantText)
			}
		})
	}
}

func TestAssistantChatCapsValidToolCalls(t *testing.T) {
	calls := make([]string, 0, 10)
	for i := 0; i < 10; i++ {
		calls = append(calls, `{"id":"call","type":"function","function":{"name":"summarize_inpatient_records","arguments":"{}"}}`)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"","tool_calls":[` +
			strings.Join(calls, ",") + `]}}]}`))
	}))
	defer server.Close()
	client := NewModelClient(ModelConfig{
		Enabled: true, BaseURL: server.URL, APIKey: "key", Model: "chat-model",
		Timeout: 2 * time.Second,
	})
	response, err := client.Chat(t.Context(), ChatRequest{
		System:   "system",
		Messages: []ChatMessage{{Role: "user", Content: "hi"}},
		Tools:    []ChatTool{{Name: "summarize_inpatient_records"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(response.ToolCalls) != assistantChatMaxToolCalls {
		t.Fatalf("tool calls = %d, want %d", len(response.ToolCalls), assistantChatMaxToolCalls)
	}
}

func TestAssistantChatErrorClassification(t *testing.T) {
	t.Run("disabled without calling endpoint", func(t *testing.T) {
		called := false
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			called = true
			_, _ = w.Write([]byte(`{}`))
		}))
		defer server.Close()
		for _, config := range []ModelConfig{
			{Enabled: false, BaseURL: server.URL, APIKey: "key", Model: "model"},
			{Enabled: true, BaseURL: "", APIKey: "key", Model: "model"},
			{Enabled: true, BaseURL: server.URL, APIKey: "", Model: "model"},
			{Enabled: true, BaseURL: server.URL, APIKey: "key", Model: ""},
		} {
			client := NewModelClient(config)
			if _, err := client.Chat(t.Context(), ChatRequest{
				Messages: []ChatMessage{{Role: "user", Content: "hi"}},
			}); !errors.Is(err, ErrModelDisabled) {
				t.Fatalf("config %+v error = %v", config, err)
			}
		}
		if called {
			t.Fatal("disabled client called the model endpoint")
		}
	})

	t.Run("rate limited", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusTooManyRequests)
		}))
		defer server.Close()
		client := NewModelClient(ModelConfig{
			Enabled: true, BaseURL: server.URL, APIKey: "key", Model: "model",
			Timeout: 2 * time.Second,
		})
		if _, err := client.Chat(t.Context(), ChatRequest{
			Messages: []ChatMessage{{Role: "user", Content: "hi"}},
		}); !errors.Is(err, ErrModelRateLimited) {
			t.Fatalf("error = %v, want rate limited", err)
		}
	})

	t.Run("non successful status", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
		}))
		defer server.Close()
		client := NewModelClient(ModelConfig{
			Enabled: true, BaseURL: server.URL, APIKey: "key", Model: "model",
			Timeout: 2 * time.Second,
		})
		if _, err := client.Chat(t.Context(), ChatRequest{
			Messages: []ChatMessage{{Role: "user", Content: "hi"}},
		}); err == nil || !strings.Contains(err.Error(), "HTTP 500") {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("timeout", func(t *testing.T) {
		release := make(chan struct{})
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			select {
			case <-release:
			case <-time.After(200 * time.Millisecond):
			}
			w.WriteHeader(http.StatusOK)
		}))
		defer server.Close()
		defer close(release)
		client := NewModelClient(ModelConfig{
			Enabled: true, BaseURL: server.URL, APIKey: "key", Model: "model",
			Timeout: 20 * time.Millisecond,
		})
		_, err := client.Chat(t.Context(), ChatRequest{
			Messages: []ChatMessage{{Role: "user", Content: "hi"}},
		})
		if err == nil {
			t.Fatal("expected timeout error")
		}
		var netErr net.Error
		if !errors.Is(err, context.DeadlineExceeded) &&
			!(errors.As(err, &netErr) && netErr.Timeout()) {
			t.Fatalf("error = %v, want timeout", err)
		}
	})
}
