// Package openaicompat implements the non-streaming, single-tool subset used by consult.
package openaicompat

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type Client struct {
	BaseURL, Key, Model string
	HTTP                *http.Client
}

type Call struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

func (c Client) Invoke(ctx context.Context, system string, content, tools []any) (Call, error) {
	if c.BaseURL == "" || c.Key == "" || c.Model == "" {
		return Call{}, errno.ErrInternal.WithMsg("LLM 未配置")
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
		client = &http.Client{Timeout: 12 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return Call{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == 429 {
		return Call{}, errno.ErrRateLimited
	}
	if resp.StatusCode != 200 {
		return Call{}, fmt.Errorf("LLM HTTP %d", resp.StatusCode)
	}
	var result struct {
		Choices []struct {
			Message struct {
				Calls []struct{ Function Call } `json:"tool_calls"`
			}
		}
	}
	if err = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&result); err != nil {
		return Call{}, err
	}
	if len(result.Choices) != 1 || len(result.Choices[0].Message.Calls) != 1 {
		return Call{}, fmt.Errorf("expected one tool call")
	}
	call := result.Choices[0].Message.Calls[0].Function
	if !json.Valid([]byte(call.Arguments)) || !strings.HasPrefix(strings.TrimSpace(call.Arguments), "{") {
		return Call{}, fmt.Errorf("invalid tool arguments")
	}
	return call, nil
}
