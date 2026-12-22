package openaicompat

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestInvokeValidationAndHTTPStatus(t *testing.T) {
	ctx := t.Context()

	// Missing configuration fails fast without network I/O.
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

	c := Client{BaseURL: srv.URL + "/v1/", Key: "sk-test", Model: "gpt-test", HTTP: srv.Client()}

	// 429 maps to ErrRateLimited.
	status, body = http.StatusTooManyRequests, `{"error":"rate limited"}`
	if _, err := c.Invoke(ctx, "sys", []any{"hi"}, []any{"tool"}); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("expected ErrRateLimited on 429, got %v", err)
	}

	// Non-200 HTTP returns error with status code.
	status, body = http.StatusBadGateway, `bad gateway`
	if _, err := c.Invoke(ctx, "sys", []any{"hi"}, []any{"tool"}); err == nil || !strings.Contains(err.Error(), "502") {
		t.Fatalf("expected HTTP 502 error, got %v", err)
	}

	// Malformed / invalid tool call shapes are rejected.
	status = http.StatusOK
	for name, bad := range map[string]string{
		"invalid_json":      `{`,
		"empty_choices":     `{"choices":[]}`,
		"no_tool_calls":     `{"choices":[{"message":{"tool_calls":[]}}]}`,
		"two_tool_calls":    `{"choices":[{"message":{"tool_calls":[{"function":{"name":"a","arguments":"{}"}},{"function":{"name":"b","arguments":"{}"}}]}}]}`,
		"bad_args_json":     `{"choices":[{"message":{"tool_calls":[{"function":{"name":"a","arguments":"{bad"}}]}}]}`,
		"array_args_notobj": `{"choices":[{"message":{"tool_calls":[{"function":{"name":"a","arguments":"[1,2]"}}]}}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			body = bad
			if _, err := c.Invoke(ctx, "sys", []any{"hi"}, []any{"tool"}); err == nil {
				t.Fatalf("expected error for %s", name)
			}
		})
	}

	// Valid single tool call succeeds.
	body = `{"choices":[{"message":{"tool_calls":[{"function":{"name":"ask_patient","arguments":"{\"question\":\"发烧几天了？\"}"}}]}}]}`
	call, err := c.Invoke(ctx, "sys", []any{"hi"}, []any{"tool"})
	if err != nil || call.Name != "ask_patient" || !strings.Contains(call.Arguments, "发烧几天了") {
		t.Fatalf("unexpected call result: %+v err=%v", call, err)
	}
}
