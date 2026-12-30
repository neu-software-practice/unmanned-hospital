package dal

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jmoiron/sqlx"
	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/dbx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordassistant/engine"
)

type qualityRunRow struct {
	RunId               string `db:"run_id"`
	EncounterNo         string `db:"encounter_no"`
	DocumentId          string `db:"document_id"`
	DocumentVersionId   string `db:"document_version_id"`
	DocumentVersion     int32  `db:"document_version"`
	Status              string `db:"status"`
	DeterministicStatus string `db:"deterministic_status"`
	AiStatus            string `db:"ai_status"`
	AiTaskId            string `db:"ai_task_id"`
	AiErrorCode         string `db:"ai_error_code"`
	AiErrorMessage      string `db:"ai_error_message"`
	BlockerCount        int32  `db:"blocker_count"`
	DefectCount         int32  `db:"defect_count"`
	RequestedBy         string `db:"requested_by"`
	CreatedAtMs         int64  `db:"created_at_ms"`
	CompletedAtMs       int64  `db:"completed_at_ms"`
}

func (r qualityRunRow) dto() *mra.QualityRunDTO {
	return &mra.QualityRunDTO{
		RunId:               r.RunId,
		EncounterNo:         r.EncounterNo,
		DocumentId:          r.DocumentId,
		DocumentVersionId:   r.DocumentVersionId,
		DocumentVersion:     r.DocumentVersion,
		Status:              r.Status,
		DeterministicStatus: r.DeterministicStatus,
		AiStatus:            r.AiStatus,
		AiTaskId:            r.AiTaskId,
		AiErrorCode:         r.AiErrorCode,
		AiErrorMessage:      r.AiErrorMessage,
		BlockerCount:        r.BlockerCount,
		DefectCount:         r.DefectCount,
		RequestedBy:         r.RequestedBy,
		CreatedAtMs:         r.CreatedAtMs,
		CompletedAtMs:       r.CompletedAtMs,
	}
}

const qualityRunSelect = `SELECT q.run_id,q.encounter_no,q.document_id,q.document_version_id,
 q.document_version,q.status,q.deterministic_status,q.ai_status,q.ai_task_id,
 COALESCE(t.error_code,'') AS ai_error_code,
 COALESCE(t.error_message,'') AS ai_error_message,
 q.blocker_count,q.defect_count,q.requested_by,q.created_at_ms,q.completed_at_ms
 FROM quality_runs q LEFT JOIN quality_ai_tasks t ON t.task_id=q.ai_task_id`

func (s *Store) GetQualityRun(
	ctx context.Context, runID, actorID string,
) (*mra.QualityRunDTO, error) {
	row, err := s.getQualityRunUnscoped(ctx, runID)
	if err != nil {
		return nil, err
	}
	if err := s.RequireEncounterAccess(ctx, actorID, row.EncounterNo); err != nil {
		return nil, err
	}
	return row, nil
}

func (s *Store) getQualityRunUnscoped(ctx context.Context, runID string) (*mra.QualityRunDTO, error) {
	var row qualityRunRow
	if err := s.db.GetContext(ctx, &row, qualityRunSelect+` WHERE q.run_id=?`,
		runID); err != nil {
		return nil, notFound(err)
	}
	return row.dto(), nil
}

func (s *Store) ListQualityRunsByDocument(
	ctx context.Context, documentID string, limit, offset int32,
) ([]*mra.QualityRunDTO, error) {
	if limit <= 0 {
		limit = 20
	}
	if offset < 0 {
		offset = 0
	}
	var rows []qualityRunRow
	if err := sqlx.SelectContext(ctx, s.db, &rows,
		qualityRunSelect+` WHERE q.document_id=?
 ORDER BY q.created_at_ms DESC, q.run_id DESC LIMIT ? OFFSET ?`,
		documentID, limit, offset); err != nil {
		return nil, err
	}
	out := make([]*mra.QualityRunDTO, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.dto())
	}
	return out, nil
}

func (s *Store) CreateQualityRun(
	ctx context.Context,
	runID, encounterNo, documentID, actorID, requestID string,
) (*mra.QualityRunDTO, error) {
	if existing, err := s.qualityRunByRequest(ctx, requestID); err == nil {
		if existing.EncounterNo != encounterNo || existing.DocumentId != documentID {
			return nil, errno.ErrSessionBusy.WithMsg("request id already belongs to another quality run")
		}
		return existing, nil
	} else if !errors.Is(err, errno.ErrNotFound) {
		return nil, err
	}
	now := s.now().UnixMilli()
	var documentVersionID string
	var documentVersion int32
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		encounter, err := getEncounterBy(ctx, tx, "encounter_no=?", encounterNo, true)
		if err != nil {
			return notFound(err)
		}
		if err := requireEncounterAccess(ctx, tx, actorID, encounterNo, now); err != nil {
			return err
		}
		input, err := s.loadQualityInput(ctx, tx, encounterNo, documentID, actorID, now)
		if err != nil {
			return err
		}
		if documentID != "" {
			for _, document := range input.Documents {
				if document.Document != nil && document.Document.DocumentId == documentID {
					documentVersionID = document.Document.Current.VersionId
					documentVersion = document.Document.CurrentVersion
					if encounter.Status == "ARCHIVED" && document.Document.Status != "DRAFT" {
						return errno.ErrInvalidParam.WithMsg(
							"archived formal documents are read-only; revise before quality check",
						)
					}
					break
				}
			}
			if documentVersionID == "" {
				return errno.ErrInvalidParam.WithMsg("document does not belong to encounter")
			}
		} else if encounter.Status == "ARCHIVED" {
			return errno.ErrInvalidParam.WithMsg("archived encounter is read-only")
		}
		findings := engine.EvaluateDeterministicRules(*input)
		active := make(map[string]struct{}, len(findings))
		for _, finding := range findings {
			active[qualityDefectKey(finding.RuleCode, finding.Location)] = struct{}{}
		}
		if err := s.resolvePassedQualityDefects(
			ctx, tx, encounterNo, documentID, active, now, requestID,
		); err != nil {
			return err
		}
		blockers := 0
		for _, finding := range findings {
			if finding.Blocking {
				blockers++
			}
			if err := s.insertQualityDefect(
				ctx, tx, newID("QDF_"), runID, encounterNo, documentID,
				documentVersionID, finding, "OPEN", now,
			); err != nil {
				return err
			}
		}
		deterministicStatus := "PASS"
		if len(findings) > 0 {
			deterministicStatus = "FAIL"
		}
		aiStatus := "NOT_REQUESTED"
		runStatus := "COMPLETE"
		aiTaskID := ""
		if documentID != "" {
			aiStatus = "PENDING"
			runStatus = "DETERMINISTIC_COMPLETE"
			aiTaskID = newID("QAI_")
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO quality_runs
 (run_id,encounter_no,document_id,document_version_id,document_version,status,
 deterministic_status,ai_status,ai_task_id,blocker_count,defect_count,requested_by,
 request_id,created_at_ms,completed_at_ms) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			runID, encounterNo, documentID, documentVersionID, documentVersion, runStatus,
			deterministicStatus, aiStatus, aiTaskID, blockers, len(findings), actorID,
			requestID, now, now); err != nil {
			return duplicateConflict(err, "quality run already exists")
		}
		if aiTaskID != "" {
			sourceGeneration := ""
			for _, document := range input.Documents {
				if document.Document != nil && document.Document.DocumentId == documentID &&
					document.Version != nil {
					sourceGeneration = document.Version.GenerationTaskId
					break
				}
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO quality_ai_tasks
 (task_id,run_id,encounter_no,document_id,document_version_id,actor_id,status,
 prompt_version,source_generation_task_id,created_at_ms,updated_at_ms)
 VALUES(?,?,?,?,?,'AI_QC','PENDING',?,?,?,?)`,
				aiTaskID, runID, encounterNo, documentID, documentVersionID,
				engine.PromptVersionQuality, sourceGeneration, now, now); err != nil {
				return err
			}
		}
		if documentID != "" {
			if blockers > 0 {
				if _, err := tx.ExecContext(ctx, `UPDATE inpatient_documents SET
 status='QC_BLOCKED',updated_at_ms=?
 WHERE document_id=? AND status IN ('DRAFT','GENERATED','READY_TO_SUBMIT','QC_BLOCKED')`,
					now, documentID); err != nil {
					return err
				}
			} else {
				if _, err := tx.ExecContext(ctx, `UPDATE inpatient_documents SET
 status='READY_TO_SUBMIT',updated_at_ms=?
 WHERE document_id=? AND status IN ('DRAFT','GENERATED','READY_TO_SUBMIT','QC_BLOCKED')`,
					now, documentID); err != nil {
					return err
				}
			}
		}
		if err := s.event(
			ctx, tx, encounterNo, "QUALITY_CHECKED",
			map[string]any{
				"run_id": runID, "document_id": documentID,
				"deterministic_status": deterministicStatus, "blockers": blockers,
			}, now, now, actorID, requestID,
		); err != nil {
			return err
		}
		return s.audit(
			ctx, tx, actorID, "QUALITY_RUN_CREATE", "quality_run", runID, requestID,
			map[string]any{"document_id": documentID, "defects": len(findings)}, now,
		)
	})
	if err != nil {
		return nil, err
	}
	return s.GetQualityRun(ctx, runID, actorID)
}

func (s *Store) qualityRunByRequest(ctx context.Context, requestID string) (*mra.QualityRunDTO, error) {
	var row qualityRunRow
	if err := s.db.GetContext(ctx, &row, qualityRunSelect+" WHERE q.request_id=?", requestID); err != nil {
		return nil, notFound(err)
	}
	return row.dto(), nil
}

func qualityDefectKey(ruleCode, location string) string {
	return ruleCode + "\x00" + location
}

func (s *Store) resolvePassedQualityDefects(
	ctx context.Context,
	tx *sqlx.Tx,
	encounterNo, documentID string,
	active map[string]struct{},
	nowMS int64,
	requestID string,
) error {
	query := `SELECT defect_id,rule_code,location FROM quality_defects
 WHERE encounter_no=? AND source='DETERMINISTIC'
 AND status IN ('OPEN','REMEDIATION_SUBMITTED')`
	args := []any{encounterNo}
	if documentID != "" {
		query += " AND document_id=?"
		args = append(args, documentID)
	}
	query += " FOR UPDATE"
	var rows []struct {
		DefectID string `db:"defect_id"`
		RuleCode string `db:"rule_code"`
		Location string `db:"location"`
	}
	if err := sqlx.SelectContext(ctx, tx, &rows, query, args...); err != nil {
		return err
	}
	for _, row := range rows {
		if documentID == "" && !slices.Contains([]string{
			"REQUIRED_DOCUMENTS", "DOCUMENT_SIGNED", "DOCUMENT_DEADLINE",
			"HOMEPAGE_CONFIRMED", "DISCHARGE_DATE_ORDER",
		}, row.RuleCode) {
			continue
		}
		if _, stillActive := active[qualityDefectKey(row.RuleCode, row.Location)]; stillActive {
			continue
		}
		if _, err := tx.ExecContext(ctx, `UPDATE quality_defects SET
 status='RESOLVED',closure_evidence=?,closed_at_ms=? WHERE defect_id=?`,
			"确定性规则在重新质控中通过，run_request="+requestID, nowMS, row.DefectID); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) insertQualityDefect(
	ctx context.Context,
	q sqlExecer,
	defectID, runID, encounterNo, documentID, documentVersionID string,
	finding engine.QualityFinding,
	status string,
	nowMS int64,
) error {
	evidence, err := jsonValue(finding.Evidence)
	if err != nil {
		return err
	}
	_, err = q.ExecContext(ctx, `INSERT INTO quality_defects
 (defect_id,run_id,encounter_no,document_id,document_version_id,rule_code,rule_version,
 source,category,location,severity,status,blocking,message,suggestion,evidence_json,
 assigned_to,due_at_ms,created_at_ms) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		defectID, runID, encounterNo, documentID, documentVersionID,
		finding.RuleCode, finding.RuleVersion, finding.Source, finding.Category,
		finding.Location, finding.Severity, status, finding.Blocking, finding.Message,
		finding.Suggestion, evidence, finding.AssignedTo, finding.DueAtMs, nowMS)
	return err
}

func (s *Store) loadQualityInput(
	ctx context.Context,
	q sqlx.QueryerContext,
	encounterNo, documentID, actorID string,
	nowMS int64,
) (*engine.QualityInput, error) {
	encounter, err := getEncounterBy(ctx, q, "encounter_no=?", encounterNo, false)
	if err != nil {
		return nil, notFound(err)
	}
	var documentRows []documentRow
	if err := sqlx.SelectContext(ctx, q, &documentRows,
		documentSelect+" WHERE encounter_no=? ORDER BY doc_type", encounterNo); err != nil {
		return nil, err
	}
	documents := make([]engine.QualityDocument, 0, len(documentRows))
	for _, row := range documentRows {
		item, err := s.documentDTO(ctx, q, row)
		if err != nil {
			return nil, err
		}
		var version *mra.DocumentVersionDTO
		if item.Current != nil {
			version = item.Current
		}
		documents = append(documents, engine.QualityDocument{
			Document: item,
			Version:  version,
		})
	}
	deadlineRows, err := decodeDocumentDeadlines(encounter.DocumentDeadlinesJSON)
	if err != nil {
		return nil, err
	}
	deadlines := documentDeadlineDTOs(deadlineRows, "", nowMS)
	homepage, err := getHomepageBy(ctx, q, encounterNo)
	if err != nil && !errors.Is(err, errno.ErrNotFound) {
		return nil, err
	}
	rules, err := activeQualityRules(ctx, q)
	if err != nil {
		return nil, err
	}
	return &engine.QualityInput{
		NowMS: nowMS, RequestedBy: actorID, Encounter: encounter.dto(),
		DocumentID: documentID, Documents: documents, Deadlines: deadlines,
		Homepage: homepage, Rules: rules,
	}, nil
}

type qualityRuleRow struct {
	RuleId     string `db:"rule_id"`
	RuleCode   string `db:"rule_code"`
	Version    int32  `db:"version"`
	Category   string `db:"category"`
	Title      string `db:"title"`
	Severity   string `db:"severity"`
	Blocking   bool   `db:"blocking"`
	ConfigJSON []byte `db:"config_json"`
}

func activeQualityRules(
	ctx context.Context, q sqlx.QueryerContext,
) ([]engine.QualityRule, error) {
	var rows []qualityRuleRow
	if err := sqlx.SelectContext(ctx, q, &rows, `SELECT q.rule_id,q.rule_code,q.version,
 q.category,q.title,q.severity,q.blocking,q.config_json
 FROM quality_rules q
 JOIN (
   SELECT rule_code,MAX(version) AS version FROM quality_rules
   WHERE enabled=1 AND standard_profile='DEMO_CASE_V1' GROUP BY rule_code
 ) latest ON latest.rule_code=q.rule_code AND latest.version=q.version
 WHERE q.enabled=1 ORDER BY q.rule_code`); err != nil {
		return nil, err
	}
	out := make([]engine.QualityRule, 0, len(rows))
	for _, row := range rows {
		config := map[string]any{}
		if err := json.Unmarshal(row.ConfigJSON, &config); err != nil {
			return nil, fmt.Errorf("decode quality rule: %w", err)
		}
		out = append(out, engine.QualityRule{
			RuleID: row.RuleId, Code: row.RuleCode, Version: row.Version,
			Category: row.Category, Title: row.Title, Severity: row.Severity,
			Blocking: row.Blocking, Config: config,
		})
	}
	return out, nil
}

type qualityDefectRow struct {
	DefectId          string `db:"defect_id"`
	RunId             string `db:"run_id"`
	EncounterNo       string `db:"encounter_no"`
	DocumentId        string `db:"document_id"`
	DocumentVersionId string `db:"document_version_id"`
	RuleCode          string `db:"rule_code"`
	RuleVersion       int32  `db:"rule_version"`
	Source            string `db:"source"`
	Category          string `db:"category"`
	Location          string `db:"location"`
	Severity          string `db:"severity"`
	Status            string `db:"status"`
	Blocking          bool   `db:"blocking"`
	Message           string `db:"message"`
	Suggestion        string `db:"suggestion"`
	EvidenceJSON      []byte `db:"evidence_json"`
	AssignedTo        string `db:"assigned_to"`
	DueAtMs           int64  `db:"due_at_ms"`
	ClosureEvidence   string `db:"closure_evidence"`
	DoctorDecision    string `db:"doctor_decision"`
	DoctorReason      string `db:"doctor_reason"`
	DecidedBy         string `db:"decided_by"`
	DecidedAtMs       int64  `db:"decided_at_ms"`
	CreatedAtMs       int64  `db:"created_at_ms"`
	ClosedAtMs        int64  `db:"closed_at_ms"`
	WaiverExpiresAtMs int64  `db:"waiver_expires_at_ms"`
}

func (r qualityDefectRow) dto() (*mra.QualityDefectDTO, error) {
	evidence, err := json.Marshal(json.RawMessage(r.EvidenceJSON))
	if err != nil {
		return nil, err
	}
	if len(r.EvidenceJSON) == 0 {
		evidence = []byte("[]")
	}
	return &mra.QualityDefectDTO{
		DefectId: r.DefectId, RunId: r.RunId, EncounterNo: r.EncounterNo,
		DocumentId: r.DocumentId, DocumentVersionId: r.DocumentVersionId,
		RuleCode: r.RuleCode, RuleVersion: r.RuleVersion, Source: r.Source,
		Category: r.Category, Location: r.Location, Severity: r.Severity,
		Status: r.Status, Blocking: r.Blocking, Message: r.Message,
		Suggestion: r.Suggestion, EvidenceJson: string(evidence),
		AssignedTo: r.AssignedTo, DueAtMs: r.DueAtMs,
		ClosureEvidence: r.ClosureEvidence, DoctorDecision: r.DoctorDecision,
		DoctorReason: r.DoctorReason, DecidedBy: r.DecidedBy,
		DecidedAtMs: r.DecidedAtMs, CreatedAtMs: r.CreatedAtMs,
		ClosedAtMs: r.ClosedAtMs, WaiverExpiresAtMs: r.WaiverExpiresAtMs,
	}, nil
}

const qualityDefectSelect = `SELECT defect_id,run_id,encounter_no,document_id,
 document_version_id,rule_code,rule_version,source,category,location,severity,status,
 blocking,message,suggestion,evidence_json,assigned_to,due_at_ms,closure_evidence,
 doctor_decision,doctor_reason,decided_by,decided_at_ms,created_at_ms,closed_at_ms,waiver_expires_at_ms
 FROM quality_defects`

func (s *Store) ListQualityDefects(
	ctx context.Context, encounterNo, documentID, status, actorID string, limit, offset int32,
) ([]*mra.QualityDefectDTO, error) {
	query := qualityDefectSelect + " WHERE 1=1"
	nowMS := s.now().UnixMilli()
	query += ` AND encounter_no IN (SELECT e.encounter_no FROM inpatient_encounters e
 JOIN inpatient_cases c ON c.case_no=e.case_no
 LEFT JOIN inpatient_staff_ward_assignments a ON a.ward_id=e.ward_id AND a.staff_id=?
 WHERE e.encounter_no=quality_defects.encounter_no AND (
   e.attending_doctor_id=? OR c.owner_doctor_id=? OR (
     a.assignment_id IS NOT NULL AND ` + accessCondition("a") + `
   )
))`
	args := []any{actorID, actorID, actorID, nowMS, nowMS}
	if encounterNo != "" {
		query += " AND encounter_no=?"
		args = append(args, encounterNo)
	}
	if documentID != "" {
		query += " AND document_id=?"
		args = append(args, documentID)
	}
	if status != "" {
		query += " AND status=?"
		args = append(args, status)
	}
	query += " ORDER BY created_at_ms DESC,defect_id DESC LIMIT ? OFFSET ?"
	args = append(args, limit, offset)
	var rows []qualityDefectRow
	if err := sqlx.SelectContext(ctx, s.db, &rows, query, args...); err != nil {
		return nil, err
	}
	out := make([]*mra.QualityDefectDTO, 0, len(rows))
	for _, row := range rows {
		item, err := row.dto()
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, nil
}

func (s *Store) SubmitDefectRemediation(
	ctx context.Context, defectID, evidence, reason, actorID, requestID string,
) (*mra.QualityDefectDTO, error) {
	now := s.now().UnixMilli()
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		var row qualityDefectRow
		if err := sqlx.GetContext(ctx, tx, &row,
			qualityDefectSelect+" WHERE defect_id=? FOR UPDATE", defectID); err != nil {
			return notFound(err)
		}
		if err := s.requireDefectAccess(ctx, tx, row.EncounterNo, actorID); err != nil {
			return err
		}
		if row.Status == "RESOLVED" || row.Status == "WAIVED" || row.Status == "DISMISSED" {
			return errno.ErrInvalidParam.WithMsg("defect is already closed")
		}
		if _, err := tx.ExecContext(ctx, `UPDATE quality_defects SET
 status='REMEDIATION_SUBMITTED',assigned_to=?,closure_evidence=? WHERE defect_id=?`,
			actorID, evidence, defectID); err != nil {
			return err
		}
		return s.audit(ctx, tx, actorID, "QUALITY_DEFECT_REMEDIATE", "quality_defect", defectID,
			requestID, map[string]any{"reason": reason}, now)
	})
	if err != nil {
		return nil, err
	}
	return s.GetQualityDefect(ctx, defectID)
}

func (s *Store) AdjudicateQualityDefect(
	ctx context.Context, defectID, decision, reason string, waiverExpiresAtMS int64,
	actorID, requestID string,
) (*mra.QualityDefectDTO, error) {
	now := s.now().UnixMilli()
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		var row qualityDefectRow
		if err := sqlx.GetContext(ctx, tx, &row,
			qualityDefectSelect+" WHERE defect_id=? FOR UPDATE", defectID); err != nil {
			return notFound(err)
		}
		if err := s.requireDefectAccess(ctx, tx, row.EncounterNo, actorID); err != nil {
			return err
		}
		if row.Source != "AI" {
			return errno.ErrInvalidParam.WithMsg("deterministic defects require correction and re-check")
		}
		if row.Status != "NEEDS_DOCTOR_DECISION" && row.Status != "OPEN" &&
			row.Status != "REMEDIATION_SUBMITTED" {
			return errno.ErrInvalidParam.WithMsg("defect is not awaiting doctor decision")
		}
		status := "OPEN"
		closedAt := int64(0)
		switch decision {
		case "CONFIRM":
		case "RESOLVE":
			if row.Status != "REMEDIATION_SUBMITTED" || !evidenceSatisfiesRule(row.ClosureEvidence) {
				return errno.ErrInvalidParam.WithMsg("AI defect resolution requires submitted remediation evidence")
			}
			status = "RESOLVED"
			closedAt = now
		case "DISMISS", "WAIVE":
			status = "DISMISSED"
			if decision == "WAIVE" {
				status = "WAIVED"
				if waiverExpiresAtMS <= now {
					return errno.ErrInvalidParam.WithMsg("waiver requires a future expiry")
				}
			}
			closedAt = now
		default:
			return errno.ErrInvalidParam.WithMsg("unsupported doctor decision")
		}
		if _, err := tx.ExecContext(ctx, `UPDATE quality_defects SET
 status=?,doctor_decision=?,doctor_reason=?,decided_by=?,decided_at_ms=?,closed_at_ms=?,
 waiver_expires_at_ms=? WHERE defect_id=?`, status, decision, reason, actorID, now,
			closedAt, waiverExpiresAtMS, defectID); err != nil {
			return err
		}
		if closedAt > 0 && row.Blocking && row.DocumentId != "" {
			remaining, err := s.blockingDefectCount(ctx, tx, row.EncounterNo, row.DocumentId)
			if err != nil {
				return err
			}
			if remaining == 0 {
				if _, err := tx.ExecContext(ctx, `UPDATE inpatient_documents SET
 status='READY_TO_SUBMIT',updated_at_ms=? WHERE document_id=?
 AND status IN ('QC_BLOCKED','READY_TO_SUBMIT')`, now, row.DocumentId); err != nil {
					return err
				}
			}
		}
		return s.audit(ctx, tx, actorID, "QUALITY_DEFECT_ADJUDICATE", "quality_defect", defectID,
			requestID, map[string]any{"decision": decision, "reason": reason}, now)
	})
	if err != nil {
		return nil, err
	}
	return s.GetQualityDefect(ctx, defectID)
}

func (s *Store) GetQualityDefect(ctx context.Context, defectID string) (*mra.QualityDefectDTO, error) {
	var row qualityDefectRow
	if err := s.db.GetContext(ctx, &row,
		qualityDefectSelect+" WHERE defect_id=?", defectID); err != nil {
		return nil, notFound(err)
	}
	return row.dto()
}

func (s *Store) requireDefectAccess(
	ctx context.Context, q sqlx.QueryerContext, encounterNo, actorID string,
) error {
	return requireEncounterAccess(ctx, q, actorID, encounterNo, s.now().UnixMilli())
}

func (s *Store) ClaimQualityAITask(ctx context.Context) (string, *engine.QualityInput, error) {
	var task struct {
		TaskID           string `db:"task_id"`
		RunID            string `db:"run_id"`
		EncounterNo      string `db:"encounter_no"`
		DocumentID       string `db:"document_id"`
		VersionID        string `db:"document_version_id"`
		SourceGeneration string `db:"source_generation_task_id"`
		Attempts         int32  `db:"attempts"`
		MaxAttempts      int32  `db:"max_attempts"`
	}
	now := s.now().UnixMilli()
	leaseUntil := now + 5*60*1000
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE quality_ai_tasks
 SET status='PENDING',lease_expires_at_ms=0,updated_at_ms=?,error_code='LEASE_RECOVERED',
 error_message='expired processing lease was reclaimed'
 WHERE status='PROCESSING' AND lease_expires_at_ms>0 AND lease_expires_at_ms<?
   AND attempts<max_attempts`, now, now); err != nil {
			return err
		}
		var exhausted []struct {
			TaskId string `db:"task_id"`
		}
		if err := sqlx.SelectContext(ctx, tx, &exhausted, `SELECT task_id FROM quality_ai_tasks
 WHERE status='PROCESSING' AND lease_expires_at_ms>0 AND lease_expires_at_ms<?
   AND attempts>=max_attempts FOR UPDATE`, now); err != nil {
			return err
		}
		for _, item := range exhausted {
			if err := s.deadLetter(ctx, tx, "QUALITY_AI", item.TaskId,
				"LEASE_EXHAUSTED", "processing lease expired after maximum attempts",
				map[string]any{"reason": "lease_exhausted"}, now); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE quality_ai_tasks
 SET status='FAILED',lease_expires_at_ms=0,error_code='LEASE_EXHAUSTED',
 error_message='processing lease expired after maximum attempts',completed_at_ms=?,updated_at_ms=?
 WHERE status='PROCESSING' AND lease_expires_at_ms>0 AND lease_expires_at_ms<?
   AND attempts>=max_attempts`, now, now, now); err != nil {
			return err
		}
		if err := tx.GetContext(ctx, &task, `SELECT task_id,run_id,encounter_no,document_id,
 document_version_id,source_generation_task_id,attempts,max_attempts FROM quality_ai_tasks
 WHERE status='PENDING' ORDER BY created_at_ms,task_id LIMIT 1 FOR UPDATE SKIP LOCKED`); err != nil {
			return err
		}
		input, err := s.loadQualityInput(
			ctx, tx, task.EncounterNo, task.DocumentID, "AI_QC", now,
		)
		if err != nil {
			return err
		}
		if err := s.pinQualityInputVersion(ctx, tx, input, task.DocumentID, task.VersionID); err != nil {
			return err
		}
		input.SourceTaskID = task.TaskID
		input.SourceGeneration = task.SourceGeneration
		result, err := tx.ExecContext(ctx, `UPDATE quality_ai_tasks SET
 status='PROCESSING',attempts=attempts+1,started_at_ms=?,updated_at_ms=?,lease_expires_at_ms=?,
 error_code='',error_message=''
 WHERE task_id=? AND status='PENDING'`, now, now, leaseUntil, task.TaskID)
		if err != nil {
			return err
		}
		if err := dbx.MustAffectOne(result); err != nil {
			return err
		}
		task.Attempts++
		return nil
	})
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil, nil
	}
	if err != nil {
		return "", nil, err
	}
	input, err := s.loadQualityInput(ctx, s.db, task.EncounterNo, task.DocumentID, "AI_QC", now)
	if err != nil {
		return "", nil, err
	}
	if err := s.pinQualityInputVersion(
		ctx, s.db, input, task.DocumentID, task.VersionID,
	); err != nil {
		return "", nil, err
	}
	input.SourceTaskID = task.TaskID
	input.SourceGeneration = task.SourceGeneration
	input.Attempt = task.Attempts
	return task.TaskID, input, nil
}

func (s *Store) pinQualityInputVersion(
	ctx context.Context,
	q sqlx.QueryerContext,
	input *engine.QualityInput,
	documentID, versionID string,
) error {
	if input == nil || documentID == "" || versionID == "" {
		return nil
	}
	row, err := getVersionBy(ctx, q, "version_id=?", versionID)
	if err != nil {
		return notFound(err)
	}
	version, err := s.documentVersionDTO(ctx, q, *row)
	if err != nil {
		return err
	}
	for index := range input.Documents {
		document := input.Documents[index].Document
		if document == nil || document.DocumentId != documentID {
			continue
		}
		document.CurrentVersion = row.VersionNo
		document.Current = version
		input.Documents[index].Version = version
		return nil
	}
	return errno.ErrNotFound
}

func (s *Store) CompleteQualityAITask(
	ctx context.Context, taskID string, attempt int32, result engine.QualityAIResult,
) (*mra.QualityRunDTO, error) {
	now := s.now().UnixMilli()
	var runID string
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		var task struct {
			RunID       string `db:"run_id"`
			EncounterNo string `db:"encounter_no"`
			DocumentID  string `db:"document_id"`
			VersionID   string `db:"document_version_id"`
			Status      string `db:"status"`
			Attempts    int32  `db:"attempts"`
		}
		if err := tx.GetContext(ctx, &task, `SELECT run_id,encounter_no,document_id,
 document_version_id,status,attempts FROM quality_ai_tasks WHERE task_id=? FOR UPDATE`, taskID); err != nil {
			return notFound(err)
		}
		if task.Status == "READY" {
			runID = task.RunID
			return nil
		}
		if task.Status != "PROCESSING" {
			return errno.ErrSessionBusy.WithMsg("quality task is not processing")
		}
		if task.Attempts != attempt {
			return errno.ErrSessionBusy.WithMsg("quality task lease was taken over")
		}
		blockers := 0
		for _, finding := range result.Findings {
			status := "OPEN"
			if finding.NeedsDoctorDecision {
				status = "NEEDS_DOCTOR_DECISION"
			}
			if finding.Blocking {
				blockers++
			}
			if err := s.insertQualityDefect(
				ctx, tx, newID("QDF_"), task.RunID, task.EncounterNo,
				task.DocumentID, task.VersionID, finding, status, now,
			); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE quality_ai_tasks SET
 status='READY',model_provider=?,model_name=?,completed_at_ms=?,updated_at_ms=?,
 lease_expires_at_ms=0 WHERE task_id=? AND attempts=?`, result.Provider, result.Model, now, now, taskID, attempt); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE quality_runs SET
 status='COMPLETE',ai_status='READY',blocker_count=blocker_count+?,
 defect_count=defect_count+?,completed_at_ms=? WHERE run_id=?`,
			blockers, len(result.Findings), now, task.RunID); err != nil {
			return err
		}
		if blockers > 0 {
			if _, err := tx.ExecContext(ctx, `UPDATE inpatient_documents SET
 status='QC_BLOCKED',updated_at_ms=? WHERE document_id=?
 AND status IN ('DRAFT','GENERATED','READY_TO_SUBMIT','QC_BLOCKED')`,
				now, task.DocumentID); err != nil {
				return err
			}
		}
		runID = task.RunID
		return s.audit(ctx, tx, "AI_QC", "QUALITY_AI_COMPLETE", "quality_run", task.RunID,
			taskID, map[string]any{"defects": len(result.Findings)}, now)
	})
	if err != nil {
		return nil, err
	}
	return s.getQualityRunUnscoped(ctx, runID)
}

func (s *Store) FailQualityAITask(
	ctx context.Context, taskID string, attempt int32, code, message string,
) (*mra.QualityRunDTO, error) {
	now := s.now().UnixMilli()
	var runID string
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		var task struct {
			RunID       string `db:"run_id"`
			Status      string `db:"status"`
			Attempts    int32  `db:"attempts"`
			MaxAttempts int32  `db:"max_attempts"`
			EncounterNo string `db:"encounter_no"`
			DocumentID  string `db:"document_id"`
			VersionID   string `db:"document_version_id"`
		}
		if err := sqlx.GetContext(ctx, tx, &task, `SELECT run_id,status,attempts,max_attempts,
 encounter_no,document_id,document_version_id FROM quality_ai_tasks
 WHERE task_id=? FOR UPDATE`, taskID); err != nil {
			return notFound(err)
		}
		runID = task.RunID
		if task.Status == "READY" || task.Status == "FAILED" {
			return nil
		}
		if task.Status != "PROCESSING" || task.Attempts != attempt {
			return errno.ErrSessionBusy.WithMsg("quality task lease was taken over")
		}
		retry := generationRetryable(code) && task.Attempts < task.MaxAttempts
		if retry {
			if _, err := tx.ExecContext(ctx, `UPDATE quality_ai_tasks SET
 status='PENDING',error_code=?,error_message=?,completed_at_ms=0,updated_at_ms=?,
 lease_expires_at_ms=0 WHERE task_id=?`, code, message, now, taskID); err != nil {
				return err
			}
			_, err := tx.ExecContext(ctx, `UPDATE quality_runs SET ai_status='PENDING' WHERE run_id=?`, runID)
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE quality_ai_tasks SET
 status='FAILED',error_code=?,error_message=?,completed_at_ms=?,updated_at_ms=?,
 lease_expires_at_ms=0
 WHERE task_id=?`, code, message, now, now, taskID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE quality_runs SET
 ai_status='FAILED',status='DETERMINISTIC_COMPLETE',completed_at_ms=? WHERE run_id=?`,
			now, runID); err != nil {
			return err
		}
		if err := s.deadLetter(ctx, tx, "QUALITY_AI", taskID, code, message,
			map[string]any{"attempts": task.Attempts, "encounter_no": task.EncounterNo,
				"document_id": task.DocumentID, "version_id": task.VersionID}, now); err != nil {
			return err
		}
		return s.audit(ctx, tx, "AI_QC", "QUALITY_AI_FAILED", "quality_ai_task",
			taskID, taskID, map[string]any{"error_code": code}, now)
	})
	if err != nil {
		return nil, err
	}
	return s.getQualityRunUnscoped(ctx, runID)
}

func (s *Store) blockingDefectCount(
	ctx context.Context,
	q sqlx.QueryerContext,
	encounterNo, documentID string,
) (int, error) {
	query := `SELECT COUNT(*) FROM quality_defects WHERE encounter_no=?
 AND blocking=1 AND (
   status IN ('OPEN','NEEDS_DOCTOR_DECISION','REMEDIATION_SUBMITTED')
   OR (status='WAIVED' AND waiver_expires_at_ms>0 AND waiver_expires_at_ms<=?)
 )`
	args := []any{encounterNo, s.now().UnixMilli()}
	if documentID != "" {
		query += " AND document_id=?"
		args = append(args, documentID)
	}
	var count int
	err := sqlx.GetContext(ctx, q, &count, query, args...)
	return count, err
}

func evidenceSatisfiesRule(evidence string) bool {
	return strings.TrimSpace(evidence) != ""
}

func validateDocumentQualityGate(
	ctx context.Context,
	q sqlx.QueryerContext,
	documentID, versionID, sourceType string,
) error {
	var latest struct {
		DeterministicStatus string `db:"deterministic_status"`
		AiStatus            string `db:"ai_status"`
	}
	err := sqlx.GetContext(ctx, q, &latest, `SELECT deterministic_status,ai_status
 FROM quality_runs WHERE document_id=? AND document_version_id=?
 ORDER BY created_at_ms DESC,run_id DESC LIMIT 1`, documentID, versionID)
	if errors.Is(err, sql.ErrNoRows) {
		return errno.ErrInvalidParam.WithMsg("current document version has not passed quality control")
	}
	if err != nil {
		return err
	}
	if latest.DeterministicStatus != "PASS" {
		return errno.ErrInvalidParam.WithMsg("deterministic quality control has not passed")
	}
	if sourceType == "AI" {
		if latest.AiStatus != "READY" {
			return errno.ErrInvalidParam.WithMsg("AI-generated content requires completed AI quality control")
		}
	}
	return nil
}

func validateEncounterQualityGate(
	ctx context.Context, q sqlx.QueryerContext, encounterNo string,
) error {
	var status string
	err := sqlx.GetContext(ctx, q, &status, `SELECT deterministic_status FROM quality_runs
 WHERE encounter_no=? AND document_id='' ORDER BY created_at_ms DESC,run_id DESC LIMIT 1`, encounterNo)
	if errors.Is(err, sql.ErrNoRows) {
		return errno.ErrInvalidParam.WithMsg("encounter completeness quality control is required")
	}
	if err != nil {
		return err
	}
	if status != "PASS" {
		return errno.ErrInvalidParam.WithMsg("encounter completeness quality control has not passed")
	}
	return nil
}
