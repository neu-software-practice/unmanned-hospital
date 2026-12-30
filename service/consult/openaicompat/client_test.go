package openaicompat

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestInvokeValidationUsageSnippetAndAudit(t *testing.T) {
	ctx := WithAuditSession(t.Context(), "SES_AUDIT1")

	if _, err := (Client{BaseURL: "https://example.invalid", Model: "m"}).Invoke(ctx, "sys", nil, nil); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("expected ErrNotConfigured, got %v", err)
	}

	var status int
	var body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer sk-test" {
			t.Errorf("unexpected request: %s %s auth=%q", r.Method, r.URL.Path, r.Header.Get("Authorization"))
		}
		var payload map[string]any
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Errorf("invalid json request: %v", err)
		}
		if payload["tool_choice"] != "required" || payload["parallel_tool_calls"] != false {
			t.Errorf("unexpected tool options: %+v", payload)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	auditDir := t.TempDir()
	c := New(srv.URL+"/v1/", "sk-test", "gpt-test")
	c.HTTP = srv.Client()
	c.Audit = NewFileAuditSink(auditDir)

	for code, want := range map[int]error{
		http.StatusGatewayTimeout:     context.DeadlineExceeded,
		http.StatusRequestTimeout:     context.DeadlineExceeded,
		http.StatusNotFound:           ErrUnavailable,
		http.StatusServiceUnavailable: ErrUnavailable,
	} {
		status, body = code, "private upstream details"
		if _, err := c.Invoke(ctx, "sys", nil, nil); !errors.Is(err, want) || strings.Contains(err.Error(), body) {
			t.Fatalf("unexpected error on %d: %v", code, err)
		}
	}

	// 429 maps to ErrRateLimited.
	status, body = http.StatusTooManyRequests, `{"error":"rate limited"}`
	if _, err := c.Invoke(ctx, "sys", []any{"hi"}, []any{"tool"}); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("expected ErrRateLimited on 429, got %v", err)
	}

	// Non-200 HTTP includes UTF-8 safe truncated error snippet.
	status = http.StatusBadGateway
	body = strings.Repeat("上游模型网关错误", 100)
	_, err := c.Invoke(ctx, "sys", []any{"hi"}, []any{"tool"})
	if err == nil || !strings.Contains(err.Error(), "502") || !strings.Contains(err.Error(), "上游模型") || !utf8.ValidString(err.Error()) {
		t.Fatalf("expected UTF-8 safe HTTP 502 snippet, got %v", err)
	}

	// Invalid tool outputs wrap ErrInvalidToolOutput for self-correction.
	status = http.StatusOK
	for name, bad := range map[string]string{
		"empty_choices":     `{"choices":[]}`,
		"no_tool_calls":     `{"choices":[{"message":{"tool_calls":[]}}]}`,
		"two_tool_calls":    `{"choices":[{"message":{"tool_calls":[{"function":{"name":"a","arguments":"{}"}},{"function":{"name":"b","arguments":"{}"}}]}}]}`,
		"bad_args_json":     `{"choices":[{"message":{"tool_calls":[{"function":{"name":"a","arguments":"{bad"}}]}}]}`,
		"array_args_notobj": `{"choices":[{"message":{"tool_calls":[{"function":{"name":"a","arguments":"[1,2]"}}]}}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			body = bad
			if _, err := c.Invoke(ctx, "sys", []any{"hi"}, []any{"tool"}); !errors.Is(err, ErrInvalidToolOutput) {
				t.Fatalf("expected ErrInvalidToolOutput for %s, got %v", name, err)
			}
		})
	}

	// Malformed JSON response returns parse error.
	body = `{`
	if _, err := c.Invoke(ctx, "sys", []any{"hi"}, []any{"tool"}); err == nil {
		t.Fatal("expected error for malformed JSON")
	}

	// Valid single tool call parses usage and writes JSONL audit file.
	body = `{"choices":[{"message":{"tool_calls":[{"function":{"name":"ask_patient","arguments":"{\"question\":\"发烧几天了？\"}"}}]}}],"usage":{"prompt_tokens":120,"completion_tokens":25,"total_tokens":145}}`
	call, err := c.Invoke(ctx, "sys", []any{"hi"}, []any{"tool"})
	if err != nil || call.Name != "ask_patient" || call.Usage.PromptTokens != 120 || call.Usage.TotalTokens != 145 {
		t.Fatalf("unexpected call result: %+v err=%v", call, err)
	}
	rawAudit, err := os.ReadFile(filepath.Join(auditDir, "SES_AUDIT1.jsonl"))
	if err != nil || !strings.Contains(string(rawAudit), `"prompt_tokens":120`) || !strings.Contains(string(rawAudit), `"ask_patient"`) {
		t.Fatalf("audit file missing expected record: err=%v body=%s", err, string(rawAudit))
	}
}
