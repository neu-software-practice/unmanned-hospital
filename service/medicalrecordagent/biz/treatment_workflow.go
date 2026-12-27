package biz

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/neu-software-practice/unmanned-hospital/pkg/obs"
)

const (
	treatmentModeGenerate        = "GENERATE_ONLY"
	treatmentModeGenerateArchive = "GENERATE_AND_ARCHIVE"
	treatmentModeArchiveOnly     = "ARCHIVE_ONLY"

	treatmentToolGenerate = "generate_treatment_record"
	treatmentToolArchive  = "archive_inpatient_record"
)

type treatmentWorkflowConfig struct {
	RuleID                    string `json:"rule_id,omitempty"`
	Mode                      string `json:"mode"`
	DocType                   string `json:"doc_type,omitempty"`
	Title                     string `json:"title,omitempty"`
	Reason                    string `json:"reason,omitempty"`
	GenerateCapabilityVersion int32  `json:"generate_capability_version,omitempty"`
	GenerateRiskLevel         string `json:"generate_risk_level,omitempty"`
	ArchiveCapabilityVersion  int32  `json:"archive_capability_version,omitempty"`
	ArchiveRiskLevel          string `json:"archive_risk_level,omitempty"`
}

type treatmentWorkflowContext struct {
	Encounter struct {
		Version int64 `json:"version"`
	} `json:"encounter"`
	DocumentTemplates []struct {
		DocType  string   `json:"doc_type"`
		Sections []string `json:"sections"`
	} `json:"document_templates"`
}

func (s *Service) createTreatmentWorkflowTask(
	ctx context.Context, input CreateTaskInput,
) (*Task, error) {
	if input.Actor.Role != "DOCTOR" || input.Actor.ID == "" ||
		input.PatientID == "" || input.EncounterNo == "" {
		return nil, ErrForbidden
	}
	config, err := treatmentWorkflowInput(input.InputJSON)
	if err != nil {
		return nil, err
	}
	readDefinition, err := s.resolveCatalogCapability(
		ctx, CapabilityDoctorTreatmentRead, "DOCTOR",
	)
	if err != nil {
		return nil, err
	}
	capabilities := []string{CapabilityDoctorTreatmentRead}
	if config.Mode != treatmentModeArchiveOnly {
		definition, resolveErr := s.resolveCatalogCapability(
			ctx, CapabilityDoctorTreatmentRecord, "DOCTOR",
		)
		if resolveErr != nil {
			return nil, resolveErr
		}
		config.GenerateCapabilityVersion = definition.Version
		config.GenerateRiskLevel = definition.RiskLevel
		capabilities = append(capabilities, CapabilityDoctorTreatmentRecord)
	}
	if config.Mode == treatmentModeGenerateArchive ||
		config.Mode == treatmentModeArchiveOnly {
		definition, resolveErr := s.resolveCatalogCapability(
			ctx, CapabilityDoctorInpatientArchive, "DOCTOR",
		)
		if resolveErr != nil {
			return nil, resolveErr
		}
		config.ArchiveCapabilityVersion = definition.Version
		config.ArchiveRiskLevel = definition.RiskLevel
		capabilities = append(capabilities, CapabilityDoctorInpatientArchive)
	}
	nowMS := s.now().UnixMilli()
	expiresAt := input.ExpiresAtMS
	if expiresAt == 0 {
		expiresAt = nowMS + 900_000
	}
	if expiresAt <= nowMS {
		return nil, ErrForbidden
	}
	inputConfig := mustJSON(config)
	var inputMap map[string]any
	if err := json.Unmarshal([]byte(inputConfig), &inputMap); err != nil {
		return nil, err
	}
	plan := &Plan{
		Version: 1, RiskLevel: RiskL0,
		Steps: []PlanStep{{
			ActionID: "context-1", CapabilityID: CapabilityDoctorTreatmentRead,
			CapabilityVer: readDefinition.Version,
			Input: map[string]any{
				"patient_id": input.PatientID, "encounter_no": input.EncounterNo,
				"limit": 100, "workflow_config": inputMap,
			},
			ObjectType: "encounter", ObjectID: input.EncounterNo,
		}},
	}
	hash, err := planHash(plan)
	if err != nil {
		return nil, err
	}
	task := &Task{
		TaskID: s.newID("TASK_"), Kind: TaskKindTreatmentWorkflow,
		State: TaskStateCreated, Goal: strings.TrimSpace(input.Goal),
		Actor: input.Actor, PatientID: input.PatientID,
		EncounterNo: input.EncounterNo, DelegationID: s.newID("DELEG_"),
		Plan: plan, PlanHash: hash, IdempotencyKey: input.IdempotencyKey,
		CreatedAtMS: nowMS, UpdatedAtMS: nowMS, Version: 1,
	}
	created, err := s.store.CreateTask(ctx, task, &Delegation{
		DelegationID: task.DelegationID, TaskID: task.TaskID,
		Actor: input.Actor, Capabilities: capabilities,
		ScopeJSON: mustJSON(map[string]any{
			"patient_id": input.PatientID, "encounter_no": input.EncounterNo,
			"workflow_mode": config.Mode,
		}),
		ExpiresAtMS: expiresAt, CreatedAtMS: nowMS,
	})
	if err != nil {
		return nil, err
	}
	_ = s.store.AppendAudit(ctx, AuditEvent{
		EntityType: "task", EntityID: created.TaskID,
		Action: "TREATMENT_WORKFLOW_CREATED", ActorID: input.Actor.ID,
		DelegationID: created.DelegationID,
		PayloadJSON: mustJSON(map[string]any{
			"mode": config.Mode, "rule_id": config.RuleID,
			"doc_type": config.DocType, "capabilities": capabilities,
		}),
		CreatedAtMS: nowMS,
	})
	obs.AddMedicalRecordAgentTask(created.Kind, created.State)
	return created, nil
}

func treatmentWorkflowInput(raw string) (treatmentWorkflowConfig, error) {
	var config treatmentWorkflowConfig
	if strings.TrimSpace(raw) != "" {
		if err := json.Unmarshal([]byte(raw), &config); err != nil {
			return config, ErrForbidden
		}
	}
	config.RuleID = strings.TrimSpace(config.RuleID)
	config.Mode = strings.ToUpper(strings.TrimSpace(config.Mode))
	config.DocType = strings.ToUpper(strings.TrimSpace(config.DocType))
	config.Title = strings.TrimSpace(config.Title)
	config.Reason = strings.TrimSpace(config.Reason)
	switch config.RuleID {
	case "INPATIENT_PROGRESS_V1":
		if config.Mode == "" {
			config.Mode = treatmentModeGenerate
		}
		if config.DocType == "" {
			config.DocType = "DAILY_PROGRESS_NOTE"
		}
	case "INPATIENT_PROGRESS_ARCHIVE_V1":
		if config.Mode == "" {
			config.Mode = treatmentModeGenerateArchive
		}
		if config.DocType == "" {
			config.DocType = "DAILY_PROGRESS_NOTE"
		}
	case "DISCHARGE_SUMMARY_V1":
		if config.Mode == "" {
			config.Mode = treatmentModeGenerate
		}
		if config.DocType == "" {
			config.DocType = "DISCHARGE_SUMMARY"
		}
	case "DISCHARGE_SUMMARY_ARCHIVE_V1":
		if config.Mode == "" {
			config.Mode = treatmentModeGenerateArchive
		}
		if config.DocType == "" {
			config.DocType = "DISCHARGE_SUMMARY"
		}
	case "ARCHIVE_SIGNED_RECORD_V1":
		if config.Mode == "" {
			config.Mode = treatmentModeArchiveOnly
		}
		if config.DocType != "" {
			return config, ErrForbidden
		}
	}
	if config.Mode == "" {
		config.Mode = treatmentModeGenerate
	}
	if config.Mode != treatmentModeGenerate &&
		config.Mode != treatmentModeGenerateArchive &&
		config.Mode != treatmentModeArchiveOnly {
		return config, ErrForbidden
	}
	if config.Mode == treatmentModeArchiveOnly && config.DocType != "" {
		return config, ErrForbidden
	}
	if config.DocType != "" && !validTreatmentDocumentType(config.DocType) {
		return config, ErrForbidden
	}
	return config, nil
}

func validTreatmentDocumentType(docType string) bool {
	switch docType {
	case "ADMISSION_RECORD", "FIRST_PROGRESS_NOTE", "DAILY_PROGRESS_NOTE",
		"DISCHARGE_SUMMARY", "NURSING_RECORD", "HANDOVER_RECORD", "RESCUE_RECORD":
		return true
	default:
		return false
	}
}

func (s *Service) runTreatmentWorkflow(
	ctx context.Context, task *Task, nowMS int64,
) error {
	if task.Plan != nil && task.Plan.Version == 2 {
		if !validTreatmentWorkflowExecutionPlan(task.Plan) {
			return s.failTask(ctx, task, "INVALID_WORKFLOW_PLAN", nowMS)
		}
		return s.executeTreatmentWorkflow(ctx, task, nowMS)
	}
	if task.Plan == nil || len(task.Plan.Steps) != 1 ||
		task.Plan.Steps[0].CapabilityID != CapabilityDoctorTreatmentRead {
		return s.failTask(ctx, task, "INVALID_WORKFLOW_PLAN", nowMS)
	}
	readStep := task.Plan.Steps[0]
	result, grant, err := s.invoke(ctx, task, readStep, readStep.ActionID, nil)
	if err != nil {
		return s.retryOrFailTask(ctx, task, "TREATMENT_CONTEXT_UNAVAILABLE", nowMS, true)
	}
	if result.Outcome != CapabilitySucceeded || !result.Authoritative {
		return s.retryOrFailTask(
			ctx, task, "TREATMENT_CONTEXT_FAILED", nowMS, result.Retryable,
		)
	}
	task, err = s.saveWorkflowStep(
		ctx, task, TaskStep{
			ActionID: readStep.ActionID, CapabilityID: readStep.CapabilityID,
			State: "COMPLETED", ResultJSON: result.ResultJSON,
		}, grant.GrantID, nowMS,
	)
	if err != nil {
		return err
	}
	var config treatmentWorkflowConfig
	configRaw, _ := json.Marshal(readStep.Input["workflow_config"])
	if err := json.Unmarshal(configRaw, &config); err != nil {
		return s.failTask(ctx, task, "INVALID_WORKFLOW_CONFIG", nowMS)
	}
	var treatmentContext treatmentWorkflowContext
	if err := json.Unmarshal([]byte(result.ResultJSON), &treatmentContext); err != nil {
		return s.failTask(ctx, task, "INVALID_TREATMENT_CONTEXT", nowMS)
	}
	documentType := config.DocType
	templateSections := treatmentDocumentSections(
		treatmentContext.DocumentTemplates, documentType,
	)
	if config.Mode != treatmentModeArchiveOnly && len(templateSections) == 0 {
		return s.failTask(ctx, task, "DOCUMENT_TEMPLATE_UNAVAILABLE", nowMS)
	}
	if documentType == "" && config.Mode != treatmentModeArchiveOnly &&
		len(treatmentContext.DocumentTemplates) > 0 {
		documentType = treatmentContext.DocumentTemplates[0].DocType
		templateSections = append(
			[]string(nil), treatmentContext.DocumentTemplates[0].Sections...,
		)
	}
	tools := treatmentWorkflowTools(config, documentType)
	if s.toolCaller == nil {
		return s.failTask(ctx, task, "TOOL_CALLER_UNAVAILABLE", nowMS)
	}
	selected, err := s.toolCaller.SelectTools(ctx, ToolCallRequest{
		TaskID: task.TaskID, Goal: task.Goal, RuleID: config.RuleID,
		DataJSON: result.ResultJSON, Evidence: result.Evidence, Tools: tools,
		DocumentType: documentType, DocumentTitle: config.Title,
		TemplateSections: templateSections,
	})
	if err != nil {
		return s.failTask(ctx, task, "TOOL_PLANNING_FAILED", nowMS)
	}
	if selected.TotalTokens > s.maxModelTokens {
		return s.failTask(ctx, task, "MODEL_TOKEN_BUDGET_EXCEEDED", nowMS)
	}
	estimatedCost := modelTokenCost(
		selected.InputTokens, selected.OutputTokens,
		s.inputCostPerMTok, s.outputCostPerMTok,
	)
	if estimatedCost > s.maxModelCost {
		return s.failTask(ctx, task, "MODEL_COST_BUDGET_EXCEEDED", nowMS)
	}
	steps, _, err := treatmentWorkflowPlanSteps(
		selected.Calls, config, documentType, templateSections,
		treatmentContext.Encounter.Version, task.EncounterNo,
		task.PatientID, task.Goal, result.Evidence, nowMS,
	)
	if err != nil {
		return s.failTask(ctx, task, "TOOL_PLAN_REJECTED", nowMS)
	}
	risk := RiskL0
	for _, step := range steps {
		if step.CapabilityID == CapabilityDoctorTreatmentRecord &&
			config.GenerateRiskLevel != "" {
			risk = higherRisk(risk, config.GenerateRiskLevel)
		}
		if step.CapabilityID == CapabilityDoctorInpatientArchive &&
			config.ArchiveRiskLevel != "" {
			risk = higherRisk(risk, config.ArchiveRiskLevel)
		}
	}
	task.Plan = &Plan{Version: 2, RiskLevel: risk, Steps: steps}
	task.PlanHash, err = planHash(task.Plan)
	if err != nil {
		return err
	}
	task.Result = Result{
		Draft:               config.Mode != treatmentModeArchiveOnly,
		Provider:            selected.Provider,
		Model:               selected.Model,
		PromptVersion:       selected.PromptVersion,
		InputTokens:         selected.InputTokens,
		OutputTokens:        selected.OutputTokens,
		TotalTokens:         selected.TotalTokens,
		EstimatedCostMicros: estimatedCost,
	}
	task.ResultStatus = "TOOL_PLAN_EXECUTING"
	task.State = TaskStateRunning
	task.UpdatedAtMS = nowMS
	task, err = s.store.SaveTask(ctx, task, task.Version)
	if err != nil {
		return err
	}
	return s.executeTreatmentWorkflow(ctx, task, nowMS)
}

func validTreatmentWorkflowExecutionPlan(plan *Plan) bool {
	if plan == nil || plan.Version != 2 || len(plan.Steps) == 0 ||
		len(plan.Steps) > 2 {
		return false
	}
	seen := map[string]struct{}{}
	generateIndex := -1
	archiveIndex := -1
	for index, step := range plan.Steps {
		if _, duplicate := seen[step.CapabilityID]; duplicate {
			return false
		}
		seen[step.CapabilityID] = struct{}{}
		switch step.CapabilityID {
		case CapabilityDoctorTreatmentRecord:
			if step.ActionID != "generate-1" {
				return false
			}
			generateIndex = index
		case CapabilityDoctorInpatientArchive:
			if step.ActionID != "archive-1" {
				return false
			}
			archiveIndex = index
		default:
			return false
		}
	}
	return archiveIndex < 0 || generateIndex < 0 || archiveIndex > generateIndex
}

func (s *Service) executeTreatmentWorkflow(
	ctx context.Context, task *Task, nowMS int64,
) error {
	outputs := map[string]json.RawMessage{}
	completed := map[string]TaskStep{}
	for _, step := range task.Steps {
		if step.State == "COMPLETED" {
			completed[step.ActionID] = step
		}
	}
	for _, step := range task.Plan.Steps {
		if previous, ok := completed[step.ActionID]; ok && previous.ResultJSON != "" {
			outputs[step.CapabilityID] = json.RawMessage(previous.ResultJSON)
		}
	}
	for _, step := range task.Plan.Steps {
		if _, done := completed[step.ActionID]; done {
			continue
		}
		var ready bool
		var err error
		task, ready, err = s.refreshTreatmentWorkflowTask(ctx, task, s.now().UnixMilli())
		if err != nil || !ready {
			return err
		}
		invoked, actionGrant, invokeErr := s.invoke(
			ctx, task, step, step.ActionID, nil,
		)
		if invokeErr != nil {
			return s.retryOrFailTask(
				ctx, task, "TREATMENT_TOOL_UNAVAILABLE", s.now().UnixMilli(), true,
			)
		}
		if invoked.Outcome != CapabilitySucceeded {
			if step.CapabilityID == CapabilityDoctorInpatientArchive &&
				invoked.Authoritative {
				blocked := TaskStep{
					ActionID: step.ActionID, CapabilityID: step.CapabilityID,
					State: "BLOCKED", ResultJSON: invoked.ResultJSON,
				}
				task, err = s.saveWorkflowStep(
					ctx, task, blocked, actionGrant.GrantID, s.now().UnixMilli(),
				)
				if err != nil {
					return err
				}
				outputs[step.CapabilityID] = json.RawMessage(invoked.ResultJSON)
				task.State = TaskStateWaitingHuman
				task.ErrorCode = "ARCHIVE_GATE_BLOCKED"
				task.ResultStatus = "DRAFT_GENERATED_REQUIRES_HUMAN_REVIEW"
				task.Result = workflowTaskResult(
					outputs, task.Result, task.Result.Draft,
					"HUMAN_ACTION_REQUIRED",
				)
				task.LeaseOwner = ""
				task.LeaseUntilMS = 0
				task.UpdatedAtMS = s.now().UnixMilli()
				_, saveErr := s.store.SaveTask(ctx, task, task.Version)
				return saveErr
			}
			if invokingTreatmentRecord(step.CapabilityID) {
				if invoked.Retryable {
					return s.retryOrFailTask(
						ctx, task, "TREATMENT_RECORD_RETRYABLE", s.now().UnixMilli(), true,
					)
				}
				return s.failTask(
					ctx, task, "TREATMENT_RECORD_FAILED", s.now().UnixMilli(),
				)
			}
			if invokingTreatmentArchive(step.CapabilityID) && !invoked.Authoritative {
				return s.failTask(
					ctx, task, "TREATMENT_ARCHIVE_NON_AUTHORITATIVE",
					s.now().UnixMilli(),
				)
			}
			return s.failTask(
				ctx, task, "TREATMENT_TOOL_FAILED", s.now().UnixMilli(),
			)
		}
		if !invoked.Authoritative {
			return s.failTask(
				ctx, task, "TREATMENT_TOOL_NON_AUTHORITATIVE", s.now().UnixMilli(),
			)
		}
		outputs[step.CapabilityID] = json.RawMessage(invoked.ResultJSON)
		task, err = s.saveWorkflowStep(
			ctx, task, TaskStep{
				ActionID: step.ActionID, CapabilityID: step.CapabilityID,
				State: "COMPLETED", ResultJSON: invoked.ResultJSON,
			}, actionGrant.GrantID, s.now().UnixMilli(),
		)
		if err != nil {
			return err
		}
	}
	var ready bool
	var err error
	task, ready, err = s.refreshTreatmentWorkflowTask(ctx, task, s.now().UnixMilli())
	if err != nil || !ready {
		return err
	}
	finishedAtMS := s.now().UnixMilli()
	task.State = TaskStateCompleted
	task.ErrorCode = ""
	task.ResultStatus = "TOOL_WORKFLOW_COMPLETED"
	task.Result = workflowTaskResult(
		outputs, task.Result, task.Result.Draft, "COMPLETED",
	)
	task.LeaseOwner = ""
	task.LeaseUntilMS = 0
	task.UpdatedAtMS = finishedAtMS
	_, err = s.store.SaveTask(ctx, task, task.Version)
	if err != nil {
		return err
	}
	obs.AddMedicalRecordAgentTask(task.Kind, task.State)
	_ = s.store.AppendAudit(ctx, AuditEvent{
		EntityType: "task", EntityID: task.TaskID,
		Action: "TREATMENT_WORKFLOW_COMPLETED", ActorID: task.Actor.ID,
		DelegationID: task.DelegationID,
		PayloadJSON: mustJSON(map[string]any{
			"plan_hash": task.PlanHash, "tools": len(task.Plan.Steps),
		}), CreatedAtMS: finishedAtMS,
	})
	return nil
}

func (s *Service) refreshTreatmentWorkflowTask(
	ctx context.Context, task *Task, nowMS int64,
) (*Task, bool, error) {
	latest, err := s.store.GetTask(ctx, task.TaskID)
	if err != nil {
		return task, false, err
	}
	task = latest
	if task.StopRequested {
		code := task.ErrorCode
		if code == "" {
			code = "STOP_REQUESTED"
		}
		return task, false, s.finishStoppedTask(ctx, task, code)
	}
	if task.State == TaskStateHumanTakeover {
		return task, false, nil
	}
	stopped, stopErr := s.applyTaskEmergencyStop(ctx, task, nowMS)
	if stopErr != nil {
		return task, false, stopErr
	}
	if stopped {
		latest, err = s.store.GetTask(ctx, task.TaskID)
		if err != nil {
			return task, false, err
		}
		code := latest.ErrorCode
		if code == "" {
			code = "EMERGENCY_STOPPED"
		}
		return latest, false, s.finishStoppedTask(ctx, latest, code)
	}
	if task.AuthorizationID == "" {
		delegation, delegationErr := s.store.GetDelegation(ctx, task.DelegationID)
		if delegationErr != nil || delegation.TaskID != task.TaskID ||
			delegation.ExpiresAtMS <= nowMS {
			return task, false, s.failTask(
				ctx, task, "DELEGATION_EXPIRED", nowMS,
			)
		}
	}
	return task, true, nil
}

func invokingTreatmentRecord(capabilityID string) bool {
	return capabilityID == CapabilityDoctorTreatmentRecord
}

func invokingTreatmentArchive(capabilityID string) bool {
	return capabilityID == CapabilityDoctorInpatientArchive
}

func (s *Service) saveWorkflowStep(
	ctx context.Context, task *Task, step TaskStep, grantID string, nowMS int64,
) (*Task, error) {
	task.Steps = append(task.Steps, step)
	state := step.State
	if state == "BLOCKED" {
		state = "PARTIAL"
	}
	if _, err := s.store.SaveAction(ctx, &ActionRecord{
		TaskID: task.TaskID, ActionID: step.ActionID,
		CapabilityID:   step.CapabilityID,
		IdempotencyKey: task.TaskID + ":" + step.ActionID,
		GrantID:        grantID, State: state, ResultJSON: step.ResultJSON,
		CreatedAtMS: nowMS, UpdatedAtMS: nowMS,
	}); err != nil {
		return task, err
	}
	task.UpdatedAtMS = nowMS
	return s.store.SaveTask(ctx, task, task.Version)
}

func treatmentWorkflowTools(
	config treatmentWorkflowConfig, documentType string,
) []ToolDefinition {
	tools := make([]ToolDefinition, 0, 2)
	if config.Mode != treatmentModeArchiveOnly {
		docTypes := []string{
			"ADMISSION_RECORD", "FIRST_PROGRESS_NOTE", "DAILY_PROGRESS_NOTE",
			"DISCHARGE_SUMMARY", "NURSING_RECORD", "HANDOVER_RECORD", "RESCUE_RECORD",
		}
		if documentType != "" {
			docTypes = []string{documentType}
		}
		tools = append(tools, ToolDefinition{
			Name:        treatmentToolGenerate,
			Description: "根据已授权患者资料和处方生成有证据引用的未确认诊疗记录草稿，并立即运行确定性质控。",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"doc_type": map[string]any{"type": "string", "enum": docTypes},
					"title":    map[string]any{"type": "string", "maxLength": 128},
					"sections": map[string]any{
						"type": "object", "additionalProperties": map[string]any{"type": "string"},
					},
					"narrative": map[string]any{"type": "string", "maxLength": 50000},
					"citations": map[string]any{
						"type": "array", "minItems": 1,
						"items": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"evidence_id": map[string]any{"type": "string"},
								"field":       map[string]any{"type": "string"},
								"quote":       map[string]any{"type": "string"},
							},
							"required": []string{"evidence_id", "field", "quote"},
						},
					},
					"reason": map[string]any{"type": "string", "maxLength": 500},
				},
				"required": []string{
					"doc_type", "title", "sections", "narrative", "citations", "reason",
				},
			},
		})
	}
	if config.Mode == treatmentModeGenerateArchive ||
		config.Mode == treatmentModeArchiveOnly {
		tools = append(tools, ToolDefinition{
			Name:        treatmentToolArchive,
			Description: "调用住院核心正式归档能力；只有全部文书、质控、签署、结算和安全门禁通过时才会成功。",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"reason": map[string]any{"type": "string", "maxLength": 500},
				},
				"required": []string{"reason"},
			},
		})
	}
	return tools
}

func treatmentWorkflowPlanSteps(
	calls []ToolCall, config treatmentWorkflowConfig, documentType string,
	templateSections []string, encounterVersion int64, encounterNo,
	patientID, goal string, evidence []EvidenceRef, nowMS int64,
) ([]PlanStep, map[string]json.RawMessage, error) {
	if len(calls) == 0 || len(calls) > 2 {
		return nil, nil, ErrForbidden
	}
	steps := make([]PlanStep, 0, len(calls))
	seen := map[string]struct{}{}
	generateIndex := -1
	archiveIndex := -1
	for index, call := range calls {
		if _, duplicate := seen[call.Name]; duplicate {
			return nil, nil, ErrForbidden
		}
		seen[call.Name] = struct{}{}
		switch call.Name {
		case treatmentToolGenerate:
			if config.Mode == treatmentModeArchiveOnly {
				return nil, nil, ErrForbidden
			}
			input, err := treatmentGenerateCapabilityInput(
				call.Arguments, documentType, templateSections, encounterNo,
				encounterVersion, goal, evidence, nowMS,
			)
			if err != nil {
				return nil, nil, err
			}
			steps = append(steps, PlanStep{
				ActionID: "generate-1", CapabilityID: CapabilityDoctorTreatmentRecord,
				CapabilityVer: config.GenerateCapabilityVersion, Input: input,
				ObjectType: "encounter", ObjectID: encounterNo,
				ExpectedVersion: encounterVersion,
			})
			generateIndex = index
		case treatmentToolArchive:
			if config.Mode != treatmentModeGenerateArchive &&
				config.Mode != treatmentModeArchiveOnly {
				return nil, nil, ErrForbidden
			}
			reason, _ := call.Arguments["reason"].(string)
			reason = strings.TrimSpace(reason)
			if reason == "" {
				return nil, nil, ErrForbidden
			}
			steps = append(steps, PlanStep{
				ActionID: "archive-1", CapabilityID: CapabilityDoctorInpatientArchive,
				CapabilityVer: config.ArchiveCapabilityVersion,
				Input: map[string]any{
					"encounter_no": encounterNo, "patient_id": patientID,
					"expected_version": encounterVersion, "reason": reason,
					"explicit_doctor_request": true,
				},
				ObjectType: "encounter", ObjectID: encounterNo,
				ExpectedVersion: encounterVersion,
			})
			archiveIndex = index
		default:
			return nil, nil, ErrForbidden
		}
	}
	if config.Mode != treatmentModeArchiveOnly && generateIndex < 0 {
		return nil, nil, ErrForbidden
	}
	if (config.Mode == treatmentModeGenerateArchive ||
		config.Mode == treatmentModeArchiveOnly) && archiveIndex < 0 {
		return nil, nil, ErrForbidden
	}
	if generateIndex >= 0 && archiveIndex >= 0 && archiveIndex < generateIndex {
		return nil, nil, ErrForbidden
	}
	return steps, map[string]json.RawMessage{}, nil
}

func treatmentGenerateCapabilityInput(
	arguments map[string]any, documentType string, templateSections []string,
	encounterNo string, encounterVersion int64, goal string,
	evidence []EvidenceRef, nowMS int64,
) (map[string]any, error) {
	docType, _ := arguments["doc_type"].(string)
	docType = strings.ToUpper(strings.TrimSpace(docType))
	if documentType != "" && docType != documentType {
		return nil, ErrForbidden
	}
	if docType == "" {
		docType = documentType
	}
	title, _ := arguments["title"].(string)
	narrative, _ := arguments["narrative"].(string)
	reason, _ := arguments["reason"].(string)
	title, narrative, reason = strings.TrimSpace(title), strings.TrimSpace(narrative),
		strings.TrimSpace(reason)
	if docType == "" || title == "" || narrative == "" || reason == "" {
		return nil, ErrForbidden
	}
	sections := map[string]string{}
	rawSections, err := json.Marshal(arguments["sections"])
	if err != nil || json.Unmarshal(rawSections, &sections) != nil ||
		len(sections) != len(templateSections) {
		return nil, ErrForbidden
	}
	for _, section := range templateSections {
		if _, ok := sections[section]; !ok {
			return nil, ErrForbidden
		}
	}
	citations, err := treatmentGroundedCitations(arguments["citations"], evidence)
	if err != nil {
		return nil, err
	}
	citationsJSON, err := json.Marshal(citations)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"encounter_no": encounterNo, "expected_version": encounterVersion,
		"doc_type": docType, "title": title, "sections": sections,
		"narrative": narrative, "citations_json": string(citationsJSON),
		"reason": reason, "occurred_at_ms": nowMS,
	}, nil
}

func treatmentGroundedCitations(
	value any, evidence []EvidenceRef,
) ([]map[string]string, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, ErrForbidden
	}
	var requested []map[string]string
	if err := json.Unmarshal(raw, &requested); err != nil || len(requested) == 0 {
		return nil, ErrForbidden
	}
	allowed := make(map[string]EvidenceRef, len(evidence))
	for _, item := range evidence {
		allowed[fmt.Sprintf("%s:%s:%d", item.Type, item.ID, item.Version)] = item
	}
	seen := map[string]struct{}{}
	out := make([]map[string]string, 0, len(requested))
	for _, citation := range requested {
		evidenceID := strings.TrimSpace(citation["evidence_id"])
		if _, ok := allowed[evidenceID]; !ok {
			return nil, ErrForbidden
		}
		if _, duplicate := seen[evidenceID]; duplicate {
			continue
		}
		seen[evidenceID] = struct{}{}
		field := strings.TrimSpace(citation["field"])
		quote := strings.TrimSpace(citation["quote"])
		if field == "" || quote == "" {
			return nil, ErrForbidden
		}
		out = append(out, map[string]string{
			"evidence_id": evidenceID, "field": field, "quote": quote,
		})
	}
	return out, nil
}

func treatmentDocumentSections(
	templates []struct {
		DocType  string   `json:"doc_type"`
		Sections []string `json:"sections"`
	}, docType string,
) []string {
	if docType == "" {
		return nil
	}
	for _, template := range templates {
		if template.DocType == docType {
			return append([]string(nil), template.Sections...)
		}
	}
	return nil
}

func workflowTaskResult(
	outputs map[string]json.RawMessage, result Result,
	draft bool, status string,
) Result {
	output, err := json.Marshal(map[string]any{
		"workflow_status": status,
		"tool_results":    outputs,
	})
	if err != nil {
		output = []byte(`{"workflow_status":"` + status + `"}`)
	}
	result.Output = string(output)
	result.Draft = draft
	return result
}

func higherRisk(left, right string) string {
	order := map[string]int{RiskL0: 0, RiskL1: 1, RiskL2: 2, RiskL3: 3}
	if order[right] > order[left] {
		return right
	}
	return left
}
