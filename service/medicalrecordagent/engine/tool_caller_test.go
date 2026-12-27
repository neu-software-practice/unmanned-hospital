package engine

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordagent/biz"
)

func TestModelToolCallerReturnsOnlyDeclaredToolsInRequestOrder(t *testing.T) {
	var requestBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&requestBody); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"usage": map[string]any{
				"prompt_tokens": 120, "completion_tokens": 45, "total_tokens": 165,
			},
			"choices": []map[string]any{{
				"message": map[string]any{
					"content": "",
					"tool_calls": []map[string]any{
						{
							"id": "call_generate", "type": "function",
							"function": map[string]any{
								"name":      "generate_treatment_record",
								"arguments": `{"doc_type":"DAILY_PROGRESS_NOTE","narrative":"今日病情平稳"}`,
							},
						},
						{
							"id": "call_archive", "type": "function",
							"function": map[string]any{
								"name":      "archive_inpatient_record",
								"arguments": `{"reason":"诊疗流程完成"}`,
							},
						},
					},
				},
			}},
		})
	}))
	defer server.Close()

	caller, err := NewModelToolCaller(ModelConfig{
		Enabled: true, BaseURL: server.URL + "/v1", APIKey: "model-test-key",
		Model: "record-model", Timeout: time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	result, err := caller.SelectTools(t.Context(), biz.ToolCallRequest{
		TaskID: "TASK-1", Goal: "生成今日病程并完成归档",
		DataJSON: `{"prescriptions":[{"drug_name":"阿莫西林"}]}`,
		Evidence: []biz.EvidenceRef{{
			Type: "inpatient_record", ID: "MED-1", Version: 2,
		}},
		Tools: []biz.ToolDefinition{
			{Name: "generate_treatment_record", Description: "生成未确认诊疗记录"},
			{Name: "archive_inpatient_record", Description: "满足门禁时归档"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Calls) != 2 ||
		result.Calls[0].Name != "generate_treatment_record" ||
		result.Calls[1].Name != "archive_inpatient_record" ||
		result.TotalTokens != 165 {
		t.Fatalf("tool calling result=%+v", result)
	}
	if result.Calls[0].Arguments["doc_type"] != "DAILY_PROGRESS_NOTE" ||
		result.Calls[1].Arguments["reason"] != "诊疗流程完成" {
		t.Fatalf("tool arguments=%+v", result.Calls)
	}
	if _, ok := requestBody["tools"]; !ok {
		t.Fatalf("model request did not send tools: %+v", requestBody)
	}
}

type fixedToolGenerator struct{}

func (fixedToolGenerator) Generate(
	_ context.Context, input biz.GenerationInput,
) (biz.GenerationResult, error) {
	return biz.GenerationResult{
		Content:   "患者今日体温正常，应继续按医嘱治疗。",
		Citations: append([]biz.EvidenceRef(nil), input.Evidence...),
	}, nil
}

func TestRuleToolCallerBuildsGenerateAndArchiveCallsFromPreset(t *testing.T) {
	caller := NewRuleToolCaller(fixedToolGenerator{})
	result, err := caller.SelectTools(t.Context(), biz.ToolCallRequest{
		TaskID: "TASK-2", Goal: "按预置规则生成病程并归档",
		RuleID: "GENERATE_AND_ARCHIVE", DataJSON: `{"encounter":{"version":3}}`,
		DocumentType: "DAILY_PROGRESS_NOTE", DocumentTitle: "今日病程",
		TemplateSections: []string{"病情变化", "诊疗计划"},
		Evidence: []biz.EvidenceRef{{
			Type: "encounter", ID: "ENC-1", Version: 3, Field: "encounter",
		}},
		Tools: []biz.ToolDefinition{
			{Name: "generate_treatment_record"},
			{Name: "archive_inpatient_record"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Calls) != 2 ||
		result.Calls[0].Name != "generate_treatment_record" ||
		result.Calls[1].Name != "archive_inpatient_record" {
		t.Fatalf("rule tool calls=%+v", result.Calls)
	}
	sections, ok := result.Calls[0].Arguments["sections"].(map[string]string)
	if !ok || sections["病情变化"] == "" || sections["诊疗计划"] != "" {
		t.Fatalf("generated sections=%#v", result.Calls[0].Arguments["sections"])
	}
}
