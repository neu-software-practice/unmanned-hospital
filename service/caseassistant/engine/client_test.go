package engine

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestModelClientSendsStructuredPromptAndParsesUsage(t *testing.T) {
	var got map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/chat/completions" ||
			r.Header.Get("Authorization") != "Bearer sk-doc-test" {
			t.Errorf("unexpected model request: %s %s auth=%q", r.Method, r.URL.Path, r.Header.Get("Authorization"))
		}
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Errorf("decode model request: %v", err)
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"sections\":{}}"}}],"usage":{"prompt_tokens":20,"completion_tokens":5,"total_tokens":25}}`))
	}))
	defer server.Close()

	client := NewModelClient(ModelConfig{
		Enabled:  true,
		BaseURL:  server.URL + "/v1",
		APIKey:   "sk-doc-test",
		Model:    "doc-model",
		Provider: "test-provider",
		Timeout:  2 * time.Second,
	})
	client.HTTP = server.Client()
	resp, err := client.Generate(t.Context(), Prompt{
		System: "system-only",
		User:   `{"evidence":[]}`,
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Content != `{"sections":{}}` || resp.Usage.TotalTokens != 25 || resp.Model != "doc-model" {
		t.Fatalf("model response = %+v", resp)
	}
	messages, ok := got["messages"].([]any)
	if !ok || len(messages) != 2 {
		t.Fatalf("messages = %#v", got["messages"])
	}
	first := messages[0].(map[string]any)
	second := messages[1].(map[string]any)
	if first["role"] != "system" || first["content"] != "system-only" ||
		second["role"] != "user" || second["content"] != `{"evidence":[]}` {
		t.Fatalf("messages not isolated as system/user: %#v", messages)
	}
	if got["model"] != "doc-model" || got["temperature"] != 0.1 ||
		got["max_tokens"] != float64(3000) {
		t.Fatalf("model options = %#v", got)
	}
	format := got["response_format"].(map[string]any)
	if format["type"] != "json_object" {
		t.Fatalf("response_format = %#v", format)
	}
}

func TestModelClientFailsClosedWhenDisabledOrUnreachable(t *testing.T) {
	if _, err := NewModelClient(ModelConfig{}).Generate(t.Context(), Prompt{}); !errors.Is(err, ErrModelDisabled) {
		t.Fatalf("disabled error = %v", err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "rate limited", http.StatusTooManyRequests)
	}))
	defer server.Close()
	client := NewModelClient(ModelConfig{
		Enabled: true, BaseURL: server.URL, APIKey: "k", Model: "m", Timeout: time.Second,
	})
	client.HTTP = server.Client()
	if _, err := client.Generate(t.Context(), Prompt{}); !errors.Is(err, ErrModelRateLimited) {
		t.Fatalf("429 error = %v", err)
	}
}

func TestModelClientGenerateDraftRejectsUnknownCitation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"sections\":{\"chief_complaint\":\"胸闷[EV:FAKE]\",\"present_illness\":\"资料不足\",\"physical_exam\":\"资料不足\",\"plan\":\"资料不足\"},\"missing_information\":[],\"safety_flags\":[]}"}}],"usage":{}}`))
	}))
	defer server.Close()
	client := NewModelClient(ModelConfig{
		Enabled: true, BaseURL: server.URL, APIKey: "k", Model: "m", Timeout: time.Second,
	})
	client.HTTP = server.Client()
	_, err := client.GenerateDraft(t.Context(), promptFixture())
	if err == nil || !strings.Contains(err.Error(), "unknown evidence") {
		t.Fatalf("unknown citation error = %v", err)
	}
}
