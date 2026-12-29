package dal

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/jmoiron/sqlx"
	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/dbx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordassistant/canonical"
)

type archiveRow struct {
	ArchiveId       string `db:"archive_id"`
	EncounterNo     string `db:"encounter_no"`
	CaseNo          string `db:"case_no"`
	SnapshotHash    string `db:"snapshot_hash"`
	SnapshotVersion int32  `db:"snapshot_version"`
	Status          string `db:"status"`
	ManifestJSON    []byte `db:"manifest_json"`
	CreatedBy       string `db:"created_by"`
	CreatedAtMs     int64  `db:"created_at_ms"`
}

func (r archiveRow) dto() *mra.ArchiveDTO {
	return &mra.ArchiveDTO{
		ArchiveId: r.ArchiveId, EncounterNo: r.EncounterNo, CaseNo: r.CaseNo,
		SnapshotHash: r.SnapshotHash, SnapshotVersion: r.SnapshotVersion,
		Status: r.Status, ManifestJson: string(r.ManifestJSON),
		CreatedBy: r.CreatedBy, CreatedAtMs: r.CreatedAtMs,
	}
}

const archiveSelect = `SELECT a.archive_id,a.encounter_no,a.case_no,a.snapshot_hash,
 a.snapshot_version,a.status,a.manifest_json,a.created_by,a.created_at_ms FROM case_archives`

func (s *Store) GetArchive(
	ctx context.Context, encounterNo, actorID string,
) (*mra.ArchiveDTO, error) {
	var row archiveRow
	if err := s.db.GetContext(ctx, &row, archiveSelect+` a
 WHERE a.encounter_no=?
 ORDER BY a.snapshot_version DESC LIMIT 1`, encounterNo); err != nil {
		return nil, notFound(err)
	}
	if err := s.RequireEncounterAccess(ctx, actorID, encounterNo); err != nil {
		return nil, err
	}
	return row.dto(), nil
}

func (s *Store) ListPatientArchives(
	ctx context.Context, patientID string, limit, offset int32,
) ([]*mra.ArchiveDTO, error) {
	var rows []archiveRow
	if err := sqlx.SelectContext(ctx, s.db, &rows, archiveSelect+` a
 JOIN inpatient_cases c ON c.case_no=a.case_no
 WHERE c.patient_id=? ORDER BY a.created_at_ms DESC,a.archive_id DESC LIMIT ? OFFSET ?`,
		patientID, limit, offset); err != nil {
		return nil, err
	}
	result := make([]*mra.ArchiveDTO, 0, len(rows))
	for _, row := range rows {
		result = append(result, row.dto())
	}
	return result, nil
}

func (s *Store) CreateArchive(
	ctx context.Context,
	archiveID, encounterNo, reason, actorID, requestID string,
) (*mra.ArchiveDTO, error) {
	now := s.now().UnixMilli()
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		encounter, err := getEncounterBy(ctx, tx, "encounter_no=?", encounterNo, true)
		if err != nil {
			return notFound(err)
		}
		if err := requireEncounterAccess(ctx, tx, actorID, encounterNo, now); err != nil {
			return err
		}
		if existing, err := getArchiveByEncounter(ctx, tx, encounterNo); err == nil {
			if applied, err := s.operationApplied(
				ctx, tx, requestID, "CASE_ARCHIVE_REPLAY", existing.ArchiveId,
			); err != nil {
				return err
			} else if applied {
				return nil
			}
			return s.audit(ctx, tx, actorID, "CASE_ARCHIVE_REPLAY", "archive",
				existing.ArchiveId, requestID,
				map[string]any{"snapshot_hash": existing.SnapshotHash}, now)
		} else if !errors.Is(err, errno.ErrNotFound) {
			return err
		}
		if encounter.Status != "DISCHARGED" {
			return errno.ErrInvalidParam.WithMsg("only a discharged encounter can be archived")
		}
		if err := s.validateArchiveGate(ctx, tx, encounter); err != nil {
			return err
		}
		snapshot, documents, err := s.buildArchiveSnapshot(ctx, tx, encounter)
		if err != nil {
			return err
		}
		snapshotRaw, err := json.Marshal(snapshot)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(snapshotRaw)
		hash := hex.EncodeToString(sum[:])
		manifest := buildArchiveManifest(encounter, documents, hash)
		manifestRaw, _ := jsonValue(manifest)
		if _, err := tx.ExecContext(ctx, `INSERT INTO case_archives
 (archive_id,encounter_no,case_no,snapshot_json,snapshot_hash,snapshot_version,status,
 manifest_json,created_by,requested_by,archive_actor,request_id,created_at_ms)
 VALUES(?,?,?,?,?,1,'READY',?,?,?,'ARCHIVER',?,?)`,
			archiveID, encounterNo, encounter.CaseNo, string(snapshotRaw), hash,
			manifestRaw, "ARCHIVER", actorID, requestID, now); err != nil {
			return duplicateConflict(err, "archive already exists")
		}
		if _, err := tx.ExecContext(ctx, `UPDATE inpatient_encounters SET
 status='ARCHIVED',updated_at_ms=? WHERE encounter_no=? AND status='DISCHARGED'`,
			now, encounterNo); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE inpatient_documents SET
 status='ARCHIVED',updated_at_ms=? WHERE encounter_no=? AND status='SIGNED'`,
			now, encounterNo); err != nil {
			return err
		}
		if err := s.indexArchive(ctx, tx, archiveID, snapshot, now); err != nil {
			return err
		}
		if err := s.event(ctx, tx, encounterNo, "CASE_ARCHIVED",
			map[string]any{"archive_id": archiveID, "snapshot_hash": hash, "requested_by": actorID},
			now, now, "ARCHIVER", requestID); err != nil {
			return err
		}
		return s.audit(ctx, tx, "ARCHIVER", "CASE_ARCHIVE", "archive", archiveID, requestID,
			map[string]any{
				"encounter_no": encounterNo, "snapshot_hash": hash, "reason": reason,
				"requested_by": actorID,
			}, now)
	})
	if err != nil {
		return nil, err
	}
	return s.GetArchive(ctx, encounterNo, actorID)
}

type existingArchive struct {
	ArchiveId    string `db:"archive_id"`
	SnapshotHash string `db:"snapshot_hash"`
}

func getArchiveByEncounter(
	ctx context.Context, q sqlx.QueryerContext, encounterNo string,
) (*existingArchive, error) {
	var row existingArchive
	if err := sqlx.GetContext(ctx, q, &row, `SELECT archive_id,snapshot_hash
 FROM case_archives WHERE encounter_no=? ORDER BY snapshot_version DESC LIMIT 1`, encounterNo); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, errno.ErrNotFound
		}
		return nil, err
	}
	return &row, nil
}

func (s *Store) validateArchiveGate(
	ctx context.Context, q sqlx.QueryerContext, encounter *encounterRow,
) error {
	blockers, err := s.blockingDefectCount(ctx, q, encounter.EncounterNo, "")
	if err != nil {
		return err
	}
	if blockers > 0 {
		return errno.ErrInvalidParam.WithMsg("blocking quality defects remain open")
	}
	required := []string{"ADMISSION_RECORD", "FIRST_PROGRESS_NOTE", "DISCHARGE_SUMMARY"}
	for _, docType := range required {
		var document struct {
			DocumentId    string `db:"document_id"`
			VersionId     string `db:"version_id"`
			SourceType    string `db:"source_type"`
			SectionsJSON  []byte `db:"sections_json"`
			Narrative     string `db:"narrative"`
			SignatureHash string `db:"signature_hash"`
		}
		if err := sqlx.GetContext(ctx, q, &document, `SELECT d.document_id,v.version_id,v.source_type,
 v.sections_json,v.narrative,s.content_hash AS signature_hash FROM inpatient_documents d
 JOIN document_versions v ON v.document_id=d.document_id AND v.version_no=d.current_version
 JOIN document_signatures s ON s.version_id=v.version_id
 WHERE d.encounter_no=? AND d.doc_type=? AND d.status='SIGNED'`,
			encounter.EncounterNo, docType); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return errno.ErrInvalidParam.WithMsg("required signed document is missing: " + docType)
			}
			return err
		}
		sections, err := decodeJSON[map[string]string](document.SectionsJSON)
		if err != nil {
			return err
		}
		if canonical.DocumentContentHash(sections, document.Narrative) != document.SignatureHash {
			return errno.ErrInvalidParam.WithMsg("signed content hash does not match current document version")
		}
		if err := validateDocumentQualityGate(
			ctx, q, document.DocumentId, document.VersionId, document.SourceType,
		); err != nil {
			return err
		}
	}
	now := s.now().UnixMilli()
	var overdue int
	if err := sqlx.GetContext(ctx, q, &overdue, `SELECT COUNT(*) FROM document_deadlines
 WHERE encounter_no=? AND status='PENDING' AND due_at_ms<?`,
		encounter.EncounterNo, now); err != nil {
		return err
	}
	if overdue > 0 {
		return errno.ErrInvalidParam.WithMsg("required document deadline is overdue")
	}
	homepage, err := getHomepageBy(ctx, q, encounter.EncounterNo)
	if err != nil {
		if errors.Is(err, errno.ErrNotFound) {
			return errno.ErrInvalidParam.WithMsg("confirmed homepage is required")
		}
		return err
	}
	if homepage.Status != "CONFIRMED" || strings.TrimSpace(homepage.PrimaryDiagnosis) == "" {
		return errno.ErrInvalidParam.WithMsg("confirmed homepage is required")
	}
	return validateEncounterQualityGate(ctx, q, encounter.EncounterNo)
}

type archiveSnapshot struct {
	ArchiveVersion   int                       `json:"archive_version"`
	ArchivedAtMs     int64                     `json:"archived_at_ms"`
	StandardProfile  string                    `json:"standard_profile"`
	WardName         string                    `json:"ward_name"`
	Case             *mra.InpatientCaseDTO     `json:"case"`
	Encounter        *mra.EncounterDTO         `json:"encounter"`
	Documents        []*mra.DocumentDTO        `json:"documents"`
	Homepage         *mra.HomepageDTO          `json:"homepage"`
	Defects          []*mra.QualityDefectDTO   `json:"defects"`
	ICDMappings      []*mra.IcdSuggestionDTO   `json:"icd_mappings"`
	StandardPackages []*mra.StandardPackageDTO `json:"standard_packages"`
}

func (s *Store) buildArchiveSnapshot(
	ctx context.Context, tx *sqlx.Tx, encounter *encounterRow,
) (*archiveSnapshot, []*mra.DocumentDTO, error) {
	caseValue, err := getCaseBy(ctx, tx, "case_no=?", encounter.CaseNo, false)
	if err != nil {
		return nil, nil, notFound(err)
	}
	caseDTO, err := caseValue.dto()
	if err != nil {
		return nil, nil, err
	}
	caseDTO.PastVisits, err = listPastVisits(ctx, tx, encounter.CaseNo)
	if err != nil {
		return nil, nil, err
	}
	wardName := ""
	if encounter.WardId != "" {
		if err := sqlx.GetContext(ctx, tx, &wardName,
			`SELECT name FROM wards WHERE ward_id=?`, encounter.WardId); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, nil, err
		}
	}
	var documentRows []documentRow
	if err := sqlx.SelectContext(ctx, tx, &documentRows,
		documentSelect+" WHERE encounter_no=? ORDER BY doc_type FOR UPDATE", encounter.EncounterNo); err != nil {
		return nil, nil, err
	}
	documents := make([]*mra.DocumentDTO, 0, len(documentRows))
	for _, row := range documentRows {
		document, err := s.documentDTO(ctx, tx, row)
		if err != nil {
			return nil, nil, err
		}
		documents = append(documents, document)
	}
	homepage, err := getHomepageByLock(ctx, tx, encounter.EncounterNo, true)
	if err != nil {
		return nil, nil, err
	}
	var defectRows []qualityDefectRow
	if err := sqlx.SelectContext(ctx, tx, &defectRows,
		qualityDefectSelect+" WHERE encounter_no=? ORDER BY created_at_ms,defect_id LIMIT 1000",
		encounter.EncounterNo); err != nil {
		return nil, nil, err
	}
	defects := make([]*mra.QualityDefectDTO, 0, len(defectRows))
	for _, row := range defectRows {
		item, err := row.dto()
		if err != nil {
			return nil, nil, err
		}
		defects = append(defects, item)
	}
	icdMappings, err := listICDMappings(ctx, tx, encounter.EncounterNo)
	if err != nil {
		return nil, nil, err
	}
	var packageRows []standardPackageRow
	if err := sqlx.SelectContext(ctx, tx, &packageRows, standardPackageSelect+
		" WHERE status='ACTIVE' ORDER BY package_kind,created_at_ms,package_id"); err != nil {
		return nil, nil, err
	}
	packages := make([]*mra.StandardPackageDTO, 0, len(packageRows))
	for _, packageRow := range packageRows {
		packages = append(packages, packageRow.dto())
	}
	return &archiveSnapshot{
		ArchiveVersion: 2, ArchivedAtMs: s.now().UnixMilli(),
		StandardProfile: "DEMO_CASE_V1", WardName: wardName,
		Case: caseDTO, Encounter: encounter.dto(),
		Documents: documents, Homepage: homepage, Defects: defects,
		ICDMappings: icdMappings, StandardPackages: packages,
	}, documents, nil
}

func listICDMappings(
	ctx context.Context, q sqlx.QueryerContext, encounterNo string,
) ([]*mra.IcdSuggestionDTO, error) {
	var rows []struct {
		MappingId      string  `db:"mapping_id"`
		EncounterNo    string  `db:"encounter_no"`
		Diagnosis      string  `db:"diagnosis"`
		DiagnosisRole  string  `db:"diagnosis_role"`
		Code           string  `db:"code"`
		CatalogVersion string  `db:"catalog_version"`
		Confidence     float64 `db:"confidence"`
		Source         string  `db:"source"`
		Status         string  `db:"status"`
		Evidence       string  `db:"evidence"`
		ConfirmedBy    string  `db:"confirmed_by"`
		ConfirmedAtMs  int64   `db:"confirmed_at_ms"`
		CreatedAtMs    int64   `db:"created_at_ms"`
	}
	if err := sqlx.SelectContext(ctx, q, &rows, `SELECT mapping_id,encounter_no,diagnosis,
 diagnosis_role,code,catalog_version,confidence,source,status,evidence,confirmed_by,
 confirmed_at_ms,created_at_ms FROM icd_mappings WHERE encounter_no=?
 ORDER BY diagnosis_role DESC,created_at_ms,mapping_id`, encounterNo); err != nil {
		return nil, err
	}
	result := make([]*mra.IcdSuggestionDTO, 0, len(rows))
	for _, row := range rows {
		result = append(result, &mra.IcdSuggestionDTO{
			MappingId: row.MappingId, EncounterNo: row.EncounterNo,
			Diagnosis: row.Diagnosis, DiagnosisRole: row.DiagnosisRole,
			Code: row.Code, CatalogVersion: row.CatalogVersion,
			Confidence: row.Confidence, Source: row.Source, Status: row.Status,
			Evidence: row.Evidence, ConfirmedBy: row.ConfirmedBy,
			ConfirmedAtMs: row.ConfirmedAtMs, CreatedAtMs: row.CreatedAtMs,
		})
	}
	return result, nil
}

func buildArchiveManifest(
	encounter *encounterRow,
	documents []*mra.DocumentDTO,
	snapshotHash string,
) map[string]any {
	inventory := make([]map[string]any, 0, len(documents))
	for _, document := range documents {
		hash := ""
		if document.Current != nil {
			hash = documentContentHashForStore(document.Current.Sections, document.Current.Narrative)
		}
		inventory = append(inventory, map[string]any{
			"document_id": document.DocumentId, "doc_type": document.DocType,
			"version": document.CurrentVersion, "status": document.Status,
			"content_hash": hash,
		})
	}
	return map[string]any{
		"standard_profile": "DEMO_CASE_V1", "snapshot_hash": snapshotHash,
		"encounter_no": encounter.EncounterNo, "case_no": encounter.CaseNo,
		"documents": inventory, "immutable": true,
	}
}

func documentContentHashForStore(sections map[string]string, narrative string) string {
	return canonical.DocumentContentHash(sections, narrative)
}

func (s *Store) indexArchive(
	ctx context.Context, tx *sqlx.Tx, archiveID string, snapshot *archiveSnapshot, nowMS int64,
) error {
	docTypes := []string{}
	documentText := strings.Builder{}
	for _, document := range snapshot.Documents {
		docTypes = append(docTypes, document.DocType)
		if document.Current == nil {
			continue
		}
		documentText.WriteString(document.Title)
		documentText.WriteString("\n")
		documentText.WriteString(document.Current.Narrative)
		documentText.WriteString("\n")
		keys := make([]string, 0, len(document.Current.Sections))
		for key := range document.Current.Sections {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			documentText.WriteString(document.Current.Sections[key])
			documentText.WriteString("\n")
		}
	}
	diagnosisText := strings.Join(snapshot.Homepage.Diagnoses, "；")
	for _, mapping := range snapshot.ICDMappings {
		diagnosisText += "；" + mapping.Diagnosis + " " + mapping.Code
		var catalog struct {
			Term         string `db:"term"`
			SynonymsJSON []byte `db:"synonyms_json"`
		}
		if err := sqlx.GetContext(ctx, tx, &catalog, `SELECT i.term,i.synonyms_json
 FROM standard_catalog_items i JOIN standard_packages p ON p.package_id=i.package_id
 WHERE p.package_kind='ICD10' AND p.version=? AND i.item_code=?`, mapping.CatalogVersion, mapping.Code); err == nil {
			diagnosisText += " " + catalog.Term
			var synonyms []string
			if json.Unmarshal(catalog.SynonymsJSON, &synonyms) == nil {
				diagnosisText += " " + strings.Join(synonyms, " ")
			}
		}
	}
	typesJSON, _ := jsonValue(docTypes)
	patientName := ""
	if snapshot.Case.Profile != nil {
		patientName = displayField(
			snapshot.Case.Profile.DisplayName,
			snapshot.Case.FieldStates["display_name"],
		)
	}
	wardName := strings.TrimSpace(snapshot.WardName)
	if wardName == "" && snapshot.Encounter.WardId != "" {
		var currentName string
		if err := sqlx.GetContext(ctx, tx, &currentName,
			`SELECT name FROM wards WHERE ward_id=?`, snapshot.Encounter.WardId); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		wardName = currentName
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO archive_search_index
 (archive_id,encounter_no,case_no,patient_id,patient_name,department,ward_id,ward_name,
 attending_doctor_id,doc_types_json,diagnosis_text,document_text,archived_at_ms,snapshot_hash)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		archiveID, snapshot.Encounter.EncounterNo, snapshot.Case.CaseNo,
		snapshot.Encounter.PatientId, patientName, snapshot.Encounter.Department,
		snapshot.Encounter.WardId, wardName,
		snapshot.Encounter.AttendingDoctorId, typesJSON, diagnosisText,
		documentText.String(), nowMS, "")
	if err != nil {
		return err
	}
	// The snapshot hash is already stored in case_archives; keep the index row consistent.
	_, err = tx.ExecContext(ctx, `UPDATE archive_search_index i
 JOIN case_archives a ON a.archive_id=i.archive_id SET i.snapshot_hash=a.snapshot_hash
 WHERE i.archive_id=?`, archiveID)
	return err
}

func (s *Store) SearchArchives(
	ctx context.Context,
	query, department, docType, doctorID string,
	fromMS, toMS int64,
	limit, offset int32,
) ([]*mra.ArchiveSearchResultDTO, error) {
	sqlQuery := `SELECT i.archive_id,i.encounter_no,i.case_no,i.patient_id,i.patient_name,
 i.department,i.ward_id,i.ward_name,i.attending_doctor_id,i.doc_types_json,
 i.diagnosis_text,i.document_text,i.snapshot_hash,i.archived_at_ms
 FROM archive_search_index i
 JOIN inpatient_encounters e ON e.encounter_no=i.encounter_no
 JOIN inpatient_cases c ON c.case_no=e.case_no
 LEFT JOIN doctor_ward_assignments a ON a.ward_id=e.ward_id AND a.doctor_id=?
 WHERE (i.attending_doctor_id=? OR c.owner_doctor_id=? OR (
   a.assignment_id IS NOT NULL AND ` + accessCondition("a") + `
 ))`
	args := []any{doctorID, doctorID, doctorID, s.now().UnixMilli(), s.now().UnixMilli()}
	if strings.TrimSpace(query) != "" {
		term := strings.TrimSpace(query)
		likeTerm := "%" + escapeLike(term) + "%"
		sqlQuery += ` AND (MATCH(i.diagnosis_text,i.document_text) AGAINST (? IN NATURAL LANGUAGE MODE)
 OR MATCH(i.patient_name,i.department,i.ward_name) AGAINST (? IN NATURAL LANGUAGE MODE)
 OR i.patient_name LIKE ? ESCAPE '\\' OR i.department LIKE ? ESCAPE '\\'
 OR i.ward_id=? OR i.ward_name LIKE ? ESCAPE '\\' OR i.patient_id=?
 OR i.diagnosis_text LIKE ? ESCAPE '\\' OR i.document_text LIKE ? ESCAPE '\\'
 OR i.case_no=? OR i.encounter_no=?)`
		args = append(args, term, term,
			likeTerm, likeTerm, term, likeTerm, term,
			likeTerm, likeTerm, term, term)
	}
	if department != "" {
		sqlQuery += " AND i.department=?"
		args = append(args, department)
	}
	if docType != "" {
		sqlQuery += " AND JSON_CONTAINS(i.doc_types_json, JSON_QUOTE(?))"
		args = append(args, docType)
	}
	if fromMS > 0 {
		sqlQuery += " AND i.archived_at_ms>=?"
		args = append(args, fromMS)
	}
	if toMS > 0 {
		sqlQuery += " AND i.archived_at_ms<=?"
		args = append(args, toMS)
	}
	if strings.TrimSpace(query) != "" {
		term := strings.TrimSpace(query)
		likeTerm := "%" + escapeLike(term) + "%"
		sqlQuery += ` ORDER BY CASE
 WHEN i.case_no=? OR i.encounter_no=? OR i.patient_id=? THEN 0
 WHEN i.patient_name LIKE ? ESCAPE '\\' OR i.department LIKE ? ESCAPE '\\'
  OR i.ward_id=? OR i.ward_name LIKE ? ESCAPE '\\' THEN 1
 ELSE 2 END, i.archived_at_ms DESC,i.archive_id DESC LIMIT ? OFFSET ?`
		args = append(args, term, term, term, likeTerm, likeTerm, term, likeTerm)
	} else {
		sqlQuery += " ORDER BY i.archived_at_ms DESC,i.archive_id DESC LIMIT ? OFFSET ?"
	}
	args = append(args, limit, offset)
	var rows []struct {
		ArchiveId         string `db:"archive_id"`
		EncounterNo       string `db:"encounter_no"`
		CaseNo            string `db:"case_no"`
		PatientId         string `db:"patient_id"`
		PatientName       string `db:"patient_name"`
		Department        string `db:"department"`
		WardId            string `db:"ward_id"`
		WardName          string `db:"ward_name"`
		AttendingDoctorId string `db:"attending_doctor_id"`
		DocTypesJSON      []byte `db:"doc_types_json"`
		DiagnosisText     string `db:"diagnosis_text"`
		DocumentText      string `db:"document_text"`
		SnapshotHash      string `db:"snapshot_hash"`
		ArchivedAtMs      int64  `db:"archived_at_ms"`
	}
	if err := sqlx.SelectContext(ctx, s.db, &rows, sqlQuery, args...); err != nil {
		return nil, err
	}
	out := make([]*mra.ArchiveSearchResultDTO, 0, len(rows))
	for _, row := range rows {
		location, snippet := archiveSearchMatch(
			strings.TrimSpace(query), row.PatientName, row.Department,
			row.WardId, row.WardName, row.PatientId, row.CaseNo,
			row.EncounterNo, row.DiagnosisText, row.DocumentText,
		)
		out = append(out, &mra.ArchiveSearchResultDTO{
			ArchiveId: row.ArchiveId, EncounterNo: row.EncounterNo,
			CaseNo: row.CaseNo, PatientId: row.PatientId, PatientName: row.PatientName,
			Department: row.Department, WardId: row.WardId, WardName: row.WardName,
			AttendingDoctorId: row.AttendingDoctorId, MatchLocation: location,
			Snippet: truncateRunes(strings.TrimSpace(snippet), 240), SnapshotHash: row.SnapshotHash,
			ArchivedAtMs: row.ArchivedAtMs,
		})
	}
	return out, nil
}

func archiveSearchMatch(
	query, patientName, department, wardID, wardName, patientID, caseNo,
	encounterNo, diagnosisText, documentText string,
) (string, string) {
	if query == "" {
		return "document", documentText
	}
	if query == patientID || query == caseNo || query == encounterNo {
		return "identifier", query
	}
	if strings.Contains(patientName, query) {
		return "patient", patientName
	}
	if strings.Contains(department, query) {
		return "department", department
	}
	if query == wardID || strings.Contains(wardName, query) {
		if wardName != "" {
			return "ward", wardName
		}
		return "ward", wardID
	}
	if strings.Contains(diagnosisText, query) {
		return "diagnosis", diagnosisText
	}
	return "document", documentText
}

func (s *Store) RebuildArchiveSearchIndex(
	ctx context.Context, actorID, requestID string,
) (int32, error) {
	if actorID != "TECH_ADMIN" {
		return 0, errno.ErrUnauthorized
	}
	var rows []struct {
		ArchiveId    string `db:"archive_id"`
		SnapshotJSON string `db:"snapshot_json"`
		SnapshotHash string `db:"snapshot_hash"`
		CreatedAtMs  int64  `db:"created_at_ms"`
	}
	if err := sqlx.SelectContext(ctx, s.db, &rows, `SELECT archive_id,snapshot_json,
 snapshot_hash,created_at_ms FROM case_archives ORDER BY created_at_ms,archive_id`); err != nil {
		return 0, err
	}
	rebuilt := int32(0)
	for _, row := range rows {
		var snapshot archiveSnapshot
		if err := json.Unmarshal([]byte(row.SnapshotJSON), &snapshot); err != nil {
			return rebuilt, err
		}
		if snapshot.Encounter == nil || snapshot.Case == nil {
			continue
		}
		err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
			if _, err := tx.ExecContext(ctx, `DELETE FROM archive_search_index WHERE archive_id=?`, row.ArchiveId); err != nil {
				return err
			}
			if err := s.indexArchive(ctx, tx, row.ArchiveId, &snapshot, row.CreatedAtMs); err != nil {
				return err
			}
			_, err := tx.ExecContext(ctx, `UPDATE archive_search_index SET snapshot_hash=?
 WHERE archive_id=?`, row.SnapshotHash, row.ArchiveId)
			return err
		})
		if err != nil {
			return rebuilt, err
		}
		rebuilt++
	}
	return rebuilt, nil
}

func truncateRunes(value string, limit int) string {
	if utf8.RuneCountInString(value) <= limit {
		return value
	}
	return string([]rune(value)[:limit]) + "…"
}

func escapeLike(value string) string {
	value = strings.ReplaceAll(value, `\`, `\\`)
	value = strings.ReplaceAll(value, `%`, `\%`)
	return strings.ReplaceAll(value, `_`, `\_`)
}

type exportTaskRow struct {
	TaskId        string `db:"task_id"`
	ArchiveId     string `db:"archive_id"`
	ExportKind    string `db:"export_kind"`
	Status        string `db:"status"`
	FileName      string `db:"file_name"`
	ContentType   string `db:"content_type"`
	ContentHash   string `db:"content_hash"`
	ContentSize   int64  `db:"content_size"`
	ErrorCode     string `db:"error_code"`
	RequestedBy   string `db:"requested_by"`
	CreatedAtMs   int64  `db:"created_at_ms"`
	CompletedAtMs int64  `db:"completed_at_ms"`
}

func (r exportTaskRow) dto() *mra.ExportTaskDTO {
	return &mra.ExportTaskDTO{
		TaskId: r.TaskId, ArchiveId: r.ArchiveId, ExportKind: r.ExportKind,
		Status: r.Status, FileName: r.FileName, ContentType: r.ContentType,
		ContentHash: r.ContentHash, ContentSize: r.ContentSize,
		ErrorCode: r.ErrorCode, RequestedBy: r.RequestedBy,
		CreatedAtMs: r.CreatedAtMs, CompletedAtMs: r.CompletedAtMs,
	}
}

const exportTaskSelect = `SELECT t.task_id,t.archive_id,t.export_kind,t.status,t.file_name,
 t.content_type,t.content_hash,t.content_size,t.error_code,t.requested_by,t.created_at_ms,t.completed_at_ms
 FROM export_tasks t`

func (s *Store) CreateExportTask(
	ctx context.Context,
	taskID, archiveID, kind, actorID, requestID string,
) (*mra.ExportTaskDTO, error) {
	if existing, err := s.exportTaskByRequest(ctx, requestID); err == nil {
		if err := s.requireArchiveAccess(ctx, s.db, actorID, existing.ArchiveId); err != nil {
			return nil, err
		}
		if existing.ArchiveId != archiveID || existing.ExportKind != kind {
			return nil, errno.ErrSessionBusy.WithMsg("request id already belongs to another export task")
		}
		return existing, nil
	} else if !errors.Is(err, errno.ErrNotFound) {
		return nil, err
	}
	now := s.now().UnixMilli()
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		var archive struct {
			SnapshotJSON string `db:"snapshot_json"`
			ManifestJSON []byte `db:"manifest_json"`
		}
		if err := tx.GetContext(ctx, &archive, `SELECT a.snapshot_json,a.manifest_json
 FROM case_archives a WHERE a.archive_id=?`, archiveID); err != nil {
			return notFound(err)
		}
		if err := s.requireArchiveAccess(ctx, tx, actorID, archiveID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO export_tasks
 (task_id,archive_id,export_kind,status,requested_by,request_id,
 archive_content,archive_manifest_json,created_at_ms,updated_at_ms)
 VALUES(?,?,?,'PENDING',?,?,?,?,?,?)`,
			taskID, archiveID, kind, actorID, requestID,
			archive.SnapshotJSON, archive.ManifestJSON, now, now); err != nil {
			return duplicateConflict(err, "export request already applied")
		}
		return s.audit(ctx, tx, actorID, "EXPORT_REQUEST", "export_task", taskID,
			requestID, map[string]any{"archive_id": archiveID, "kind": kind}, now)
	})
	if err != nil {
		return nil, err
	}
	return s.GetExportTask(ctx, taskID, actorID)
}

func (s *Store) exportTaskByRequest(ctx context.Context, requestID string) (*mra.ExportTaskDTO, error) {
	var row exportTaskRow
	if err := s.db.GetContext(ctx, &row,
		exportTaskSelect+" WHERE request_id=?", requestID); err != nil {
		return nil, notFound(err)
	}
	return row.dto(), nil
}

func (s *Store) GetExportTask(
	ctx context.Context, taskID, actorID string,
) (*mra.ExportTaskDTO, error) {
	var row exportTaskRow
	if err := s.db.GetContext(ctx, &row, exportTaskSelect+`
 WHERE t.task_id=?`, taskID); err != nil {
		return nil, notFound(err)
	}
	if err := s.requireArchiveAccess(ctx, s.db, actorID, row.ArchiveId); err != nil {
		return nil, err
	}
	return row.dto(), nil
}

func (s *Store) GetExportContent(
	ctx context.Context, taskID, actorID string,
) (string, string, string, []byte, error) {
	var row struct {
		ArchiveId   string `db:"archive_id"`
		FileName    string `db:"file_name"`
		ContentType string `db:"content_type"`
		ContentHash string `db:"content_hash"`
		Content     []byte `db:"content"`
	}
	if err := s.db.GetContext(ctx, &row, `SELECT t.archive_id,t.file_name,t.content_type,t.content_hash,b.content
 FROM export_tasks t JOIN export_blobs b ON b.task_id=t.task_id
 WHERE t.task_id=? AND t.status='READY'`, taskID); err != nil {
		return "", "", "", nil, notFound(err)
	}
	if err := s.requireArchiveAccess(ctx, s.db, actorID, row.ArchiveId); err != nil {
		return "", "", "", nil, err
	}
	return row.FileName, row.ContentType, row.ContentHash, row.Content, nil
}

func (s *Store) ProcessOneExport(ctx context.Context) (bool, error) {
	now := s.now().UnixMilli()
	var task struct {
		TaskID       string `db:"task_id"`
		ArchiveID    string `db:"archive_id"`
		ExportKind   string `db:"export_kind"`
		Content      string `db:"archive_content"`
		ManifestJSON []byte `db:"archive_manifest_json"`
		Attempts     int32  `db:"attempts"`
		MaxAttempts  int32  `db:"max_attempts"`
	}
	leaseUntil := now + 5*60*1000
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE export_tasks
 SET status='PENDING',lease_expires_at_ms=0,updated_at_ms=?,error_code='LEASE_RECOVERED'
 WHERE status='PROCESSING' AND lease_expires_at_ms>0 AND lease_expires_at_ms<?
   AND attempts<max_attempts`, now, now); err != nil {
			return err
		}
		var exhausted []struct {
			TaskId string `db:"task_id"`
		}
		if err := sqlx.SelectContext(ctx, tx, &exhausted, `SELECT task_id FROM export_tasks
 WHERE status='PROCESSING' AND lease_expires_at_ms>0 AND lease_expires_at_ms<?
   AND attempts>=max_attempts FOR UPDATE`, now); err != nil {
			return err
		}
		for _, item := range exhausted {
			if err := s.deadLetter(ctx, tx, "EXPORT", item.TaskId,
				"LEASE_EXHAUSTED", "processing lease expired after maximum attempts",
				map[string]any{"reason": "lease_exhausted"}, now); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE export_tasks
 SET status='FAILED',lease_expires_at_ms=0,error_code='LEASE_EXHAUSTED',completed_at_ms=?,updated_at_ms=?
 WHERE status='PROCESSING' AND lease_expires_at_ms>0 AND lease_expires_at_ms<?
   AND attempts>=max_attempts`, now, now, now); err != nil {
			return err
		}
		err := tx.GetContext(ctx, &task, `SELECT task_id,archive_id,export_kind,
 archive_content,archive_manifest_json,attempts,max_attempts FROM export_tasks
 WHERE status='PENDING' ORDER BY created_at_ms,task_id LIMIT 1 FOR UPDATE SKIP LOCKED`)
		if err != nil {
			return err
		}
		result, err := tx.ExecContext(ctx, `UPDATE export_tasks SET
 status='PROCESSING',attempts=attempts+1,started_at_ms=?,updated_at_ms=?,
 lease_expires_at_ms=?,error_code='' WHERE task_id=? AND status='PENDING'`,
			now, now, leaseUntil, task.TaskID)
		if err != nil {
			return err
		}
		if err := dbx.MustAffectOne(result); err != nil {
			return err
		}
		task.Attempts++
		return nil
	})
	if errors.Is(err, sql.ErrNoRows) || dbx.IsDuplicate(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	content, filename, contentType, buildErr := buildExportArtifact(task.ExportKind, task.ManifestJSON, task.Content)
	if buildErr != nil {
		_ = s.failExportTask(ctx, task.TaskID, task.Attempts, "EXPORT_BUILD_FAILED", "export artifact build failed")
		return true, buildErr
	}
	sum := sha256.Sum256(content)
	hash := hex.EncodeToString(sum[:])
	err = dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO export_blobs(task_id,content,created_at_ms)
 VALUES(?,?,?)`, task.TaskID, content, now); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE export_tasks SET
 status='READY',file_name=?,content_type=?,content_hash=?,content_size=?,
 completed_at_ms=?,updated_at_ms=?,lease_expires_at_ms=0
 WHERE task_id=? AND status='PROCESSING' AND attempts=?`,
			filename, contentType, hash, len(content), now, now, task.TaskID, task.Attempts)
		return err
	})
	if err != nil {
		_ = s.failExportTask(ctx, task.TaskID, task.Attempts, "EXPORT_COMMIT_FAILED", "export commit failed")
		return true, err
	}
	return true, nil
}

func (s *Store) failExportTask(ctx context.Context, taskID string, attempt int32, code, message string) error {
	now := s.now().UnixMilli()
	return dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		var task struct {
			Attempts    int32  `db:"attempts"`
			MaxAttempts int32  `db:"max_attempts"`
			ArchiveID   string `db:"archive_id"`
			ExportKind  string `db:"export_kind"`
		}
		if err := sqlx.GetContext(ctx, tx, &task, `SELECT attempts,max_attempts,archive_id,export_kind
 FROM export_tasks WHERE task_id=? FOR UPDATE`, taskID); err != nil {
			return err
		}
		if task.Attempts != attempt {
			return errno.ErrSessionBusy.WithMsg("export task lease was taken over")
		}
		if task.Attempts < task.MaxAttempts {
			_, err := tx.ExecContext(ctx, `UPDATE export_tasks SET status='PENDING',error_code=?,
 updated_at_ms=?,lease_expires_at_ms=0 WHERE task_id=?`, code, now, taskID)
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE export_tasks SET status='FAILED',error_code=?,
 completed_at_ms=?,updated_at_ms=?,lease_expires_at_ms=0 WHERE task_id=?`, code, now, now, taskID); err != nil {
			return err
		}
		return s.deadLetter(ctx, tx, "EXPORT", taskID, code, message,
			map[string]any{"attempts": task.Attempts, "archive_id": task.ArchiveID, "export_kind": task.ExportKind}, now)
	})
}

func buildExportArtifact(kind string, manifestJSON []byte, snapshotJSON string) ([]byte, string, string, error) {
	archiveID := "archive"
	var manifest map[string]any
	if err := json.Unmarshal(manifestJSON, &manifest); err == nil {
		if id, ok := manifest["encounter_no"].(string); ok && id != "" {
			archiveID = safeFileName(id)
		}
	}
	switch kind {
	case "PDF", "PRINT":
		label := "ARCHIVE COPY"
		if kind == "PRINT" {
			label = "PRINT COPY"
		}
		content := renderArchivePDF(label, archiveID, string(manifestJSON), snapshotJSON)
		return content, archiveID + ".pdf", "application/pdf", nil
	case "STANDARD_PACKAGE":
		return []byte(snapshotJSON), archiveID + ".standard-package.json", "application/json", nil
	case "EXPORT_MANIFEST":
		content, err := json.MarshalIndent(manifest, "", "  ")
		if err != nil {
			return nil, "", "", err
		}
		return content, archiveID + ".manifest.json", "application/json", nil
	default:
		return nil, "", "", fmt.Errorf("unsupported export kind %q", kind)
	}
}

func safeFileName(value string) string {
	var out strings.Builder
	for _, r := range value {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
			(r >= '0' && r <= '9') || r == '-' || r == '_' {
			out.WriteRune(r)
		}
	}
	if out.Len() == 0 {
		return "archive"
	}
	return out.String()
}

func renderArchivePDF(label, encounterNo, manifest, snapshotJSON string) []byte {
	lines := []string{
		label,
		"Encounter: " + encounterNo,
		"Source: MEDICALRECORDASSISTANT_ARCHIVE",
		"Generated-At: " + time.Now().UTC().Format(time.RFC3339),
		"Notice: DEMO layout; the selected national format has not been certified.",
		"The immutable content and integrity hashes are stored in the archive manifest.",
	}
	var details struct {
		CaseNo       string `json:"case_no"`
		SnapshotHash string `json:"snapshot_hash"`
		Documents    []struct {
			DocType string `json:"doc_type"`
			Version int32  `json:"version"`
			Status  string `json:"status"`
		} `json:"documents"`
	}
	if err := json.Unmarshal([]byte(manifest), &details); err == nil {
		lines = append(lines,
			"Case: "+details.CaseNo,
			"Snapshot-SHA256: "+details.SnapshotHash,
		)
		for _, document := range details.Documents {
			lines = append(lines, fmt.Sprintf("Document: %s v%d %s",
				document.DocType, document.Version, document.Status))
		}
	}
	var snapshot struct {
		Encounter struct {
			PatientId string `json:"patient_id"`
		} `json:"encounter"`
		Documents []struct {
			DocType string `json:"doc_type"`
			Title   string `json:"title"`
			Status  string `json:"status"`
			Current struct {
				VersionNo int32             `json:"version_no"`
				Sections  map[string]string `json:"sections"`
				Narrative string            `json:"narrative"`
				Signature *struct {
					SignerId   string `json:"signer_id"`
					SignedAtMs int64  `json:"signed_at_ms"`
				} `json:"signature"`
			} `json:"current"`
		} `json:"documents"`
		Homepage struct {
			Version   int32             `json:"version"`
			Status    string            `json:"status"`
			Fields    map[string]string `json:"fields"`
			Diagnoses []string          `json:"diagnoses"`
		} `json:"homepage"`
		ICDMappings []struct {
			Diagnosis      string `json:"diagnosis"`
			DiagnosisRole  string `json:"diagnosis_role"`
			Code           string `json:"code"`
			CatalogVersion string `json:"catalog_version"`
			Status         string `json:"status"`
		} `json:"icd_mappings"`
	}
	if err := json.Unmarshal([]byte(snapshotJSON), &snapshot); err == nil {
		if snapshot.Encounter.PatientId != "" {
			lines = append(lines, "Patient: "+snapshot.Encounter.PatientId)
		}
		for _, document := range snapshot.Documents {
			lines = append(lines, "",
				fmt.Sprintf("=== %s v%d %s ===", document.DocType, document.Current.VersionNo, document.Status),
				document.Title,
			)
			sections := make([]string, 0, len(document.Current.Sections))
			for section := range document.Current.Sections {
				sections = append(sections, section)
			}
			sort.Strings(sections)
			for _, section := range sections {
				lines = append(lines, "["+section+"] "+document.Current.Sections[section])
			}
			if strings.TrimSpace(document.Current.Narrative) != "" {
				lines = append(lines, "Narrative: "+document.Current.Narrative)
			}
			if document.Current.Signature != nil {
				lines = append(lines, fmt.Sprintf("Signature: signer=%s at_ms=%d",
					document.Current.Signature.SignerId, document.Current.Signature.SignedAtMs))
			}
		}
		lines = append(lines, "",
			fmt.Sprintf("=== HOMEPAGE v%d %s ===", snapshot.Homepage.Version, snapshot.Homepage.Status),
		)
		fields := make([]string, 0, len(snapshot.Homepage.Fields))
		for field := range snapshot.Homepage.Fields {
			fields = append(fields, field)
		}
		sort.Strings(fields)
		for _, field := range fields {
			lines = append(lines, "["+field+"] "+snapshot.Homepage.Fields[field])
		}
		if len(snapshot.Homepage.Diagnoses) > 0 {
			lines = append(lines, "Diagnoses: "+strings.Join(snapshot.Homepage.Diagnoses, "；"))
		}
		if len(snapshot.ICDMappings) > 0 {
			lines = append(lines, "", "=== ICD-10 MAPPINGS ===")
			for _, mapping := range snapshot.ICDMappings {
				lines = append(lines, fmt.Sprintf("%s | %s | %s | catalog=%s | %s",
					mapping.DiagnosisRole, mapping.Diagnosis, mapping.Code,
					mapping.CatalogVersion, mapping.Status))
			}
		}
	}
	wrapped := make([]string, 0, len(lines))
	for _, line := range lines {
		wrapped = append(wrapped, wrapPDFLine(line, 48)...)
	}
	const linesPerPage = 38
	pageCount := (len(wrapped) + linesPerPage - 1) / linesPerPage
	if pageCount == 0 {
		pageCount = 1
	}
	kids := make([]string, 0, pageCount)
	for page := 0; page < pageCount; page++ {
		kids = append(kids, fmt.Sprintf("%d 0 R", 6+page*2))
	}
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), pageCount),
		"<< /Type /Font /Subtype /Type0 /BaseFont /STSong-Light /Encoding /UniGB-UCS2-H /DescendantFonts [4 0 R] >>",
		"<< /Type /Font /Subtype /CIDFontType0 /BaseFont /STSong-Light /CIDSystemInfo << /Registry (Adobe) /Ordering (GB1) /Supplement 4 >> /FontDescriptor 5 0 R /DW 1000 >>",
		"<< /Type /FontDescriptor /FontName /STSong-Light /Flags 4 /FontBBox [-200 -200 1000 900] /ItalicAngle 0 /Ascent 880 /Descent -120 /CapHeight 700 /StemV 80 >>",
	}
	for page := 0; page < pageCount; page++ {
		start := page * linesPerPage
		end := start + linesPerPage
		if end > len(wrapped) {
			end = len(wrapped)
		}
		var stream bytes.Buffer
		stream.WriteString("BT\n/F1 9 Tf\n36 810 Td\n")
		for index, line := range wrapped[start:end] {
			if index > 0 {
				stream.WriteString("0 -19 Td\n")
			}
			stream.WriteString(pdfUnicodeText(line))
			stream.WriteString(" Tj\n")
		}
		stream.WriteString("0 -22 Td\n")
		stream.WriteString(pdfUnicodeText(fmt.Sprintf("Page %d / %d", page+1, pageCount)))
		stream.WriteString(" Tj\nET\n")
		pageObject := 6 + page*2
		contentObject := pageObject + 1
		objects = append(objects,
			fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Resources << /Font << /F1 3 0 R >> >> /Contents %d 0 R >>", contentObject),
			fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", stream.Len(), stream.String()),
		)
	}
	var out bytes.Buffer
	out.WriteString("%PDF-1.4\n")
	offsets := []int{0}
	for index, object := range objects {
		offsets = append(offsets, out.Len())
		fmt.Fprintf(&out, "%d 0 obj\n%s\nendobj\n", index+1, object)
	}
	xref := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for _, offset := range offsets[1:] {
		fmt.Fprintf(&out, "%010d 00000 n \n", offset)
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n",
		len(objects)+1, xref)
	return out.Bytes()
}

func wrapPDFLine(value string, limit int) []string {
	value = strings.TrimSpace(value)
	if value == "" {
		return []string{""}
	}
	parts := []string{}
	for _, paragraph := range strings.Split(value, "\n") {
		runes := []rune(paragraph)
		if len(runes) == 0 {
			parts = append(parts, "")
			continue
		}
		for len(runes) > limit {
			parts = append(parts, string(runes[:limit]))
			runes = runes[limit:]
		}
		parts = append(parts, string(runes))
	}
	return parts
}

func pdfUnicodeText(value string) string {
	var out strings.Builder
	out.WriteString("<FEFF")
	for _, unit := range utf16.Encode([]rune(value)) {
		fmt.Fprintf(&out, "%04X", unit)
	}
	out.WriteString(">")
	return out.String()
}

func (s *Store) GetStatistics(
	ctx context.Context, fromMS, toMS int64, actorID string,
) ([]*mra.StatisticRowDTO, error) {
	if fromMS <= 0 {
		fromMS = 0
	}
	if toMS <= 0 {
		toMS = int64(^uint64(0) >> 1)
	}
	out := []*mra.StatisticRowDTO{}
	add := func(dataset, grouping, dimension, metric string, value int64) {
		out = append(out, &mra.StatisticRowDTO{
			Dataset: dataset, Grouping: grouping, Dimension: dimension,
			Metric: metric, Value: value,
		})
	}
	queries := []struct {
		grouping, metric, sql string
	}{
		{"doctor", "documents", `SELECT CASE WHEN e.demo=1 THEN 'DEMO' ELSE 'REAL' END AS dataset,
 d.created_by AS dimension,COUNT(*) AS value FROM inpatient_documents d JOIN inpatient_encounters e
 ON e.encounter_no=d.encounter_no WHERE e.attending_doctor_id=? AND d.created_at_ms BETWEEN ? AND ?
 GROUP BY e.demo,d.created_by`},
		{"doctor", "manual_document_versions", `SELECT CASE WHEN e.demo=1 THEN 'DEMO' ELSE 'REAL' END AS dataset,
 v.author_id AS dimension,COUNT(*) AS value FROM document_versions v
 JOIN inpatient_documents d ON d.document_id=v.document_id
 JOIN inpatient_encounters e ON e.encounter_no=d.encounter_no
 WHERE e.attending_doctor_id=? AND v.source_type='MANUAL' AND v.created_at_ms BETWEEN ? AND ?
 GROUP BY e.demo,v.author_id`},
		{"doctor", "ai_document_generations", `SELECT CASE WHEN e.demo=1 THEN 'DEMO' ELSE 'REAL' END AS dataset,
 g.requested_by AS dimension,COUNT(*) AS value FROM document_generation_tasks g
 JOIN inpatient_encounters e ON e.encounter_no=g.encounter_no
 WHERE e.attending_doctor_id=? AND g.status='READY' AND g.completed_at_ms BETWEEN ? AND ?
 GROUP BY e.demo,g.requested_by`},
		{"doctor", "care_tasks_dispatched", `SELECT CASE WHEN e.demo=1 THEN 'DEMO' ELSE 'REAL' END AS dataset,
 t.dispatched_by AS dimension,COUNT(*) AS value FROM care_tasks t
 JOIN inpatient_encounters e ON e.encounter_no=t.encounter_no
 WHERE e.attending_doctor_id=? AND t.dispatched_at_ms BETWEEN ? AND ?
 GROUP BY e.demo,t.dispatched_by`},
		{"doctor", "care_tasks_completed", `SELECT CASE WHEN e.demo=1 THEN 'DEMO' ELSE 'REAL' END AS dataset,
 t.completed_by AS dimension,COUNT(*) AS value FROM care_tasks t
 JOIN inpatient_encounters e ON e.encounter_no=t.encounter_no
 WHERE e.attending_doctor_id=? AND t.status='COMPLETED' AND t.completed_at_ms BETWEEN ? AND ?
 GROUP BY e.demo,t.completed_by`},
		{"source_type", "care_tasks_completed", `SELECT CASE WHEN e.demo=1 THEN 'DEMO' ELSE 'REAL' END AS dataset,
 s.source_type AS dimension,COUNT(*) AS value FROM care_tasks t JOIN inpatient_encounters e ON e.encounter_no=t.encounter_no
 JOIN care_sources s ON s.source_id=t.source_id WHERE t.status='COMPLETED'
 AND e.attending_doctor_id=? AND t.completed_at_ms BETWEEN ? AND ? GROUP BY e.demo,s.source_type`},
		{"defect_category", "quality_defects", `SELECT CASE WHEN e.demo=1 THEN 'DEMO' ELSE 'REAL' END AS dataset,
 d.category AS dimension,COUNT(*) AS value FROM quality_defects d JOIN inpatient_encounters e
 ON e.encounter_no=d.encounter_no WHERE e.attending_doctor_id=? AND d.created_at_ms BETWEEN ? AND ?
 GROUP BY e.demo,d.category`},
		{"defect_category", "blocking_defects", `SELECT CASE WHEN e.demo=1 THEN 'DEMO' ELSE 'REAL' END AS dataset,
 d.category AS dimension,COUNT(*) AS value FROM quality_defects d JOIN inpatient_encounters e
 ON e.encounter_no=d.encounter_no WHERE e.attending_doctor_id=? AND d.created_at_ms BETWEEN ? AND ? AND d.blocking=1
 GROUP BY e.demo,d.category`},
		{"defect_category", "resolved_quality_defects", `SELECT CASE WHEN e.demo=1 THEN 'DEMO' ELSE 'REAL' END AS dataset,
 d.category AS dimension,COUNT(*) AS value FROM quality_defects d JOIN inpatient_encounters e
 ON e.encounter_no=d.encounter_no WHERE e.attending_doctor_id=? AND d.status='RESOLVED'
 AND d.closed_at_ms BETWEEN ? AND ? GROUP BY e.demo,d.category`},
		{"diagnosis", "confirmed_primary_diagnoses", `SELECT CASE WHEN e.demo=1 THEN 'DEMO' ELSE 'REAL' END AS dataset,
 h.primary_diagnosis AS dimension,COUNT(*) AS value FROM case_homepages h JOIN inpatient_encounters e
 ON e.encounter_no=h.encounter_no WHERE e.attending_doctor_id=? AND h.status='CONFIRMED'
 AND h.updated_at_ms BETWEEN ? AND ? GROUP BY e.demo,h.primary_diagnosis`},
		{"encounter", "average_length_of_stay_minutes", `SELECT CASE WHEN e.demo=1 THEN 'DEMO' ELSE 'REAL' END AS dataset,
 'ALL' AS dimension,CAST(ROUND(AVG(TIMESTAMPDIFF(MINUTE,FROM_UNIXTIME(e.admitted_at_ms/1000),
 FROM_UNIXTIME(e.discharged_at_ms/1000)))) AS SIGNED) AS value FROM inpatient_encounters e
 WHERE e.attending_doctor_id=? AND e.discharged_at_ms>0 AND e.discharged_at_ms BETWEEN ? AND ?
 GROUP BY e.demo`},
		{"symptom", "chief_complaint_counts", `SELECT CASE WHEN e.demo=1 THEN 'DEMO' ELSE 'REAL' END AS dataset,
 e.chief_complaint AS dimension,COUNT(*) AS value FROM inpatient_encounters e
 WHERE e.attending_doctor_id=? AND e.admitted_at_ms BETWEEN ? AND ? AND e.chief_complaint<>''
 GROUP BY e.demo,e.chief_complaint`},
		{"coding", "confirmed_icd_codes", `SELECT CASE WHEN e.demo=1 THEN 'DEMO' ELSE 'REAL' END AS dataset,
 CONCAT(m.code,':',m.catalog_version) AS dimension,COUNT(*) AS value FROM icd_mappings m
 JOIN inpatient_encounters e ON e.encounter_no=m.encounter_no
 WHERE e.attending_doctor_id=? AND m.status='CONFIRMED' AND m.confirmed_at_ms BETWEEN ? AND ?
 GROUP BY e.demo,m.code,m.catalog_version`},
	}
	nowMS := s.now().UnixMilli()
	scopeClause := `(e.attending_doctor_id=?
 OR EXISTS (SELECT 1 FROM inpatient_cases c WHERE c.case_no=e.case_no AND c.owner_doctor_id=?)
 OR EXISTS (SELECT 1 FROM doctor_ward_assignments a WHERE a.ward_id=e.ward_id
   AND a.doctor_id=? AND a.active=1
   AND (a.valid_from_ms=0 OR a.valid_from_ms<=?)
   AND (a.valid_until_ms=0 OR a.valid_until_ms>?)))`
	for _, query := range queries {
		var rows []struct {
			Dataset   string `db:"dataset"`
			Dimension string `db:"dimension"`
			Value     int64  `db:"value"`
		}
		sqlText := strings.ReplaceAll(query.sql, "e.attending_doctor_id=?", scopeClause)
		if err := sqlx.SelectContext(
			ctx, s.db, &rows, sqlText,
			actorID, actorID, actorID, nowMS, nowMS, fromMS, toMS,
		); err != nil {
			return nil, err
		}
		for _, row := range rows {
			add(row.Dataset, query.grouping, row.Dimension, query.metric, row.Value)
		}
	}
	if len(out) > 0 {
		for _, dataset := range []string{"REAL", "DEMO"} {
			for _, metric := range []string{"exam_data_availability", "surgery_data_availability",
				"prescription_data_availability", "charge_data_availability"} {
				add(dataset, "external_data", "NOT_CONNECTED", metric, 0)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		left := out[i].Dataset + "\x00" + out[i].Grouping + "\x00" + out[i].Metric + "\x00" + out[i].Dimension
		right := out[j].Dataset + "\x00" + out[j].Grouping + "\x00" + out[j].Metric + "\x00" + out[j].Dimension
		return left < right
	})
	return out, nil
}
