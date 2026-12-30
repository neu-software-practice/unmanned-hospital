package dal

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/jmoiron/sqlx"
	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/dbx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordassistant/engine"
)

type generationTaskRow struct {
	TaskId              string `db:"task_id"`
	EncounterNo         string `db:"encounter_no"`
	DocumentId          string `db:"document_id"`
	CreateNewDocument   bool   `db:"create_new_document"`
	BaseDocumentVersion int32  `db:"base_document_version"`
	DocType             string `db:"doc_type"`
	TemplateId          string `db:"template_id"`
	TemplateVersion     int32  `db:"template_version"`
	PromptVersion       string `db:"prompt_version"`
	Status              string `db:"status"`
	RequestedBy         string `db:"requested_by"`
	ModelProvider       string `db:"model_provider"`
	ModelName           string `db:"model_name"`
	ErrorCode           string `db:"error_code"`
	ErrorMessage        string `db:"error_message"`
	ResultDocumentId    string `db:"result_document_id"`
	ResultVersionId     string `db:"result_version_id"`
	CreatedAtMs         int64  `db:"created_at_ms"`
	StartedAtMs         int64  `db:"started_at_ms"`
	CompletedAtMs       int64  `db:"completed_at_ms"`
	UpdatedAtMs         int64  `db:"updated_at_ms"`
	Attempts            int32  `db:"attempts"`
	MaxAttempts         int32  `db:"max_attempts"`
	LeaseExpiresAtMs    int64  `db:"lease_expires_at_ms"`
}

func (r generationTaskRow) dto() *mra.DocumentGenerationTaskDTO {
	return &mra.DocumentGenerationTaskDTO{
		TaskId:              r.TaskId,
		EncounterNo:         r.EncounterNo,
		DocumentId:          r.DocumentId,
		BaseDocumentVersion: r.BaseDocumentVersion,
		DocType:             r.DocType,
		TemplateId:          r.TemplateId,
		TemplateVersion:     r.TemplateVersion,
		Status:              r.Status,
		PromptVersion:       r.PromptVersion,
		ModelProvider:       r.ModelProvider,
		ModelName:           r.ModelName,
		ErrorCode:           r.ErrorCode,
		ErrorMessage:        r.ErrorMessage,
		ResultDocumentId:    r.ResultDocumentId,
		ResultVersionId:     r.ResultVersionId,
		RequestedBy:         r.RequestedBy,
		CreatedAtMs:         r.CreatedAtMs,
		StartedAtMs:         r.StartedAtMs,
		CompletedAtMs:       r.CompletedAtMs,
	}
}

const generationTaskSelect = `SELECT task_id,encounter_no,document_id,create_new_document,
 base_document_version,doc_type,template_id,template_version,prompt_version,status,requested_by,
 model_provider,model_name,error_code,error_message,result_document_id,result_version_id,
 created_at_ms,started_at_ms,completed_at_ms,updated_at_ms,attempts,max_attempts,lease_expires_at_ms
 FROM document_generation_tasks`

func getGenerationTaskBy(
	ctx context.Context, q sqlx.QueryerContext, where string, arg any, lock bool,
) (*generationTaskRow, error) {
	query := generationTaskSelect + " WHERE " + where
	if lock {
		query += " FOR UPDATE"
	}
	var row generationTaskRow
	if err := sqlx.GetContext(ctx, q, &row, query, arg); err != nil {
		return nil, err
	}
	return &row, nil
}

func (s *Store) generationTaskByRequest(
	ctx context.Context, requestID string,
) (*mra.DocumentGenerationTaskDTO, error) {
	var row generationTaskRow
	if err := s.db.GetContext(ctx, &row,
		generationTaskSelect+" WHERE request_id=?", requestID); err != nil {
		return nil, notFound(err)
	}
	return row.dto(), nil
}

func (s *Store) CreateGenerationTask(
	ctx context.Context,
	item *mra.DocumentGenerationTaskDTO,
	clinicianNotes, requestID string,
	createNewDocument bool,
) (*mra.DocumentGenerationTaskDTO, error) {
	if existing, err := s.generationTaskByRequest(ctx, requestID); err == nil {
		if existing.EncounterNo != item.EncounterNo || existing.DocType != item.DocType {
			return nil, errno.ErrSessionBusy.WithMsg("request id already belongs to another generation task")
		}
		return existing, nil
	} else if !errors.Is(err, errno.ErrNotFound) {
		return nil, err
	}
	now := s.now().UnixMilli()
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		var encounter struct {
			CaseNo     string `db:"case_no"`
			Status     string `db:"status"`
			Department string `db:"department"`
		}
		if err := tx.GetContext(ctx, &encounter, `SELECT case_no,status,department
 FROM inpatient_encounters WHERE encounter_no=?`, item.EncounterNo); err != nil {
			return notFound(err)
		}
		if encounter.Status == "ARCHIVED" {
			return errno.ErrInvalidParam.WithMsg("encounter is closed")
		}
		var templateID string
		var templateVersion int32
		if item.DocumentId != "" {
			document, err := getDocumentBy(ctx, tx, "document_id=?", item.DocumentId, true)
			if err != nil {
				return notFound(err)
			}
			if document.EncounterNo != item.EncounterNo || document.DocType != item.DocType ||
				int64(document.CurrentVersion) != int64(item.BaseDocumentVersion) {
				return errno.ErrInvalidParam.WithMsg("document generation target changed")
			}
			switch document.Status {
			case "DRAFT", "GENERATED", "QC_BLOCKED", "READY_TO_SUBMIT", "SIGNED":
			default:
				return errno.ErrInvalidParam.WithMsg("only draft, generated or signed documents can be edited by AI")
			}
			if encounter.Status == "DISCHARGED" && document.Status != "SIGNED" {
				return errno.ErrInvalidParam.WithMsg("encounter is closed")
			}
			var inFlight int
			if err := tx.GetContext(ctx, &inFlight, `SELECT COUNT(*) FROM document_generation_tasks
 WHERE document_id=? AND status IN ('PENDING','PROCESSING')`, item.DocumentId); err != nil {
				return err
			}
			if inFlight > 0 {
				return errno.ErrSessionBusy.WithMsg("document already has an in-flight AI generation task")
			}
			templateID, templateVersion = document.TemplateId, document.TemplateVersion
		} else {
			if encounter.Status == "DISCHARGED" {
				return errno.ErrInvalidParam.WithMsg("encounter is closed")
			}
			var inFlight int
			if err := tx.GetContext(ctx, &inFlight, `SELECT COUNT(*) FROM document_generation_tasks
 WHERE document_id='' AND encounter_no=? AND doc_type=? AND status IN ('PENDING','PROCESSING')`,
				item.EncounterNo, item.DocType); err != nil {
				return err
			}
			if inFlight > 0 {
				return errno.ErrSessionBusy.WithMsg("document already has an in-flight AI generation task")
			}
			template, err := latestTemplate(ctx, tx, item.DocType, encounter.Department, false)
			if err != nil {
				return notFound(err)
			}
			templateID, templateVersion = template.TemplateId, template.Version
		}
		createNew := createNewDocument && item.DocumentId == ""
		_, err := tx.ExecContext(ctx, `INSERT INTO document_generation_tasks
 (task_id,encounter_no,document_id,create_new_document,base_document_version,doc_type,template_id,template_version,
 clinician_notes,prompt_version,status,requested_by,request_id,model_provider,model_name,error_code,
 error_message,result_document_id,result_version_id,attempts,created_at_ms,started_at_ms,completed_at_ms,updated_at_ms)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,0,?,0,0,?)`,
			item.TaskId, item.EncounterNo, item.DocumentId, createNew,
			item.BaseDocumentVersion, item.DocType,
			templateID, templateVersion, clinicianNotes, item.PromptVersion, "PENDING", item.RequestedBy,
			requestID, item.ModelProvider, item.ModelName, "", "", "", "", item.CreatedAtMs,
			item.CreatedAtMs)
		if err != nil {
			return duplicateConflict(err, "generation request already exists")
		}
		return s.audit(
			ctx, tx, item.RequestedBy, "DOCUMENT_GENERATION_REQUEST", "document_generation_task",
			item.TaskId, requestID,
			map[string]any{"encounter_no": item.EncounterNo, "doc_type": item.DocType, "prompt_version": item.PromptVersion},
			now,
		)
	})
	if err != nil {
		return nil, err
	}
	return s.GetGenerationTask(ctx, item.TaskId)
}

func (s *Store) GetGenerationTask(
	ctx context.Context, taskID string,
) (*mra.DocumentGenerationTaskDTO, error) {
	row, err := getGenerationTaskBy(ctx, s.db, "task_id=?", taskID, false)
	if err != nil {
		return nil, notFound(err)
	}
	return row.dto(), nil
}

func (s *Store) ClaimGenerationTask(
	ctx context.Context,
) (*mra.DocumentGenerationTaskDTO, *engine.GenerationInput, error) {
	var claimed *generationTaskRow
	var input *engine.GenerationInput
	now := s.now().UnixMilli()
	leaseUntil := now + 5*60*1000
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE document_generation_tasks
 SET status='PENDING',lease_expires_at_ms=0,updated_at_ms=?,error_code='LEASE_RECOVERED',
 error_message='expired processing lease was reclaimed'
 WHERE status='PROCESSING' AND lease_expires_at_ms>0 AND lease_expires_at_ms<?
   AND attempts<max_attempts`, now, now); err != nil {
			return err
		}
		var exhausted []struct {
			TaskId string `db:"task_id"`
		}
		if err := sqlx.SelectContext(ctx, tx, &exhausted, `SELECT task_id FROM document_generation_tasks
 WHERE status='PROCESSING' AND lease_expires_at_ms>0 AND lease_expires_at_ms<?
   AND attempts>=max_attempts FOR UPDATE`, now); err != nil {
			return err
		}
		for _, item := range exhausted {
			if err := s.deadLetter(ctx, tx, "DOCUMENT_GENERATION", item.TaskId,
				"LEASE_EXHAUSTED", "processing lease expired after maximum attempts",
				map[string]any{"reason": "lease_exhausted"}, now); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE document_generation_tasks
 SET status='FAILED',lease_expires_at_ms=0,error_code='LEASE_EXHAUSTED',
 error_message='processing lease expired after maximum attempts',completed_at_ms=?,updated_at_ms=?
 WHERE status='PROCESSING' AND lease_expires_at_ms>0 AND lease_expires_at_ms<?
   AND attempts>=max_attempts`, now, now, now); err != nil {
			return err
		}
		var row generationTaskRow
		err := tx.GetContext(ctx, &row, generationTaskSelect+`
 WHERE status='PENDING' ORDER BY created_at_ms,task_id LIMIT 1 FOR UPDATE SKIP LOCKED`)
		if errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE document_generation_tasks
 SET status='PROCESSING',attempts=attempts+1,started_at_ms=?,updated_at_ms=?,
 lease_expires_at_ms=?,error_code='',error_message='' WHERE task_id=? AND status='PENDING'`,
			now, now, leaseUntil, row.TaskId); err != nil {
			return err
		}
		var notes string
		if err := tx.GetContext(ctx, &notes,
			"SELECT clinician_notes FROM document_generation_tasks WHERE task_id=?", row.TaskId); err != nil {
			return err
		}
		encounterRow, err := getEncounterBy(ctx, tx, "encounter_no=?", row.EncounterNo, false)
		if err != nil {
			return err
		}
		caseRow, err := getCaseBy(ctx, tx, "case_no=?", encounterRow.CaseNo, false)
		if err != nil {
			return err
		}
		caseItem, err := caseRow.dto()
		if err != nil {
			return err
		}
		var template templateRow
		if err := tx.GetContext(ctx, &template, templateSelect+" WHERE template_id=? AND version=?",
			row.TemplateId, row.TemplateVersion); err != nil {
			return err
		}
		templateDTO, err := template.dto()
		if err != nil {
			return err
		}
		row.Status = "PROCESSING"
		row.StartedAtMs = now
		row.Attempts++
		row.LeaseExpiresAtMs = leaseUntil
		claimed = &row
		input = &engine.GenerationInput{
			DocType:        row.DocType,
			Template:       templateDTO.Sections,
			CaseProfile:    caseItem.Profile,
			FieldStates:    caseItem.FieldStates,
			Encounter:      encounterRow.dto(),
			ClinicianNotes: notes,
			NowMS:          now,
			Attempt:        row.Attempts,
		}
		return nil
	})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	return claimed.dto(), input, nil
}

func (s *Store) CompleteGenerationTask(
	ctx context.Context,
	taskID string,
	attempt int32,
	result engine.DraftResult,
) (*mra.DocumentGenerationTaskDTO, error) {
	now := s.now().UnixMilli()
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		task, err := getGenerationTaskBy(ctx, tx, "task_id=?", taskID, true)
		if err != nil {
			return notFound(err)
		}
		if task.Status != "PROCESSING" {
			return errno.ErrInvalidParam.WithMsg("generation task is not processing")
		}
		if task.Attempts != attempt {
			return errno.ErrSessionBusy.WithMsg("generation task lease was taken over")
		}
		if result.PromptVersion != task.PromptVersion ||
			len(result.Draft.Sections) == 0 ||
			result.Model == "" {
			return s.failGenerationInTx(
				ctx, tx, task, "INVALID_MODEL_OUTPUT",
				"generation result does not match the task prompt or required metadata",
				now, result,
			)
		}
		documentID := task.DocumentId
		versionNo := int32(1)
		revisionOfVersion := int32(0)
		versionReason := "AI 文书生成任务 " + task.TaskId
		if documentID == "" {
			sequenceNo := int32(1)
			if task.CreateNewDocument {
				if err := tx.GetContext(ctx, &sequenceNo, `SELECT COALESCE(MAX(sequence_no),0)+1
 FROM inpatient_documents WHERE encounter_no=? AND doc_type=?`,
					task.EncounterNo, task.DocType); err != nil {
					return err
				}
			} else {
				existing, getErr := getDocumentByArgs(
					ctx, tx, "encounter_no=? AND doc_type=?", true, task.EncounterNo, task.DocType,
				)
				if getErr == nil && existing != nil {
					return s.failGenerationInTx(ctx, tx, task, "VERSION_CONFLICT", "document was created while generation was running", now, result)
				}
				if getErr != nil && !errors.Is(getErr, sql.ErrNoRows) {
					return getErr
				}
			}
			documentID = newID("DOC_")
			if _, err := tx.ExecContext(ctx, `INSERT INTO inpatient_documents
 (document_id,encounter_no,case_no,patient_id,doc_type,sequence_no,occurred_at_ms,title,template_id,template_version,
 current_version,status,created_by,request_id,created_at_ms,updated_at_ms)
 VALUES(?,?,?,?,?,?,?,?,?,?,1,'GENERATED',?,?,?,?)`,
				documentID, task.EncounterNo, "", "", task.DocType, sequenceNo, now,
				generatedDocumentTitle(task.DocType),
				task.TemplateId, task.TemplateVersion, task.RequestedBy, "GEN:"+task.TaskId, now, now); err != nil {
				return err
			}
			var encounterCase struct {
				CaseNo    string `db:"case_no"`
				PatientId string `db:"patient_id"`
			}
			if err := tx.GetContext(ctx, &encounterCase, `SELECT case_no,patient_id
 FROM inpatient_encounters WHERE encounter_no=?`, task.EncounterNo); err != nil {
				return notFound(err)
			}
			if _, err := tx.ExecContext(ctx, `UPDATE inpatient_documents SET case_no=?,patient_id=?
 WHERE document_id=?`, encounterCase.CaseNo, encounterCase.PatientId, documentID); err != nil {
				return err
			}
		} else {
			document, err := getDocumentBy(ctx, tx, "document_id=?", documentID, true)
			if err != nil {
				return notFound(err)
			}
			if document.CurrentVersion != task.BaseDocumentVersion ||
				document.EncounterNo != task.EncounterNo ||
				document.DocType != task.DocType {
				return s.failGenerationInTx(ctx, tx, task, "VERSION_CONFLICT", "document changed while generation was running", now, result)
			}
			currentVersion, versionErr := getVersionBy(
				ctx, tx, "document_id=? AND version_no=?",
				documentID, document.CurrentVersion,
			)
			if versionErr != nil {
				if errors.Is(versionErr, sql.ErrNoRows) {
					return s.failGenerationInTx(ctx, tx, task, "VERSION_CONFLICT", "document version changed while generation was running", now, result)
				}
				return versionErr
			}
			switch document.Status {
			case "SIGNED":
				if !currentVersion.Signed {
					return s.failGenerationInTx(ctx, tx, task, "VERSION_CONFLICT", "signed document version changed while generation was running", now, result)
				}
				revisionOfVersion = document.CurrentVersion
				versionReason = fmt.Sprintf(
					"AI 修订生成任务 %s（基于已签署第 %d 版）",
					task.TaskId, document.CurrentVersion,
				)
			case "DRAFT", "GENERATED", "QC_BLOCKED", "READY_TO_SUBMIT":
				if currentVersion.Signed || currentVersion.SignatureId != "" ||
					currentVersion.SignedAtMs > 0 {
					return s.failGenerationInTx(ctx, tx, task, "VERSION_CONFLICT", "signed document state changed while generation was running", now, result)
				}
			default:
				return s.failGenerationInTx(ctx, tx, task, "VERSION_CONFLICT", "document changed while generation was running", now, result)
			}
			versionNo = document.CurrentVersion + 1
		}
		if err := s.insertDocumentVersion(
			ctx, tx, documentID, versionNo, result.Draft.Sections, result.Draft.Narrative,
			"AI", "AI_DOCUMENT_ASSISTANT", result.Provider, result.Model, result.PromptVersion,
			task.TaskId, revisionOfVersion, versionReason, result.Draft.Citations, now,
		); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE inpatient_documents SET
 current_version=?,status='GENERATED',updated_at_ms=? WHERE document_id=?`,
			versionNo, now, documentID); err != nil {
			return err
		}
		var versionID string
		if err := tx.GetContext(ctx, &versionID, `SELECT version_id FROM document_versions
 WHERE document_id=? AND version_no=?`, documentID, versionNo); err != nil {
			return err
		}
		outputJSON, err := jsonValue(result.Draft)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE document_generation_tasks SET
 status='READY',model_provider=?,model_name=?,output_json=?,result_document_id=?,result_version_id=?,
 completed_at_ms=?,updated_at_ms=?,lease_expires_at_ms=0 WHERE task_id=? AND attempts=?`,
			result.Provider, result.Model, outputJSON, documentID, versionID, now, now, taskID, attempt); err != nil {
			return err
		}
		if err := s.event(
			ctx, tx, task.EncounterNo, "DOCUMENT_AI_GENERATED",
			map[string]any{
				"document_id": documentID, "version_id": versionID, "task_id": taskID,
				"prompt_version": result.PromptVersion, "revision_of_version": revisionOfVersion,
			},
			now, now, "AI_DOCUMENT_ASSISTANT", "GEN:"+taskID,
		); err != nil {
			return err
		}
		return s.audit(
			ctx, tx, "AI_DOCUMENT_ASSISTANT", "DOCUMENT_AI_GENERATED", "document", documentID,
			"GEN:"+taskID, map[string]any{
				"task_id": taskID, "version": versionNo, "model": result.Model,
				"revision_of_version": revisionOfVersion,
			}, now,
		)
	})
	if err != nil {
		return nil, err
	}
	return s.GetGenerationTask(ctx, taskID)
}

func (s *Store) failGenerationInTx(
	ctx context.Context,
	tx *sqlx.Tx,
	task *generationTaskRow,
	code, message string,
	now int64,
	result engine.DraftResult,
) error {
	outputJSON, _ := jsonValue(result.Draft)
	if _, err := tx.ExecContext(ctx, `UPDATE document_generation_tasks SET
 status='FAILED',output_json=?,error_code=?,error_message=?,completed_at_ms=?,updated_at_ms=?,
 lease_expires_at_ms=0
 WHERE task_id=?`, outputJSON, code, message, now, now, task.TaskId); err != nil {
		return err
	}
	if err := s.deadLetter(ctx, tx, "DOCUMENT_GENERATION", task.TaskId, code, message,
		map[string]any{"doc_type": task.DocType, "encounter_no": task.EncounterNo, "attempts": task.Attempts}, now); err != nil {
		return err
	}
	return s.audit(
		ctx, tx, "AI_DOCUMENT_ASSISTANT", "DOCUMENT_GENERATION_FAILED", "document_generation_task",
		task.TaskId, "GEN:"+task.TaskId, map[string]any{"error_code": code}, now,
	)
}

func (s *Store) FailGenerationTask(
	ctx context.Context,
	taskID string, attempt int32, code, message string,
) (*mra.DocumentGenerationTaskDTO, error) {
	now := s.now().UnixMilli()
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		task, err := getGenerationTaskBy(ctx, tx, "task_id=?", taskID, true)
		if err != nil {
			return notFound(err)
		}
		if task.Status == "READY" || task.Status == "FAILED" {
			return nil
		}
		if task.Attempts != attempt {
			return errno.ErrSessionBusy.WithMsg("generation task lease was taken over")
		}
		retry := generationRetryable(code) && task.Attempts < task.MaxAttempts
		if retry {
			_, err := tx.ExecContext(ctx, `UPDATE document_generation_tasks SET
 status='PENDING',error_code=?,error_message=?,completed_at_ms=0,updated_at_ms=?,lease_expires_at_ms=0
 WHERE task_id=?`, code, message, now, taskID)
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE document_generation_tasks SET
 status='FAILED',error_code=?,error_message=?,completed_at_ms=?,updated_at_ms=?,
 lease_expires_at_ms=0 WHERE task_id=?`,
			code, message, now, now, taskID); err != nil {
			return err
		}
		if err := s.deadLetter(ctx, tx, "DOCUMENT_GENERATION", taskID, code, message,
			map[string]any{"attempts": task.Attempts, "encounter_no": task.EncounterNo}, now); err != nil {
			return err
		}
		return s.audit(
			ctx, tx, "AI_DOCUMENT_ASSISTANT", "DOCUMENT_GENERATION_FAILED", "document_generation_task",
			taskID, "GEN:"+taskID, map[string]any{"error_code": code}, now,
		)
	})
	if err != nil {
		return nil, err
	}
	return s.GetGenerationTask(ctx, taskID)
}

func generationRetryable(code string) bool {
	switch code {
	case "MODEL_RATE_LIMITED", "MODEL_TIMEOUT", "MODEL_FAILED":
		return true
	default:
		return false
	}
}

func generatedDocumentTitle(docType string) string {
	switch docType {
	case "FIRST_PROGRESS_NOTE":
		return "首次病程记录"
	case "DAILY_PROGRESS_NOTE":
		return "日常病程记录"
	case "DISCHARGE_SUMMARY":
		return "出院小结"
	case "NURSING_RECORD":
		return "护理记录"
	case "HANDOVER_RECORD":
		return "交接班记录"
	case "RESCUE_RECORD":
		return "抢救记录"
	default:
		return "入院记录"
	}
}
