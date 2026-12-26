package engine

import (
	"context"
	"fmt"
	"strings"

	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordagent/biz"
)

type RuleToolCaller struct {
	generator biz.Generator
}

func NewRuleToolCaller(generator biz.Generator) *RuleToolCaller {
	return &RuleToolCaller{generator: generator}
}

func (c *RuleToolCaller) SelectTools(
	ctx context.Context, input biz.ToolCallRequest,
) (biz.ToolCallingResult, error) {
	if c.generator == nil || len(input.Evidence) == 0 {
		return biz.ToolCallingResult{}, fmt.Errorf("rule tool calling requires a generator and evidence")
	}
	allowed := make(map[string]struct{}, len(input.Tools))
	for _, tool := range input.Tools {
		allowed[tool.Name] = struct{}{}
	}
	calls := make([]biz.ToolCall, 0, 2)
	var provider, model, promptVersion string
	if _, ok := allowed["generate_treatment_record"]; ok {
		generated, err := c.generator.Generate(ctx, biz.GenerationInput{
			TaskID: input.TaskID, Goal: input.Goal,
			DataJSON: input.DataJSON, Evidence: input.Evidence, Draft: true,
		})
		if err != nil {
			return biz.ToolCallingResult{}, err
		}
		docType := strings.TrimSpace(input.DocumentType)
		if docType == "" {
			docType = "DAILY_PROGRESS_NOTE"
		}
		title := strings.TrimSpace(input.DocumentTitle)
		if title == "" {
			title = "诊疗记录草稿"
		}
		sections := make(map[string]string, len(input.TemplateSections))
		for index, section := range input.TemplateSections {
			if index == 0 {
				sections[section] = generated.Content
			} else {
				sections[section] = ""
			}
		}
		citations := make([]map[string]string, 0, len(generated.Citations))
		for _, citation := range generated.Citations {
			citations = append(citations, map[string]string{
				"evidence_id": evidenceKey(citation.Type, citation.ID, citation.Version),
				"field":       citation.Field,
				"quote":       citation.Field,
			})
		}
		calls = append(calls, biz.ToolCall{
			ID: "rule-generate-1", Name: "generate_treatment_record",
			Arguments: map[string]any{
				"doc_type": docType, "title": title,
				"sections": sections, "narrative": generated.Content,
				"citations": citations, "reason": strings.TrimSpace(input.Goal),
			},
		})
		provider, model = generated.Provider, generated.Model
		promptVersion = generated.PromptVersion
	}
	if _, ok := allowed["archive_inpatient_record"]; ok {
		reason := strings.TrimSpace(input.Goal)
		if reason == "" {
			reason = "诊疗记录自动化流程"
		}
		calls = append(calls, biz.ToolCall{
			ID: "rule-archive-1", Name: "archive_inpatient_record",
			Arguments: map[string]any{"reason": reason},
		})
	}
	if len(calls) == 0 {
		return biz.ToolCallingResult{}, fmt.Errorf("no rule-based tools are enabled")
	}
	return biz.ToolCallingResult{
		Calls: calls, Provider: provider, Model: model,
		PromptVersion: promptVersion,
	}, nil
}

var _ biz.ToolCaller = (*RuleToolCaller)(nil)
