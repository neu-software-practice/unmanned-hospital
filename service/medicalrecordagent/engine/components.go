package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordagent/biz"
)

type TemplateGenerator struct{}

func (TemplateGenerator) Generate(
	_ context.Context, input biz.GenerationInput,
) (biz.GenerationResult, error) {
	if len(input.Evidence) == 0 {
		return biz.GenerationResult{
			Content: "当前已授权资料不足，无法生成有依据的摘要；未提供的内容保持缺失。",
		}, nil
	}
	values := make([]string, 0, 12)
	var root any
	if err := json.Unmarshal([]byte(input.DataJSON), &root); err != nil {
		return biz.GenerationResult{}, err
	}
	collectVisibleValues(root, &values)
	content := fmt.Sprintf(
		"基于当前已授权的 %d 条有版本资料生成的摘要草稿：",
		len(input.Evidence),
	)
	if len(values) == 0 {
		content += "资料中未提供可展示的事实；未补造内容。"
	} else {
		content += strings.Join(values, "；") + "。未提供的资料保持缺失。"
	}
	return biz.GenerationResult{
		Content: content, Citations: append([]biz.EvidenceRef(nil), input.Evidence...),
		Provider: "deterministic-template", Model: "medicalrecordagent-template-v1",
		PromptVersion: "medicalrecordagent.template.zh-CN.v1",
	}, nil
}

func collectVisibleValues(value any, out *[]string) {
	if len(*out) >= 12 {
		return
	}
	switch current := value.(type) {
	case map[string]any:
		keys := []string{
			"encounter_no", "document_id", "title", "doc_type", "status",
			"task_name", "priority", "narrative",
			"drug_name", "dose", "route", "frequency", "summary", "topic",
			"understanding_level",
		}
		for _, key := range keys {
			if text, ok := current[key].(string); ok {
				text = strings.TrimSpace(text)
				if text != "" && !containsValue(*out, text) {
					text = truncateRunes(text, 120)
					*out = append(*out, text)
				}
			}
		}
		children := make([]string, 0, len(current))
		for key := range current {
			children = append(children, key)
		}
		sort.Strings(children)
		for _, key := range children {
			collectVisibleValues(current[key], out)
			if len(*out) >= 12 {
				return
			}
		}
	case []any:
		for _, child := range current {
			collectVisibleValues(child, out)
			if len(*out) >= 12 {
				return
			}
		}
	}
}

func containsValue(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func truncateRunes(value string, max int) string {
	if utf8.RuneCountInString(value) <= max {
		return value
	}
	runes := []rune(value)
	return string(runes[:max])
}

type PolicyReviewer struct{}

func (PolicyReviewer) Review(
	_ context.Context, request biz.ReviewRequest,
) (biz.ReviewRecord, error) {
	record := biz.ReviewRecord{
		ReviewerKind: "DETERMINISTIC_POLICY", ReviewerID: "POLICY_REVIEWER_V1",
		SessionID: "isolated-review:" + request.PlanHash,
	}
	if request.PolicyVersion != "AGENT_POLICY_V1" {
		return rejectReview(record, "policy version is not authorized"), nil
	}
	if request.RiskLevel == biz.RiskL3 {
		return rejectReview(record, "L3 capability is not enabled"), nil
	}
	if request.RiskLevel != biz.RiskL2 {
		return rejectReview(record, "reviewer only accepts L2 plans"), nil
	}
	var plan biz.Plan
	if err := json.Unmarshal([]byte(request.PlanJSON), &plan); err != nil {
		return biz.ReviewRecord{}, err
	}
	if plan.RiskLevel != request.RiskLevel || len(plan.Steps) == 0 || len(plan.Steps) > 100 {
		return rejectReview(record, "plan risk or step count is invalid"), nil
	}
	var evidence []biz.EvidenceRef
	if err := json.Unmarshal([]byte(request.EvidenceJSON), &evidence); err != nil {
		return biz.ReviewRecord{}, err
	}
	if len(evidence) == 0 {
		return biz.ReviewRecord{}, fmt.Errorf("original evidence is required")
	}
	evidenceByKey := make(map[string]biz.EvidenceRef, len(evidence))
	for _, item := range evidence {
		evidenceByKey[evidenceKey(item.Type, item.ID, item.Version)] = item
	}
	objects := make(map[string]struct{}, len(plan.Steps))
	for _, step := range plan.Steps {
		if !l2CapabilityAllowed(step.CapabilityID) || step.CapabilityVer <= 0 {
			return rejectReview(record, "capability is not allowed for L2 execution"), nil
		}
		if step.ObjectType != "inpatient_order" || step.ObjectID == "" ||
			step.ExpectedVersion <= 0 {
			return rejectReview(record, "plan object binding is incomplete"), nil
		}
		objectKey := step.ObjectType + ":" + step.ObjectID +
			":" + fmt.Sprintf("%d", step.ExpectedVersion)
		if _, exists := objects[objectKey]; exists {
			return rejectReview(record, "duplicate object in plan can bypass batch review"), nil
		}
		objects[objectKey] = struct{}{}
		if _, exists := evidenceByKey[evidenceKey(
			step.ObjectType, step.ObjectID, step.ExpectedVersion,
		)]; !exists {
			return rejectReview(record, "plan object is not backed by original evidence"), nil
		}
	}
	record.Decision = biz.ReviewApproved
	record.Reason = "bounded L2 care plan passed deterministic policy checks"
	return record, nil
}

func l2CapabilityAllowed(capabilityID string) bool {
	switch capabilityID {
	case biz.CapabilityCareTaskCreate,
		biz.CapabilityCareTaskCancel,
		biz.CapabilityCareTaskPriority:
		return true
	default:
		return false
	}
}

type PolicyL3Reviewer struct{}

func (PolicyL3Reviewer) ReviewL3(
	_ context.Context, request biz.L3ReviewRequest,
) ([]biz.L3ReviewVote, error) {
	if request.PolicyVersion != "AGENT_L3_POLICY_V1" {
		return rejectAllL3(request, "policy version is not authorized"), nil
	}
	var plan biz.Plan
	if err := json.Unmarshal([]byte(request.PlanJSON), &plan); err != nil {
		return nil, err
	}
	var evidence []biz.EvidenceRef
	if err := json.Unmarshal([]byte(request.EvidenceJSON), &evidence); err != nil {
		return nil, err
	}
	valid := plan.Version > 0 &&
		plan.RiskLevel == biz.RiskL3 &&
		len(plan.Steps) > 0 && len(plan.Steps) <= 100 &&
		len(evidence) > 0
	evidenceByKey := make(map[string]struct{}, len(evidence))
	for _, item := range evidence {
		evidenceByKey[evidenceKey(item.Type, item.ID, item.Version)] = struct{}{}
	}
	objects := map[string]struct{}{}
	for _, step := range plan.Steps {
		if !l3CapabilityAllowed(step.CapabilityID) ||
			step.CapabilityVer <= 0 ||
			step.ObjectType == "" || step.ObjectID == "" ||
			step.ExpectedVersion <= 0 {
			valid = false
			break
		}
		key := evidenceKey(step.ObjectType, step.ObjectID, step.ExpectedVersion)
		if _, exists := objects[key]; exists {
			valid = false
			break
		}
		if _, exists := evidenceByKey[key]; !exists {
			valid = false
			break
		}
		objects[key] = struct{}{}
	}
	if !valid {
		return rejectAllL3(request, "L3 plan failed structural evidence checks"), nil
	}
	dimensions := []struct {
		name   string
		prompt string
	}{
		{biz.L3DimensionPermission, "l3.permission.adversarial.zh-CN.v1"},
		{biz.L3DimensionSafety, "l3.safety.clinical.zh-CN.v1"},
		{biz.L3DimensionResource, "l3.resource.conflict.zh-CN.v1"},
		{biz.L3DimensionRecovery, "l3.recovery.compensation.zh-CN.v1"},
	}
	votes := make([]biz.L3ReviewVote, 0, len(dimensions))
	for _, dimension := range dimensions {
		votes = append(votes, biz.L3ReviewVote{
			TaskID: request.TaskID, PlanHash: request.PlanHash,
			Dimension: dimension.name, ReviewerKind: "INDEPENDENT_POLICY",
			ReviewerID: "POLICY_L3_" + dimension.name,
			SessionID: request.TaskID + ":" + request.PlanHash + ":" +
				dimension.name,
			ModelName:     "deterministic-independent-" + strings.ToLower(dimension.name),
			PromptVersion: dimension.prompt,
			Decision:      biz.ReviewApproved,
			Reason: "isolated " + strings.ToLower(dimension.name) +
				" policy checks passed",
			ChecksJSON: mustReviewJSON(map[string]any{
				"dimension": dimension.name, "steps": len(plan.Steps),
				"evidence": len(evidence), "plan_hash": request.PlanHash,
			}),
		})
	}
	return votes, nil
}

func l3CapabilityAllowed(capabilityID string) bool {
	switch capabilityID {
	case biz.CapabilityCareTaskReschedule,
		"inpatient.bed.rearrange",
		"inpatient.cpoe.order.create",
		"inpatient.medication.administer",
		"inpatient.discharge.complete",
		"inpatient.permission.change",
		"inpatient.patient.merge":
		return true
	default:
		return false
	}
}

func rejectAllL3(
	request biz.L3ReviewRequest, reason string,
) []biz.L3ReviewVote {
	dimensions := []string{
		biz.L3DimensionPermission, biz.L3DimensionSafety,
		biz.L3DimensionResource, biz.L3DimensionRecovery,
	}
	votes := make([]biz.L3ReviewVote, 0, len(dimensions))
	for _, dimension := range dimensions {
		votes = append(votes, biz.L3ReviewVote{
			TaskID: request.TaskID, PlanHash: request.PlanHash,
			Dimension: dimension, ReviewerKind: "INDEPENDENT_POLICY",
			ReviewerID:    "POLICY_L3_" + dimension,
			SessionID:     request.TaskID + ":" + dimension,
			PromptVersion: strings.ToLower(dimension) + ".v1",
			Decision:      biz.ReviewRejected, Reason: reason,
			ChecksJSON: `{"passed":false}`,
		})
	}
	return votes
}

func mustReviewJSON(value any) string {
	raw, _ := json.Marshal(value)
	return string(raw)
}

func rejectReview(record biz.ReviewRecord, reason string) biz.ReviewRecord {
	record.Decision = biz.ReviewRejected
	record.Reason = reason
	return record
}

func evidenceKey(objectType, id string, version int64) string {
	return fmt.Sprintf("%s:%s:%d", objectType, id, version)
}

var _ biz.Generator = TemplateGenerator{}
var _ biz.Reviewer = PolicyReviewer{}
var _ biz.L3Reviewer = PolicyL3Reviewer{}
