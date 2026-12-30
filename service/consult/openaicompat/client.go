// Package openaicompat implements the non-streaming, single-tool subset used by consult.
package openaicompat

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	DeepSeekBaseURL = "https://api.deepseek.com/v1"
	QwenBaseURL     = "https://dashscope.aliyuncs.com/compatible-mode/v1"
	OpenAIBaseURL   = "https://api.openai.com/v1"
	defaultTimeout  = 30 * time.Second
)

var (
	ErrNotConfigured     = errors.New("LLM not configured")
	ErrRateLimited       = errors.New("LLM rate limited")
	ErrUnavailable       = errors.New("LLM service unavailable")
	ErrInvalidToolOutput = errors.New("invalid LLM tool output")
)

// Shared default HTTP client preserves TCP/TLS connection pooling when callers
// do not inject a custom *http.Client.
var defaultHTTPClient = &http.Client{Timeout: defaultTimeout}

type Usage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

type Call struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
	Usage     Usage  `json:"-"`
}

// AuditRecord captures a single LLM invocation (success or failure) for offline debugging.
type AuditRecord struct {
	SessionID string    `json:"session_id"`
	Time      time.Time `json:"time"`
	Model     string    `json:"model"`
	ToolName  string    `json:"tool_name,omitempty"`
	Arguments string    `json:"arguments,omitempty"`
	Usage     Usage     `json:"usage"`
	LatencyMS int64     `json:"latency_ms"`
	Error     string    `json:"error,omitempty"`
}

// AuditSink persists AuditRecords (fail-open: write failures are logged, never fail requests).
type AuditSink interface {
	Write(rec AuditRecord) error
}

// FileAuditSink appends one JSONL AuditRecord per line into <dir>/<session_id>.jsonl.
type FileAuditSink struct {
	dir string
	mu  sync.Mutex
}

func NewFileAuditSink(dir string) *FileAuditSink { return &FileAuditSink{dir: dir} }

func (f *FileAuditSink) Write(rec AuditRecord) error {
	id := rec.SessionID
	if id == "" || strings.ContainsAny(id, "/\\.") {
		id = "unknown"
	}
	line, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(f.dir, 0o750); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	root, err := os.OpenRoot(f.dir)
	if err != nil {
		return err
	}
	defer root.Close()
	fh, err := root.OpenFile(id+".jsonl", os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o640)
	if err != nil {
		return err
	}
	_, werr := fh.Write(append(line, '\n'))
	cerr := fh.Close()
	if werr != nil {
		return werr
	}
	return cerr
}

type auditSessionKey struct{}

// WithAuditSession attaches a session ID to ctx for optional LLM audit logging.
func WithAuditSession(ctx context.Context, sessionID string) context.Context {
	return context.WithValue(ctx, auditSessionKey{}, sessionID)
}

func auditSession(ctx context.Context) string {
	if s, ok := ctx.Value(auditSessionKey{}).(string); ok {
		return s
	}
	return ""
}

type Client struct {
	BaseURL, Key, Model string
	HTTP                *http.Client
	Audit               AuditSink
}

// New constructs a Client backed by a dedicated reusable HTTP connection pool.
func New(baseURL, key, model string) Client {
	return Client{
		BaseURL: strings.TrimRight(baseURL, "/"),
		Key:     key,
		Model:   model,
		HTTP:    &http.Client{Timeout: defaultTimeout},
	}
}

func (c Client) Invoke(ctx context.Context, system string, content, tools []any) (Call, error) {
	start := time.Now()
	call, err := c.invokeOnce(ctx, system, content, tools)
	if c.Audit != nil {
		rec := AuditRecord{
			SessionID: auditSession(ctx),
			Time:      start.UTC(),
			Model:     c.Model,
			ToolName:  call.Name,
			Arguments: call.Arguments,
			Usage:     call.Usage,
			LatencyMS: time.Since(start).Milliseconds(),
		}
		if err != nil {
			rec.Error = err.Error()
		}
		if werr := c.Audit.Write(rec); werr != nil {
			log.Printf("openaicompat audit write failed: %v", werr)
		}
	}
	return call, err
}

func (c Client) invokeOnce(ctx context.Context, system string, content, tools []any) (Call, error) {
	if c.BaseURL == "" || c.Key == "" || c.Model == "" {
		return Call{}, ErrNotConfigured
	}
	data, err := json.Marshal(map[string]any{
		"model": c.Model,
		"messages": []any{
			map[string]any{"role": "system", "content": system},
			map[string]any{"role": "user", "content": content},
		},
		"tools":               tools,
		"tool_choice":         "required",
		"parallel_tool_calls": false,
	})
	if err != nil {
		return Call{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(c.BaseURL, "/")+"/chat/completions", bytes.NewReader(data))
	if err != nil {
		return Call{}, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Key)
	req.Header.Set("Content-Type", "application/json")
	client := c.HTTP
	if client == nil {
		client = defaultHTTPClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return Call{}, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusRequestTimeout, http.StatusGatewayTimeout:
		return Call{}, context.DeadlineExceeded
	case http.StatusNotFound, http.StatusServiceUnavailable:
		return Call{}, ErrUnavailable
	case http.StatusTooManyRequests:
		return Call{}, ErrRateLimited
	}
	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return Call{}, err
	}
	if resp.StatusCode != http.StatusOK {
		return Call{}, fmt.Errorf("LLM HTTP %d: %s", resp.StatusCode, snippet(respBody))
	}
	var result struct {
		Choices []struct {
			Message struct {
				Content string                    `json:"content"`
				Calls   []struct{ Function Call } `json:"tool_calls"`
			}
		}
		Usage Usage `json:"usage"`
	}
	if err = json.Unmarshal(respBody, &result); err != nil {
		return Call{}, err
	}
	if len(result.Choices) != 1 || len(result.Choices[0].Message.Calls) != 1 {
		return Call{}, fmt.Errorf("expected one tool call: %w", ErrInvalidToolOutput)
	}
	call := result.Choices[0].Message.Calls[0].Function
	call.Usage = result.Usage
	if !json.Valid([]byte(call.Arguments)) || !strings.HasPrefix(strings.TrimSpace(call.Arguments), "{") {
		return Call{}, fmt.Errorf("invalid tool arguments: %w", ErrInvalidToolOutput)
	}
	return call, nil
}

// snippet truncates upstream error bodies at a valid UTF-8 rune boundary.
func snippet(b []byte) string {
	const limit = 512
	if len(b) <= limit {
		return string(b)
	}
	end := limit
	for end > 0 && !utf8.RuneStart(b[end]) {
		end--
	}
	return string(b[:end]) + "…"
}
