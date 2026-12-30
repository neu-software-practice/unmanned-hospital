package dal

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"sort"
	"strconv"
	"strings"

	"github.com/jmoiron/sqlx"
	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/dbx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type templateRow struct {
	TemplateId          string `db:"template_id"`
	DocType             string `db:"doc_type"`
	Name                string `db:"name"`
	StandardProfile     string `db:"standard_profile"`
	Version             int32  `db:"version"`
	SectionsJSON        []byte `db:"sections_json"`
	DefaultSectionsJSON []byte `db:"default_sections_json"`
	DueMinutes          int32  `db:"due_minutes"`
	Published           bool   `db:"published"`
	CreatedAtMs         int64  `db:"created_at_ms"`
}

func (r templateRow) dto() (*mra.DocumentTemplateDTO, error) {
	sections, err := decodeJSON[[]string](r.SectionsJSON)
	if err != nil {
		return nil, err
	}
	if sections == nil {
		sections = []string{}
	}
	return &mra.DocumentTemplateDTO{
		TemplateId:      r.TemplateId,
		DocType:         r.DocType,
		Name:            r.Name,
		StandardProfile: r.StandardProfile,
		Version:         r.Version,
		Sections:        sections,
		DueMinutes:      r.DueMinutes,
		Published:       r.Published,
		CreatedAtMs:     r.CreatedAtMs,
	}, nil
}

const templateSelect = `SELECT template_id,doc_type,name,standard_profile,version,sections_json,
 default_sections_json,due_minutes,published,created_at_ms FROM document_templates`

func (s *Store) templateByRequest(ctx context.Context, requestID string) (*mra.DocumentTemplateDTO, error) {
	var row templateRow
	if err := s.db.GetContext(ctx, &row, templateSelect+" WHERE request_id=?", requestID); err != nil {
		return nil, notFound(err)
	}
	return row.dto()
}

func (s *Store) CreateDocumentTemplate(
	ctx context.Context,
	item *mra.DocumentTemplateDTO,
	actorID, requestID string,
) (*mra.DocumentTemplateDTO, error) {
	if existing, err := s.templateByRequest(ctx, requestID); err == nil {
		return existing, nil
	} else if !errors.Is(err, errno.ErrNotFound) {
		return nil, err
	}
	sectionsJSON, err := jsonValue(item.Sections)
	if err != nil {
		return nil, err
	}
	err = dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		var latest int32
		err := tx.GetContext(ctx, &latest, `SELECT version FROM document_templates
 WHERE doc_type=? ORDER BY version DESC LIMIT 1 FOR UPDATE`, item.DocType)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		next := latest + 1
		result, err := tx.ExecContext(ctx, `INSERT INTO document_templates
 (template_id,doc_type,name,standard_profile,version,sections_json,due_minutes,published,request_id,created_at_ms)
 VALUES(?,?,?,?,?,?,?,?,?,?)`,
			item.TemplateId, item.DocType, item.Name, item.StandardProfile, next,
			sectionsJSON, item.DueMinutes, item.Published, requestID, item.CreatedAtMs)
		if err != nil {
			return duplicateConflict(err, "document template already exists")
		}
		if err := dbx.MustAffectOne(result); err != nil {
			return err
		}
		return s.audit(
			ctx, tx, actorID, "DOCUMENT_TEMPLATE_CREATE", "document_template", item.TemplateId,
			requestID, map[string]any{"doc_type": item.DocType, "version": next}, item.CreatedAtMs,
		)
	})
	if err != nil {
		if errno.CodeOf(err) == errno.ErrSessionBusy.Code {
			if existing, getErr := s.templateByRequest(ctx, requestID); getErr == nil {
				return existing, nil
			}
		}
		return nil, err
	}
	var row templateRow
	if err := s.db.GetContext(ctx, &row, templateSelect+" WHERE template_id=?", item.TemplateId); err != nil {
		return nil, err
	}
	return row.dto()
}

func (s *Store) ListDocumentTemplates(
	ctx context.Context, docType string, limit, offset int32,
) ([]*mra.DocumentTemplateDTO, error) {
	query := templateSelect + " WHERE published=1"
	args := []any{}
	if docType != "" {
		query += " AND doc_type=?"
		args = append(args, docType)
	}
	query += " ORDER BY doc_type,version DESC LIMIT ? OFFSET ?"
	args = append(args, limit, offset)
	var rows []templateRow
	if err := sqlx.SelectContext(ctx, s.db, &rows, query, args...); err != nil {
		return nil, err
	}
	out := make([]*mra.DocumentTemplateDTO, 0, len(rows))
	for _, row := range rows {
		item, err := row.dto()
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, nil
}

func (s *Store) SetDocumentTemplatePublished(
	ctx context.Context, templateID string, published bool,
	reason, actorID, requestID string,
) (*mra.DocumentTemplateDTO, error) {
	nowMS := s.now().UnixMilli()
	var row templateRow
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		if err := tx.GetContext(ctx, &row,
			templateSelect+" WHERE template_id=? FOR UPDATE", templateID); err != nil {
			return notFound(err)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE document_templates SET published=?
 WHERE template_id=?`, published, templateID); err != nil {
			return err
		}
		row.Published = published
		return s.audit(ctx, tx, actorID, "DOCUMENT_TEMPLATE_PUBLISH", "document_template",
			templateID, requestID,
			map[string]any{"published": published, "reason": reason}, nowMS)
	})
	if err != nil {
		return nil, err
	}
	return row.dto()
}

func (s *Store) RollbackDocumentTemplate(
	ctx context.Context, docType string, targetVersion int32,
	reason, actorID, requestID string,
) (*mra.DocumentTemplateDTO, error) {
	nowMS := s.now().UnixMilli()
	var target templateRow
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		if err := tx.GetContext(ctx, &target,
			templateSelect+" WHERE doc_type=? AND version=? FOR UPDATE",
			docType, targetVersion); err != nil {
			return notFound(err)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE document_templates SET
 published=IF(version=?,1,0) WHERE doc_type=?`, targetVersion, docType); err != nil {
			return err
		}
		target.Published = true
		return s.audit(ctx, tx, actorID, "DOCUMENT_TEMPLATE_ROLLBACK", "document_template",
			target.TemplateId, requestID,
			map[string]any{"doc_type": docType, "target_version": targetVersion, "reason": reason}, nowMS)
	})
	if err != nil {
		return nil, err
	}
	return target.dto()
}

func latestTemplate(
	ctx context.Context, q sqlx.QueryerContext, docType, department string, lock bool,
) (*templateRow, error) {
	query := templateSelect + ` WHERE doc_type=? AND published=1
 AND (department_name='' OR department_name=?)
 ORDER BY CASE WHEN department_name=? THEN 0 ELSE 1 END,version DESC LIMIT 1`
	if lock {
		query += " FOR UPDATE"
	}
	var row templateRow
	if err := sqlx.GetContext(ctx, q, &row, query, docType, department, department); err != nil {
		return nil, err
	}
	return &row, nil
}

func insertDeadlinesForEncounter(
	ctx context.Context,
	tx *sqlx.Tx,
	encounterNo string,
	admittedAtMS, recordedAtMS, nowMS int64,
) error {
	templates, err := deadlineTemplatesForAdmission(ctx, tx)
	if err != nil {
		return err
	}
	base := admittedAtMS
	if base <= 0 || base > nowMS {
		base = nowMS
	}
	items := make([]deadlineRow, 0, len(templates))
	for _, template := range templates {
		due := base + int64(template.minutes)*60_000
		items = append(items, deadlineRow{
			DeadlineId:      newID("DL_"),
			EncounterNo:     encounterNo,
			DocType:         template.docType,
			TemplateId:      template.templateID,
			TemplateVersion: template.version,
			DueAtMs:         due,
			Status:          "PENDING",
			CreatedAtMs:     nowMS,
		})
	}
	raw, err := jsonValue(items)
	if err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `UPDATE inpatient_encounters
 SET document_deadlines_json=? WHERE encounter_no=?`, raw, encounterNo)
	if err != nil {
		return err
	}
	return dbx.MustAffectOne(result)
}

type deadlineTemplate struct {
	templateID, docType string
	version, minutes    int32
}

func deadlineTemplatesForAdmission(
	ctx context.Context, tx *sqlx.Tx,
) ([]deadlineTemplate, error) {
	rows, err := tx.QueryxContext(ctx, `SELECT t.template_id,t.doc_type,t.version,t.due_minutes
 FROM document_templates t
 JOIN (
   SELECT doc_type,MAX(version) AS version
   FROM document_templates WHERE published=1 AND due_minutes>0
   GROUP BY doc_type
 ) latest ON latest.doc_type=t.doc_type AND latest.version=t.version
 WHERE t.published=1 AND t.due_minutes>0`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	templates := make([]deadlineTemplate, 0, 2)
	for rows.Next() {
		var item deadlineTemplate
		if err := rows.Scan(&item.templateID, &item.docType, &item.version, &item.minutes); err != nil {
			return nil, err
		}
		templates = append(templates, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return templates, nil
}

type documentRow struct {
	DocumentId      string `db:"document_id"`
	EncounterNo     string `db:"encounter_no"`
	CaseNo          string `db:"case_no"`
	PatientId       string `db:"patient_id"`
	DocType         string `db:"doc_type"`
	SequenceNo      int32  `db:"sequence_no"`
	OccurredAtMs    int64  `db:"occurred_at_ms"`
	Title           string `db:"title"`
	TemplateId      string `db:"template_id"`
	TemplateVersion int32  `db:"template_version"`
	CurrentVersion  int32  `db:"current_version"`
	Status          string `db:"status"`
	CreatedBy       string `db:"created_by"`
	CreatedAtMs     int64  `db:"created_at_ms"`
	UpdatedAtMs     int64  `db:"updated_at_ms"`
}

const documentSelect = `SELECT document_id,encounter_no,case_no,patient_id,doc_type,sequence_no,occurred_at_ms,title,template_id,
 template_version,current_version,status,created_by,created_at_ms,updated_at_ms FROM inpatient_documents`

func (s *Store) documentByRequestScope(
	ctx context.Context,
	q sqlx.QueryerContext,
	requestID, encounterNo, docType, createdBy string,
	lock bool,
) (*documentRow, error) {
	row, err := getDocumentBy(ctx, q, "request_id=?", requestID, lock)
	if err != nil {
		return nil, notFound(err)
	}
	if row.EncounterNo != encounterNo || row.DocType != docType || row.CreatedBy != createdBy {
		return nil, errno.ErrSessionBusy.WithMsg("request id already belongs to another document")
	}
	return row, nil
}

func getDocumentBy(
	ctx context.Context, q sqlx.QueryerContext, where string, arg any, lock bool,
) (*documentRow, error) {
	return getDocumentByArgs(ctx, q, where, lock, arg)
}

func getDocumentByArgs(
	ctx context.Context, q sqlx.QueryerContext, where string, lock bool, args ...any,
) (*documentRow, error) {
	query := documentSelect + " WHERE " + where
	if lock {
		query += " FOR UPDATE"
	}
	var row documentRow
	if err := sqlx.GetContext(ctx, q, &row, query, args...); err != nil {
		return nil, err
	}
	return &row, nil
}

func (s *Store) CreateDocument(
	ctx context.Context,
	encounterNo, docType, title, actorID, reason, requestID string,
	occurredAtMS int64,
) (*mra.DocumentDTO, error) {
	if existing, err := s.documentByRequestScope(
		ctx, s.db, requestID, encounterNo, docType, actorID, false,
	); err == nil {
		return s.documentDTO(ctx, s.db, *existing)
	} else if !errors.Is(err, errno.ErrNotFound) {
		return nil, err
	}
	now := s.now().UnixMilli()
	if occurredAtMS <= 0 {
		occurredAtMS = now
	}
	documentID := newID("DOC_")
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		var encounter struct {
			CaseNo     string `db:"case_no"`
			PatientId  string `db:"patient_id"`
			Status     string `db:"status"`
			Department string `db:"department"`
		}
		if err := tx.GetContext(ctx, &encounter, `SELECT case_no,patient_id,status,department
 FROM inpatient_encounters WHERE encounter_no=? FOR UPDATE`, encounterNo); err != nil {
			return notFound(err)
		}
		if err := requireAdmittedStatus(encounter.Status); err != nil {
			return err
		}
		if replay, err := s.documentByRequestScope(
			ctx, tx, requestID, encounterNo, docType, actorID, false,
		); err == nil {
			documentID = replay.DocumentId
			return nil
		} else if !errors.Is(err, errno.ErrNotFound) {
			return err
		}
		if encounter.Status == "ARCHIVED" {
			return errno.ErrInvalidParam.WithMsg("encounter does not allow new documents")
		}
		if encounter.Status == "DISCHARGED" {
			if docType != "DISCHARGE_SUMMARY" {
				return errno.ErrInvalidParam.WithMsg("encounter does not allow new documents")
			}
			var existingDischargeSummaries int
			if err := tx.GetContext(ctx, &existingDischargeSummaries, `SELECT COUNT(*)
 FROM inpatient_documents WHERE encounter_no=? AND doc_type=?`,
				encounterNo, docType); err != nil {
				return err
			}
			if existingDischargeSummaries > 0 {
				return errno.ErrInvalidParam.WithMsg("discharge summary already exists for this encounter")
			}
		}
		template, err := latestTemplate(ctx, tx, docType, encounter.Department, true)
		if err != nil {
			return notFound(err)
		}
		var nextSequence int32
		if err := tx.GetContext(ctx, &nextSequence, `SELECT COALESCE(MAX(sequence_no),0)+1
 FROM inpatient_documents WHERE encounter_no=? AND doc_type=?`, encounterNo, docType); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO inpatient_documents
 (document_id,encounter_no,case_no,patient_id,doc_type,sequence_no,occurred_at_ms,title,template_id,template_version,
 current_version,status,created_by,request_id,created_at_ms,updated_at_ms)
 VALUES(?,?,?,?,?,?,?,?,?,?,1,'DRAFT',?,?,?,?)`,
			documentID, encounterNo, encounter.CaseNo, encounter.PatientId, docType,
			nextSequence, occurredAtMS, title, template.TemplateId, template.Version,
			actorID, requestID, now, now); err != nil {
			if dbx.IsDuplicate(err) {
				if replay, replayErr := s.documentByRequestScope(
					ctx, tx, requestID, encounterNo, docType, actorID, true,
				); replayErr == nil {
					documentID = replay.DocumentId
					return nil
				} else if !errors.Is(replayErr, errno.ErrNotFound) {
					return replayErr
				}
				return errno.ErrInvalidParam.WithMsg("document already exists for this encounter and type")
			}
			return err
		}
		sections := make(map[string]string, len(template.SectionsJSON))
		templateDTO, err := template.dto()
		if err != nil {
			return err
		}
		for _, section := range templateDTO.Sections {
			sections[section] = ""
		}
		defaults, defaultErr := decodeJSON[map[string]string](template.DefaultSectionsJSON)
		if defaultErr != nil {
			return defaultErr
		}
		for section, value := range defaults {
			if _, exists := sections[section]; exists {
				sections[section] = value
			}
		}
		if err := s.insertDocumentVersion(
			ctx, tx, documentID, 1, sections, "", "MANUAL", actorID,
			"", "", "", "", 0, reason, nil, now,
		); err != nil {
			return err
		}
		if err := s.event(
			ctx, tx, encounterNo, "DOCUMENT_CREATED",
			map[string]any{"document_id": documentID, "doc_type": docType}, now, now, actorID, requestID,
		); err != nil {
			return err
		}
		return s.audit(
			ctx, tx, actorID, "DOCUMENT_CREATE", "document", documentID, requestID,
			map[string]any{"doc_type": docType, "version": 1}, now,
		)
	})
	if err != nil {
		return nil, err
	}
	return s.GetDocument(ctx, documentID)
}

func (s *Store) insertDocumentVersion(
	ctx context.Context,
	tx *sqlx.Tx,
	documentID string,
	versionNo int32,
	sections map[string]string,
	narrative, sourceType, authorID, provider, modelName, promptVersion, generationTaskID string,
	revisionOf int32,
	reason string,
	citations []*mra.DocumentCitationDTO,
	createdAtMS int64,
) error {
	sectionsJSON, err := jsonValue(sections)
	if err != nil {
		return err
	}
	citationsJSON, err := jsonValue(citations)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO document_versions
 (version_id,document_id,version_no,sections_json,narrative,source_type,author_id,model_provider,
 model_name,prompt_version,generation_task_id,revision_of_version,reason,citations_json,created_at_ms)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		newID("VER_"), documentID, versionNo, sectionsJSON, narrative, sourceType, authorID,
		provider, modelName, promptVersion, generationTaskID, revisionOf, reason, citationsJSON, createdAtMS)
	return err
}

type documentVersionRow struct {
	VersionId          string `db:"version_id"`
	DocumentId         string `db:"document_id"`
	VersionNo          int32  `db:"version_no"`
	SectionsJSON       []byte `db:"sections_json"`
	Narrative          string `db:"narrative"`
	SourceType         string `db:"source_type"`
	AuthorId           string `db:"author_id"`
	ModelProvider      string `db:"model_provider"`
	ModelName          string `db:"model_name"`
	PromptVersion      string `db:"prompt_version"`
	GenerationTaskId   string `db:"generation_task_id"`
	RevisionOfVersion  int32  `db:"revision_of_version"`
	Reason             string `db:"reason"`
	CitationsJSON      []byte `db:"citations_json"`
	CreatedAtMs        int64  `db:"created_at_ms"`
	Signed             bool   `db:"signed"`
	SignatureId        string `db:"signature_id"`
	SignerId           string `db:"signer_id"`
	SignatureStatement string `db:"signature_statement"`
	SignatureHash      string `db:"signature_content_hash"`
	SignedAtMs         int64  `db:"signed_at_ms"`
}

const versionSelect = `SELECT version_id,document_id,version_no,sections_json,narrative,source_type,
 author_id,model_provider,model_name,prompt_version,generation_task_id,revision_of_version,reason,
 citations_json,created_at_ms,signed,signature_id,signer_id,signature_statement,
 signature_content_hash,signed_at_ms FROM document_versions`

func (s *Store) documentVersionDTO(
	ctx context.Context, q sqlx.QueryerContext, row documentVersionRow,
) (*mra.DocumentVersionDTO, error) {
	sections, err := decodeJSON[map[string]string](row.SectionsJSON)
	if err != nil {
		return nil, err
	}
	citations, err := decodeJSON[[]*mra.DocumentCitationDTO](row.CitationsJSON)
	if err != nil {
		return nil, err
	}
	if sections == nil {
		sections = map[string]string{}
	}
	if citations == nil {
		citations = []*mra.DocumentCitationDTO{}
	}
	out := &mra.DocumentVersionDTO{
		VersionId:         row.VersionId,
		DocumentId:        row.DocumentId,
		VersionNo:         row.VersionNo,
		Sections:          sections,
		Narrative:         row.Narrative,
		SourceType:        row.SourceType,
		AuthorId:          row.AuthorId,
		ModelProvider:     row.ModelProvider,
		ModelName:         row.ModelName,
		PromptVersion:     row.PromptVersion,
		GenerationTaskId:  row.GenerationTaskId,
		RevisionOfVersion: row.RevisionOfVersion,
		Reason:            row.Reason,
		Citations:         citations,
		CreatedAtMs:       row.CreatedAtMs,
	}
	if row.Signed && row.SignatureId != "" {
		out.Signed = true
		out.Signature = &mra.DocumentSignatureDTO{
			SignatureId: row.SignatureId, DocumentId: row.DocumentId,
			VersionId: row.VersionId, SignerId: row.SignerId,
			Statement: row.SignatureStatement, ContentHash: row.SignatureHash,
			SignedAtMs: row.SignedAtMs,
		}
	}
	return out, nil
}

func getVersionBy(
	ctx context.Context, q sqlx.QueryerContext, where string, args ...any,
) (*documentVersionRow, error) {
	var row documentVersionRow
	if err := sqlx.GetContext(ctx, q, &row, versionSelect+" WHERE "+where, args...); err != nil {
		return nil, err
	}
	return &row, nil
}

func (s *Store) documentDTO(
	ctx context.Context, q sqlx.QueryerContext, row documentRow,
) (*mra.DocumentDTO, error) {
	versionRow, err := getVersionBy(
		ctx, q, "document_id=? AND version_no=?", row.DocumentId, row.CurrentVersion,
	)
	if err != nil {
		return nil, err
	}
	version, err := s.documentVersionDTO(ctx, q, *versionRow)
	if err != nil {
		return nil, err
	}
	return &mra.DocumentDTO{
		DocumentId:      row.DocumentId,
		EncounterNo:     row.EncounterNo,
		CaseNo:          row.CaseNo,
		PatientId:       row.PatientId,
		DocType:         row.DocType,
		SequenceNo:      row.SequenceNo,
		OccurredAtMs:    row.OccurredAtMs,
		Title:           row.Title,
		TemplateId:      row.TemplateId,
		TemplateVersion: row.TemplateVersion,
		CurrentVersion:  row.CurrentVersion,
		Status:          row.Status,
		CreatedBy:       row.CreatedBy,
		CreatedAtMs:     row.CreatedAtMs,
		UpdatedAtMs:     row.UpdatedAtMs,
		Current:         version,
	}, nil
}

func (s *Store) GetDocument(ctx context.Context, documentID string) (*mra.DocumentDTO, error) {
	if strings.HasPrefix(documentID, "HOME_") {
		homepage, err := getHomepageBy(
			ctx, s.db, strings.TrimPrefix(documentID, "HOME_"),
		)
		if err == nil {
			return homepageValueDocumentDTO(homepage)
		}
	}
	row, err := getDocumentBy(ctx, s.db, "document_id=?", documentID, false)
	if err != nil {
		return nil, notFound(err)
	}
	return s.documentDTO(ctx, s.db, *row)
}

func (s *Store) ListDocuments(
	ctx context.Context, encounterNo, docType, status string, limit, offset int32,
) ([]*mra.DocumentDTO, error) {
	includeHomepage := docType == "" || docType == "HOMEPAGE"
	fetchLimit := limit + offset
	if fetchLimit <= 0 {
		fetchLimit = 20
	}
	query := documentSelect + " WHERE doc_type<>'HOMEPAGE'"
	args := []any{}
	if encounterNo != "" {
		query += " AND encounter_no=?"
		args = append(args, encounterNo)
	}
	if docType != "" && docType != "HOMEPAGE" {
		query += " AND doc_type=?"
		args = append(args, docType)
	}
	if status != "" {
		query += " AND status=?"
		args = append(args, status)
	}
	query += " ORDER BY updated_at_ms DESC,document_id DESC"
	if includeHomepage {
		query += " LIMIT ?"
		args = append(args, fetchLimit)
	} else {
		query += " LIMIT ? OFFSET ?"
		args = append(args, limit, offset)
	}
	var rows []documentRow
	out := make([]*mra.DocumentDTO, 0, fetchLimit)
	if docType != "HOMEPAGE" {
		if err := sqlx.SelectContext(ctx, s.db, &rows, query, args...); err != nil {
			return nil, err
		}
		for _, row := range rows {
			item, err := s.documentDTO(ctx, s.db, row)
			if err != nil {
				return nil, err
			}
			out = append(out, item)
		}
	}
	if includeHomepage {
		homepageDocuments, err := s.listHomepageDocuments(
			ctx, encounterNo, status, fetchLimit,
		)
		if err != nil {
			return nil, err
		}
		out = append(out, homepageDocuments...)
		sort.SliceStable(out, func(i, j int) bool {
			if out[i].UpdatedAtMs == out[j].UpdatedAtMs {
				return out[i].DocumentId > out[j].DocumentId
			}
			return out[i].UpdatedAtMs > out[j].UpdatedAtMs
		})
		start := int(offset)
		if start >= len(out) {
			return []*mra.DocumentDTO{}, nil
		}
		end := start + int(limit)
		if end > len(out) {
			end = len(out)
		}
		out = out[start:end]
	}
	return out, nil
}

func (s *Store) TemplateForDocument(
	ctx context.Context, documentID string,
) (*mra.DocumentTemplateDTO, error) {
	var row templateRow
	err := s.db.GetContext(ctx, &row, `SELECT t.template_id,t.doc_type,t.name,t.standard_profile,
 t.version,t.sections_json,t.due_minutes,t.published,t.created_at_ms
 FROM document_templates t
 JOIN inpatient_documents d ON d.template_id=t.template_id AND d.template_version=t.version
 WHERE d.document_id=?`, documentID)
	if err != nil {
		return nil, notFound(err)
	}
	return row.dto()
}

func (s *Store) UpdateDocumentVersion(
	ctx context.Context,
	documentID string,
	expectedVersion int64,
	sections map[string]string,
	narrative, reason, actorID, requestID string,
) (*mra.DocumentDTO, error) {
	now := s.now().UnixMilli()
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		if applied, err := s.operationApplied(ctx, tx, requestID, "DOCUMENT_UPDATE", documentID); err != nil {
			return err
		} else if applied {
			return nil
		}
		row, err := getDocumentBy(ctx, tx, "document_id=?", documentID, true)
		if err != nil {
			return notFound(err)
		}
		if int64(row.CurrentVersion) != expectedVersion {
			return errno.ErrSessionBusy.WithMsg("document version conflict")
		}
		if row.Status != "DRAFT" && row.Status != "GENERATED" &&
			row.Status != "QC_BLOCKED" && row.Status != "READY_TO_SUBMIT" {
			return errno.ErrInvalidParam.WithMsg("document is not editable")
		}
		next := row.CurrentVersion + 1
		if err := s.insertDocumentVersion(
			ctx, tx, documentID, next, sections, narrative, "MANUAL", actorID,
			"", "", "", "", 0, reason, nil, now,
		); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE inpatient_documents
 SET current_version=?,status='DRAFT',updated_at_ms=? WHERE document_id=?`, next, now, documentID); err != nil {
			return err
		}
		if err := s.event(
			ctx, tx, row.EncounterNo, "DOCUMENT_VERSION_UPDATED",
			map[string]any{"document_id": documentID, "version": next}, now, now, actorID, requestID,
		); err != nil {
			return err
		}
		return s.audit(
			ctx, tx, actorID, "DOCUMENT_UPDATE", "document", documentID, requestID,
			map[string]any{"version": next, "reason": reason}, now,
		)
	})
	if err != nil {
		return nil, err
	}
	return s.GetDocument(ctx, documentID)
}

func (s *Store) SaveAgentDocumentVersion(
	ctx context.Context,
	documentID string,
	expectedVersion int64,
	sections map[string]string,
	narrative, provider, modelName, promptVersion, generationTaskID string,
	citations []*mra.DocumentCitationDTO,
	actorID, requestID string,
) (*mra.DocumentDTO, error) {
	now := s.now().UnixMilli()
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		if applied, err := s.operationApplied(
			ctx, tx, requestID, "DOCUMENT_AGENT_DRAFT_SAVE", documentID,
		); err != nil {
			return err
		} else if applied {
			return nil
		}
		row, err := getDocumentBy(
			ctx, tx, "document_id=?", documentID, true,
		)
		if err != nil {
			return notFound(err)
		}
		if int64(row.CurrentVersion) != expectedVersion {
			return errno.ErrSessionBusy.WithMsg("document version conflict")
		}
		if row.Status != "DRAFT" && row.Status != "GENERATED" {
			return errno.ErrInvalidParam.WithMsg(
				"agent can only save an unconfirmed draft",
			)
		}
		next := row.CurrentVersion + 1
		if err := s.insertDocumentVersion(
			ctx, tx, documentID, next, sections, narrative, "AI", actorID,
			provider, modelName, promptVersion, generationTaskID, 0,
			"medicalrecordagent candidate with explicit sources",
			citations, now,
		); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE inpatient_documents
 SET current_version=?,status='DRAFT',updated_at_ms=? WHERE document_id=?`,
			next, now, documentID); err != nil {
			return err
		}
		if err := s.event(
			ctx, tx, row.EncounterNo, "DOCUMENT_AGENT_DRAFT_SAVED",
			map[string]any{
				"document_id": documentID, "version": next,
				"citations": len(citations),
			}, now, now, actorID, requestID,
		); err != nil {
			return err
		}
		return s.audit(
			ctx, tx, actorID, "DOCUMENT_AGENT_DRAFT_SAVE",
			"document", documentID, requestID,
			map[string]any{
				"version": next, "citations": len(citations),
				"status": "DRAFT",
			}, now,
		)
	})
	if err != nil {
		return nil, err
	}
	return s.GetDocument(ctx, documentID)
}

func (s *Store) SubmitDocument(
	ctx context.Context,
	documentID string,
	expectedVersion int64,
	reason, actorID, requestID string,
) (*mra.DocumentDTO, error) {
	now := s.now().UnixMilli()
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		if applied, err := s.operationApplied(ctx, tx, requestID, "DOCUMENT_SUBMIT", documentID); err != nil {
			return err
		} else if applied {
			return nil
		}
		row, err := getDocumentBy(ctx, tx, "document_id=?", documentID, true)
		if err != nil {
			return notFound(err)
		}
		if int64(row.CurrentVersion) != expectedVersion {
			return errno.ErrSessionBusy.WithMsg("document version conflict")
		}
		if row.Status != "DRAFT" && row.Status != "GENERATED" && row.Status != "READY_TO_SUBMIT" {
			return errno.ErrInvalidParam.WithMsg("document cannot be submitted")
		}
		blockers, err := s.blockingDefectCount(ctx, tx, row.EncounterNo, documentID)
		if err != nil {
			return err
		}
		if blockers > 0 {
			return errno.ErrInvalidParam.WithMsg("blocking quality defects must be closed before submission")
		}
		versionRow, err := getVersionBy(
			ctx, tx, "document_id=? AND version_no=?", documentID, row.CurrentVersion,
		)
		if err != nil {
			return notFound(err)
		}
		if err := validateDocumentQualityGate(
			ctx, tx, documentID, versionRow.VersionId, versionRow.SourceType,
		); err != nil {
			return err
		}
		result, err := tx.ExecContext(ctx, `UPDATE inpatient_documents
 SET status='SUBMITTED',updated_at_ms=? WHERE document_id=? AND current_version=?`,
			now, documentID, expectedVersion)
		if err != nil {
			return err
		}
		if err := dbx.MustAffectOne(result); err != nil {
			return errno.ErrSessionBusy.WithMsg("document version conflict")
		}
		encounter, err := getEncounterBy(ctx, tx, "encounter_no=?", row.EncounterNo, true)
		if err != nil {
			return notFound(err)
		}
		deadlines, err := decodeDocumentDeadlines(encounter.DocumentDeadlinesJSON)
		if err != nil {
			return err
		}
		for index := range deadlines {
			if deadlines[index].DocType != row.DocType || deadlines[index].Status != "PENDING" {
				continue
			}
			deadlines[index].Status = "COMPLETED"
			deadlines[index].CompletedAtMs = now
			deadlines[index].CompletedDocumentId = documentID
			deadlines[index].CompletedVersion = row.CurrentVersion
		}
		raw, err := jsonValue(deadlines)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE inpatient_encounters
 SET document_deadlines_json=? WHERE encounter_no=?`, raw, row.EncounterNo); err != nil {
			return err
		}
		if err := s.event(
			ctx, tx, row.EncounterNo, "DOCUMENT_SUBMITTED",
			map[string]any{"document_id": documentID, "version": row.CurrentVersion}, now, now, actorID, requestID,
		); err != nil {
			return err
		}
		return s.audit(
			ctx, tx, actorID, "DOCUMENT_SUBMIT", "document", documentID, requestID,
			map[string]any{"version": row.CurrentVersion, "reason": reason}, now,
		)
	})
	if err != nil {
		return nil, err
	}
	return s.GetDocument(ctx, documentID)
}

func (s *Store) SignDocument(
	ctx context.Context,
	documentID string,
	expectedVersion int64,
	statement, contentHash, actorID, requestID string,
	signedAtMS int64,
) (*mra.DocumentDTO, error) {
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		if applied, err := s.operationApplied(ctx, tx, requestID, "DOCUMENT_SIGN", documentID); err != nil {
			return err
		} else if applied {
			return nil
		}
		row, err := getDocumentBy(ctx, tx, "document_id=?", documentID, true)
		if err != nil {
			return notFound(err)
		}
		if int64(row.CurrentVersion) != expectedVersion {
			return errno.ErrSessionBusy.WithMsg("document version conflict")
		}
		if row.Status == "SIGNED" {
			return nil
		}
		if row.Status != "SUBMITTED" {
			return errno.ErrInvalidParam.WithMsg("document is not submitted")
		}
		versionRow, err := getVersionBy(ctx, tx, "document_id=? AND version_no=?", documentID, row.CurrentVersion)
		if err != nil {
			return notFound(err)
		}
		signatureID := newID("SIG_")
		result, err := tx.ExecContext(ctx, `UPDATE document_versions SET
 signed=1,signature_id=?,signer_id=?,signature_statement=?,
 signature_content_hash=?,signed_at_ms=?,signature_request_id=?
 WHERE version_id=? AND signed=0`,
			signatureID, actorID, statement, contentHash, signedAtMS, requestID,
			versionRow.VersionId)
		if err != nil {
			return duplicateConflict(err, "document signature already exists")
		}
		if err := dbx.MustAffectOne(result); err != nil {
			return duplicateConflict(err, "document signature already exists")
		}
		if _, err := tx.ExecContext(ctx, `UPDATE inpatient_documents
 SET status='SIGNED',updated_at_ms=? WHERE document_id=?`, signedAtMS, documentID); err != nil {
			return err
		}
		if err := s.event(
			ctx, tx, row.EncounterNo, "DOCUMENT_SIGNED",
			map[string]any{"document_id": documentID, "version": row.CurrentVersion, "signature_id": signatureID},
			signedAtMS, signedAtMS, actorID, requestID,
		); err != nil {
			return err
		}
		return s.audit(
			ctx, tx, actorID, "DOCUMENT_SIGN", "document", documentID, requestID,
			map[string]any{"version": row.CurrentVersion, "version_id": versionRow.VersionId}, signedAtMS,
		)
	})
	if err != nil {
		return nil, err
	}
	return s.GetDocument(ctx, documentID)
}

func (s *Store) ReviseDocument(
	ctx context.Context,
	documentID string,
	expectedVersion int64,
	reason, actorID, requestID string,
) (*mra.DocumentDTO, error) {
	now := s.now().UnixMilli()
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		if applied, err := s.operationApplied(ctx, tx, requestID, "DOCUMENT_REVISE", documentID); err != nil {
			return err
		} else if applied {
			return nil
		}
		row, err := getDocumentBy(ctx, tx, "document_id=?", documentID, true)
		if err != nil {
			return notFound(err)
		}
		if (row.Status != "SIGNED" && row.Status != "ARCHIVED") ||
			int64(row.CurrentVersion) != expectedVersion {
			return errno.ErrInvalidParam.WithMsg("only the signed current version can be revised")
		}
		current, err := getVersionBy(ctx, tx, "document_id=? AND version_no=?", documentID, row.CurrentVersion)
		if err != nil {
			return notFound(err)
		}
		sections, err := decodeJSON[map[string]string](current.SectionsJSON)
		if err != nil {
			return err
		}
		citations, err := decodeJSON[[]*mra.DocumentCitationDTO](current.CitationsJSON)
		if err != nil {
			return err
		}
		next := row.CurrentVersion + 1
		if err := s.insertDocumentVersion(
			ctx, tx, documentID, next, sections, current.Narrative, "MANUAL", actorID,
			"", "", "", "", current.VersionNo, reason, citations, now,
		); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE inpatient_documents
 SET current_version=?,status='DRAFT',updated_at_ms=? WHERE document_id=?`, next, now, documentID); err != nil {
			return err
		}
		if err := s.event(
			ctx, tx, row.EncounterNo, "DOCUMENT_REVISED",
			map[string]any{"document_id": documentID, "from_version": current.VersionNo, "to_version": next},
			now, now, actorID, requestID,
		); err != nil {
			return err
		}
		return s.audit(
			ctx, tx, actorID, "DOCUMENT_REVISE", "document", documentID, requestID,
			map[string]any{"from_version": current.VersionNo, "to_version": next, "reason": reason}, now,
		)
	})
	if err != nil {
		return nil, err
	}
	return s.GetDocument(ctx, documentID)
}

func (s *Store) ListDocumentVersions(
	ctx context.Context, documentID string, limit, offset int32,
) ([]*mra.DocumentVersionDTO, error) {
	homepage := strings.HasPrefix(documentID, "HOME_")
	var rows []documentVersionRow
	if err := sqlx.SelectContext(ctx, s.db, &rows,
		versionSelect+" WHERE document_id=? ORDER BY version_no ASC LIMIT ? OFFSET ?",
		documentID, limit, offset); err != nil {
		return nil, err
	}
	out := make([]*mra.DocumentVersionDTO, 0, len(rows))
	for _, row := range rows {
		item, err := s.documentVersionDTO(ctx, s.db, row)
		if err != nil {
			return nil, err
		}
		if homepage {
			projectHomepageVersion(item, row.Narrative)
		}
		out = append(out, item)
	}
	if homepage && len(out) == 0 && offset == 0 {
		// Older migrated deployments may only carry the current homepage
		// projection. Keep that response shape when no version rows exist.
		document, err := s.GetDocument(ctx, documentID)
		if err != nil {
			return []*mra.DocumentVersionDTO{}, err
		}
		if document != nil && document.Current != nil {
			out = append(out, document.Current)
		}
	}
	return out, nil
}

func projectHomepageVersion(item *mra.DocumentVersionDTO, narrative string) {
	if item == nil {
		return
	}
	homepage := &mra.HomepageDTO{}
	if json.Unmarshal([]byte(narrative), homepage) != nil || homepage.EncounterNo == "" {
		return
	}
	if item.Sections == nil {
		item.Sections = map[string]string{}
	}
	for key, value := range homepage.Fields {
		item.Sections[key] = value
	}
	item.Sections["diagnoses"] = strings.Join(homepage.Diagnoses, "；")
	item.Sections["primary_diagnosis"] = homepage.PrimaryDiagnosis
	if homepage.Status == "CONFIRMED" {
		item.Signed = true
		if item.Signature == nil && homepage.ConfirmedBy != "" {
			item.Signature = &mra.DocumentSignatureDTO{
				SignatureId: item.DocumentId + "_SIG_" + strconv.FormatInt(int64(item.VersionNo), 10),
				DocumentId:  item.DocumentId, VersionId: item.VersionId,
				SignerId: homepage.ConfirmedBy, Statement: "病案首页已确认",
				SignedAtMs: homepage.ConfirmedAtMs,
			}
		}
	}
}

type deadlineRow struct {
	DeadlineId          string `db:"deadline_id" json:"deadline_id"`
	EncounterNo         string `db:"encounter_no" json:"encounter_no"`
	DocType             string `db:"doc_type" json:"doc_type"`
	TemplateId          string `db:"template_id" json:"template_id"`
	TemplateVersion     int32  `db:"template_version" json:"template_version"`
	DueAtMs             int64  `db:"due_at_ms" json:"due_at_ms"`
	Status              string `db:"status" json:"status"`
	CompletedAtMs       int64  `db:"completed_at_ms" json:"completed_at_ms"`
	CompletedDocumentId string `db:"completed_document_id" json:"completed_document_id"`
	CompletedVersion    int32  `db:"completed_version" json:"completed_version"`
	CreatedAtMs         int64  `db:"created_at_ms" json:"created_at_ms"`
}

func decodeDocumentDeadlines(raw []byte) ([]deadlineRow, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return []deadlineRow{}, nil
	}
	var rows []deadlineRow
	if err := json.Unmarshal(raw, &rows); err != nil {
		return nil, err
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].DueAtMs == rows[j].DueAtMs {
			return rows[i].DeadlineId < rows[j].DeadlineId
		}
		return rows[i].DueAtMs < rows[j].DueAtMs
	})
	return rows, nil
}

func documentDeadlineDTOs(
	rows []deadlineRow, status string, now int64,
) []*mra.DocumentDeadlineDTO {
	filtered := make([]*mra.DocumentDeadlineDTO, 0, len(rows))
	for _, row := range rows {
		state := row.Status
		if state == "PENDING" && now > row.DueAtMs {
			state = "OVERDUE"
		}
		if status != "" && state != status {
			continue
		}
		filtered = append(filtered, &mra.DocumentDeadlineDTO{
			DeadlineId:          row.DeadlineId,
			EncounterNo:         row.EncounterNo,
			DocType:             row.DocType,
			TemplateId:          row.TemplateId,
			TemplateVersion:     row.TemplateVersion,
			DueAtMs:             row.DueAtMs,
			Status:              state,
			CompletedAtMs:       row.CompletedAtMs,
			CompletedDocumentId: row.CompletedDocumentId,
			CompletedVersion:    row.CompletedVersion,
		})
	}
	return filtered
}

func (s *Store) ListDocumentDeadlines(
	ctx context.Context, encounterNo, status string, limit, offset int32,
) ([]*mra.DocumentDeadlineDTO, error) {
	var raw []byte
	if err := s.db.GetContext(ctx, &raw, `SELECT document_deadlines_json
 FROM inpatient_encounters WHERE encounter_no=?`, encounterNo); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return []*mra.DocumentDeadlineDTO{}, nil
		}
		return nil, err
	}
	rows, err := decodeDocumentDeadlines(raw)
	if err != nil {
		return nil, err
	}
	filtered := documentDeadlineDTOs(rows, status, s.now().UnixMilli())
	start := int(offset)
	if start >= len(filtered) {
		return []*mra.DocumentDeadlineDTO{}, nil
	}
	end := start + int(limit)
	if end > len(filtered) {
		end = len(filtered)
	}
	return filtered[start:end], nil
}
