// Command llm-smoke sends a single tool-use probe against an OpenAI-compatible
// endpoint to verify tool_choice=required and parallel_tool_calls=false support.
//
// Examples:
//
//	go run ./cmd/llm-smoke
//	go run ./cmd/llm-smoke -provider deepseek -model deepseek-chat
//	go run ./cmd/llm-smoke -base-url https://proxy.example/v1 -model gpt-4o-mini
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/neu-software-practice/unmanned-hospital/internal/envfile"
	"github.com/neu-software-practice/unmanned-hospital/service/consult/openaicompat"
)

type providerSpec struct {
	envKey       string
	baseURL      string
	defaultModel string
}

var providers = map[string]providerSpec{
	"default":  {envKey: "LLM_API_KEY", baseURL: "", defaultModel: ""},
	"openai":   {envKey: "OPENAI_API_KEY", baseURL: openaicompat.OpenAIBaseURL, defaultModel: "gpt-4o-mini"},
	"deepseek": {envKey: "DEEPSEEK_API_KEY", baseURL: openaicompat.DeepSeekBaseURL, defaultModel: "deepseek-chat"},
	"qwen":     {envKey: "DASHSCOPE_API_KEY", baseURL: openaicompat.QwenBaseURL, defaultModel: "qwen-plus"},
}

func main() {
	_ = envfile.Load("")

	provider := flag.String("provider", "default", "provider: default (LLM_*) | openai | deepseek | qwen")
	baseURL := flag.String("base-url", envfile.Default("LLM_BASE_URL", ""), "override OpenAI-compatible base URL")
	model := flag.String("model", envfile.Default("LLM_MODEL", ""), "override model name")
	prompt := flag.String("prompt", "用一句话解释什么是布洛芬。", "probe user prompt")
	flag.Parse()

	spec, ok := providers[*provider]
	if !ok {
		fmt.Fprintf(os.Stderr, "unknown provider %q (choose default|openai|deepseek|qwen)\n", *provider)
		os.Exit(2)
	}
	key := os.Getenv(spec.envKey)
	if key == "" {
		key = os.Getenv("LLM_API_KEY")
	}
	if key == "" {
		fmt.Fprintf(os.Stderr, "missing API key (%s or LLM_API_KEY)\n", spec.envKey)
		os.Exit(1)
	}
	effectiveBase := *baseURL
	if effectiveBase == "" {
		effectiveBase = spec.baseURL
	}
	effectiveModel := *model
	if effectiveModel == "" {
		effectiveModel = spec.defaultModel
	}
	if effectiveBase == "" || effectiveModel == "" {
		fmt.Fprintln(os.Stderr, "base-url and model are required (set LLM_BASE_URL / LLM_MODEL or pass flags)")
		os.Exit(2)
	}

	client := openaicompat.New(effectiveBase, key, effectiveModel)
	tools := []any{map[string]any{
		"type": "function",
		"function": map[string]any{
			"name":        "answer",
			"description": "返回结构化简短回答",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"answer": map[string]any{"type": "string", "description": "一句话中文解答"},
				},
				"required":             []string{"answer"},
				"additionalProperties": false,
			},
		},
	}}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	start := time.Now()
	call, err := client.Invoke(ctx, "你是简洁的助手，请调用 answer 工具返回结果。", []any{map[string]any{"type": "text", "text": *prompt}}, tools)
	if err != nil {
		fmt.Fprintf(os.Stderr, "llm-smoke failed (%s): %v\n", time.Since(start).Round(time.Millisecond), err)
		os.Exit(1)
	}
	fmt.Printf("ok provider=%s model=%s latency=%s tokens=%d tool=%s args=%s\n",
		*provider, effectiveModel, time.Since(start).Round(time.Millisecond), call.Usage.TotalTokens, call.Name, call.Arguments)
}
