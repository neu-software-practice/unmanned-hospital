package dal

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/jmoiron/sqlx"
	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/dbx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type homepageRow struct {
	EncounterNo      string `db:"encounter_no"`
	Version          int32  `db:"version"`
	Status           string `db:"status"`
	FieldsJSON       []byte `db:"fields_json"`
	FieldStatesJSON  []byte `db:"field_states_json"`
	FieldUpdatedJSON []byte `db:"field_updated_at_json"`
	DiagnosesJSON    []byte `db:"diagnoses_json"`
	PrimaryDiagnosis string `db:"primary_diagnosis"`
	ConfirmedBy      string `db:"confirmed_by"`
	ConfirmedAtMs    int64  `db:"confirmed_at_ms"`
	GeneratedAtMs    int64  `db:"generated_at_ms"`
	UpdatedAtMs      int64  `db:"updated_at_ms"`
}

func homepageDocumentID(encounterNo string) string {
	return "HOME_" + encounterNo
}

func homepageDocumentDTO(row homepageRow) (*mra.DocumentDTO, error) {
	homepage, err := row.dto()
	if err != nil {
		return nil, err
	}
	return homepageValueDocumentDTO(homepage)
}

func homepageValueDocumentDTO(homepage *mra.HomepageDTO) (*mra.DocumentDTO, error) {
	if homepage == nil {
		return nil, errno.ErrNotFound
	}
	documentID := homepageDocumentID(homepage.EncounterNo)
	versionID := documentID + "_V" + strconv.FormatInt(int64(homepage.Version), 10)
	sections := make(map[string]string, len(homepage.Fields)+2)
	for key, value := range homepage.Fields {
		sections[key] = value
	}
	sections["diagnoses"] = strings.Join(homepage.Diagnoses, "；")
	sections["primary_diagnosis"] = homepage.PrimaryDiagnosis
	narrative, err := json.Marshal(homepage)
	if err != nil {
		return nil, err
	}
	version := &mra.DocumentVersionDTO{
		VersionId: versionID, DocumentId: documentID,
		VersionNo: homepage.Version, Sections: sections, Narrative: string(narrative),
		SourceType: "HOMEPAGE_PROJECTION", AuthorId: homepage.ConfirmedBy,
		CreatedAtMs: homepage.GeneratedAtMs, Signed: homepage.Status == "CONFIRMED",
	}
	if version.Signed {
		version.Signature = &mra.DocumentSignatureDTO{
			SignatureId: documentID + "_SIG",
			DocumentId:  documentID, VersionId: versionID,
			SignerId: homepage.ConfirmedBy, Statement: "病案首页已确认",
			SignedAtMs: homepage.ConfirmedAtMs,
		}
	}
	return &mra.DocumentDTO{
		DocumentId: documentID, EncounterNo: homepage.EncounterNo,
		DocType: "HOMEPAGE", Title: "病案首页",
		CurrentVersion: homepage.Version, Status: homepage.Status,
		CreatedBy: homepage.ConfirmedBy, CreatedAtMs: homepage.GeneratedAtMs,
		UpdatedAtMs: homepage.UpdatedAtMs, Current: version,
		OccurredAtMs: homepage.GeneratedAtMs,
	}, nil
}

func (s *Store) listHomepageDocuments(
	ctx context.Context, encounterNo, status string, limit int32,
) ([]*mra.DocumentDTO, error) {
	query := `SELECT v.narrative FROM inpatient_documents d
 JOIN document_versions v ON v.document_id=d.document_id
  AND v.version_no=d.current_version
 WHERE d.doc_type='HOMEPAGE'`
	args := []any{}
	if encounterNo != "" {
		query += " AND d.encounter_no=?"
		args = append(args, encounterNo)
	}
	if status != "" {
		switch status {
		case "CONFIRMED", "SIGNED":
			query += " AND d.status='SIGNED'"
		case "DRAFT":
			query += " AND d.status='DRAFT'"
		default:
			return []*mra.DocumentDTO{}, nil
		}
	}
	query += " ORDER BY d.updated_at_ms DESC,d.encounter_no DESC LIMIT ?"
	args = append(args, limit)
	var narratives []string
	if err := sqlx.SelectContext(ctx, s.db, &narratives, query, args...); err != nil {
		return nil, err
	}
	out := make([]*mra.DocumentDTO, 0, len(narratives))
	for _, narrative := range narratives {
		homepage := &mra.HomepageDTO{}
		if err := json.Unmarshal([]byte(narrative), homepage); err != nil {
			return nil, err
		}
		item, err := homepageValueDocumentDTO(homepage)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, nil
}

func (r homepageRow) dto() (*mra.HomepageDTO, error) {
	fields, err := decodeJSON[map[string]string](r.FieldsJSON)
	if err != nil {
		return nil, err
	}
	states, err := decodeJSON[map[string]string](r.FieldStatesJSON)
	if err != nil {
		return nil, err
	}
	fieldUpdatedAt, err := decodeJSON[map[string]int64](r.FieldUpdatedJSON)
	if err != nil {
		return nil, err
	}
	diagnoses, err := decodeJSON[[]string](r.DiagnosesJSON)
	if err != nil {
		return nil, err
	}
	if fields == nil {
		fields = map[string]string{}
	}
	if states == nil {
		states = map[string]string{}
	}
	if fieldUpdatedAt == nil {
		fieldUpdatedAt = map[string]int64{}
	}
	if diagnoses == nil {
		diagnoses = []string{}
	}
	return &mra.HomepageDTO{
		EncounterNo: r.EncounterNo, Version: r.Version, Status: r.Status,
		Fields: fields, FieldStates: states, Diagnoses: diagnoses,
		FieldUpdatedAtMs: fieldUpdatedAt,
		PrimaryDiagnosis: r.PrimaryDiagnosis, ConfirmedBy: r.ConfirmedBy,
		ConfirmedAtMs: r.ConfirmedAtMs, GeneratedAtMs: r.GeneratedAtMs,
		UpdatedAtMs: r.UpdatedAtMs,
	}, nil
}

func getHomepageBy(
	ctx context.Context, q sqlx.QueryerContext, encounterNo string,
) (*mra.HomepageDTO, error) {
	return getHomepageByLock(ctx, q, encounterNo, false)
}

func getHomepageByLock(
	ctx context.Context,
	q sqlx.QueryerContext,
	encounterNo string,
	lock bool,
) (*mra.HomepageDTO, error) {
	query := `SELECT v.narrative FROM inpatient_documents d
 JOIN document_versions v ON v.document_id=d.document_id
  AND v.version_no=d.current_version
 WHERE d.encounter_no=? AND d.doc_type='HOMEPAGE'`
	if lock {
		query += " FOR UPDATE"
	}
	var narrative string
	if err := sqlx.GetContext(ctx, q, &narrative, query, encounterNo); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, errno.ErrNotFound
		}
		return nil, err
	}
	homepage := &mra.HomepageDTO{}
	if err := json.Unmarshal([]byte(narrative), homepage); err != nil {
		return nil, err
	}
	if homepage.EncounterNo != encounterNo {
		return nil, errno.ErrInternal.WithMsg("homepage document encounter mismatch")
	}
	return homepage, nil
}

func writeHomepageDocumentTx(
	ctx context.Context, tx *sqlx.Tx, homepage *mra.HomepageDTO,
	actorID, reason, requestID string, now int64,
) error {
	if homepage == nil || homepage.EncounterNo == "" || homepage.Version < 1 {
		return errno.ErrInvalidParam
	}
	encounter, err := getEncounterBy(ctx, tx, "encounter_no=?", homepage.EncounterNo, false)
	if err != nil {
		return notFound(err)
	}
	documentID := homepageDocumentID(homepage.EncounterNo)
	versionID := documentID + "_V" + strconv.FormatInt(int64(homepage.Version), 10)
	narrative, err := json.Marshal(homepage)
	if err != nil {
		return err
	}
	documentStatus := "DRAFT"
	if homepage.Status == "CONFIRMED" {
		documentStatus = "SIGNED"
	}
	var existing string
	err = tx.GetContext(ctx, &existing, `SELECT document_id FROM inpatient_documents
 WHERE encounter_no=? AND doc_type='HOMEPAGE' FOR UPDATE`, homepage.EncounterNo)
	if errors.Is(err, sql.ErrNoRows) {
		if _, err := tx.ExecContext(ctx, `INSERT INTO inpatient_documents
 (document_id,encounter_no,case_no,patient_id,doc_type,title,template_id,template_version,
  current_version,status,created_by,request_id,created_at_ms,updated_at_ms)
 VALUES(?,?,?,?,'HOMEPAGE','病案首页','',0,?,?,?,?,?,?)`,
			documentID, homepage.EncounterNo, encounter.CaseNo, encounter.PatientId,
			homepage.Version, documentStatus, actorID, requestID,
			homepage.GeneratedAtMs, now,
		); err != nil {
			return duplicateConflict(err, "homepage document already exists")
		}
	} else if err != nil {
		return err
	} else {
		if _, err := tx.ExecContext(ctx, `UPDATE inpatient_documents SET
 current_version=?,status=?,updated_at_ms=? WHERE document_id=?`,
			homepage.Version, documentStatus, now, existing); err != nil {
			return err
		}
		documentID = existing
		versionID = documentID + "_V" + strconv.FormatInt(int64(homepage.Version), 10)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO document_versions
 (version_id,document_id,version_no,sections_json,narrative,source_type,author_id,
  reason,citations_json,created_at_ms)
 VALUES(?,?,?,?,?,'SYSTEM',?,?,'[]',?)`,
		versionID, documentID, homepage.Version, "{}", string(narrative),
		actorID, reason, now,
	); err != nil {
		return duplicateConflict(err, "homepage version already exists")
	}
	if homepage.Status == "CONFIRMED" {
		sum := sha256.Sum256(narrative)
		if _, err := tx.ExecContext(ctx, `UPDATE document_versions SET
 signed=1,signature_id=?,signer_id=?,signature_statement=?,
 signature_content_hash=?,signed_at_ms=?,signature_request_id=?
 WHERE version_id=?`,
			documentID+"_SIG_"+strconv.FormatInt(int64(homepage.Version), 10),
			homepage.ConfirmedBy, "病案首页已确认", hex.EncodeToString(sum[:]),
			homepage.ConfirmedAtMs, requestID, versionID,
		); err != nil {
			return duplicateConflict(err, "homepage confirmation already applied")
		}
	}
	return nil
}

func (s *Store) GetHomepage(
	ctx context.Context, encounterNo, actorID string,
) (*mra.HomepageDTO, error) {
	if err := s.RequireEncounterAccess(ctx, actorID, encounterNo); err != nil {
		return nil, err
	}
	homepage, err := getHomepageBy(ctx, s.db, encounterNo)
	if errors.Is(err, errno.ErrNotFound) {
		return nil, nil
	}
	return homepage, err
}

func (s *Store) RefreshHomepage(
	ctx context.Context, encounterNo, reason, actorID, requestID, requestPrefix string,
) (*mra.HomepageDTO, error) {
	now := s.now().UnixMilli()
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		if applied, err := s.operationApplied(ctx, tx, requestID, "HOMEPAGE_REFRESH", encounterNo); err != nil {
			return err
		} else if applied {
			return nil
		}
		encounter, err := getEncounterBy(ctx, tx, "encounter_no=?", encounterNo, true)
		if err != nil {
			return notFound(err)
		}
		if err := requireEncounterAccess(ctx, tx, actorID, encounterNo, now); err != nil {
			return err
		}
		if encounter.Status == "ARCHIVED" {
			return errno.ErrInvalidParam.WithMsg("archived homepage is read-only")
		}
		caseRow, err := getCaseBy(ctx, tx, "case_no=?", encounter.CaseNo, false)
		if err != nil {
			return notFound(err)
		}
		profile := &mra.CaseProfile{}
		if err := json.Unmarshal(caseRow.ProfileJSON, profile); err != nil {
			return err
		}
		caseStates := map[string]string{}
		if err := json.Unmarshal(caseRow.FieldStatesJSON, &caseStates); err != nil {
			return err
		}
		var previous *mra.HomepageDTO
		previous, err = getHomepageByLock(ctx, tx, encounterNo, true)
		if err != nil && !errors.Is(err, errno.ErrNotFound) {
			return err
		}
		fields := map[string]string{
			"patient_id":          encounter.PatientId,
			"display_name":        displayField(profile.DisplayName, caseStates["display_name"]),
			"gender":              displayField(profile.Gender, caseStates["gender"]),
			"admission_diagnosis": encounter.AdmissionDiagnosis,
			"department":          encounter.Department,
			"ward_id":             encounter.WardId,
			"attending_doctor_id": encounter.AttendingDoctorId,
			"admitted_at_ms":      strconv.FormatInt(encounter.AdmittedAtMs, 10),
			"discharged_at_ms":    strconv.FormatInt(encounter.DischargedAtMs, 10),
			"outcome":             "",
			"surgery":             "",
			"procedures":          "",
			"prescriptions":       "",
			"expenses":            "",
		}
		fieldStates := map[string]string{
			"patient_id": "AVAILABLE", "display_name": stateOrMissing(caseStates["display_name"]),
			"gender":              stateOrMissing(caseStates["gender"]),
			"admission_diagnosis": stateText(encounter.AdmissionDiagnosis),
			"department":          "AVAILABLE", "ward_id": "AVAILABLE", "attending_doctor_id": "AVAILABLE",
			"admitted_at_ms":   stateNonZero(encounter.AdmittedAtMs),
			"discharged_at_ms": stateNonZero(encounter.DischargedAtMs),
			"outcome":          "MISSING", "surgery": "NOT_CONNECTED", "procedures": "NOT_CONNECTED",
			"prescriptions": "NOT_CONNECTED", "expenses": "NOT_CONNECTED",
		}
		fieldUpdatedAt := make(map[string]int64, len(fields))
		for field := range fields {
			fieldUpdatedAt[field] = now
		}
		diagnoses := []string{}
		primary := ""
		if strings.TrimSpace(encounter.AdmissionDiagnosis) != "" {
			diagnoses = []string{strings.TrimSpace(encounter.AdmissionDiagnosis)}
			primary = diagnoses[0]
		}
		nextVersion := int32(1)
		if previous != nil {
			nextVersion = previous.Version + 1
		}
		next := &mra.HomepageDTO{
			EncounterNo: encounterNo, Version: nextVersion, Status: "DRAFT",
			Fields: fields, FieldStates: fieldStates, Diagnoses: diagnoses,
			PrimaryDiagnosis: primary, FieldUpdatedAtMs: fieldUpdatedAt,
			GeneratedAtMs: now, UpdatedAtMs: now,
		}
		if err := writeHomepageDocumentTx(
			ctx, tx, next, actorID, reason, requestID, now,
		); err != nil {
			return err
		}
		return s.audit(ctx, tx, actorID, "HOMEPAGE_REFRESH", "homepage", encounterNo,
			requestID, map[string]any{"version": nextVersion, "reason": reason}, now)
	})
	if err != nil {
		return nil, err
	}
	return s.GetHomepage(ctx, encounterNo, actorID)
}

func displayField(value, state string) string {
	if state == "" || state == "AVAILABLE" {
		return strings.TrimSpace(value)
	}
	return ""
}

func stateOrMissing(state string) string {
	if state == "AVAILABLE" || state == "KNOWN_NONE" {
		return state
	}
	return "MISSING"
}

func stateText(value string) string {
	if strings.TrimSpace(value) == "" {
		return "MISSING"
	}
	return "AUTO_FILLED"
}

func stateNonZero(value int64) string {
	if value == 0 {
		return "MISSING"
	}
	return "AUTO_FILLED"
}

func (s *Store) UpdateHomepage(
	ctx context.Context,
	homepage *mra.HomepageDTO,
	expectedVersion int32,
	changedFields []string,
	reason, actorID, requestID string,
) (*mra.HomepageDTO, error) {
	now := s.now().UnixMilli()
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		if applied, err := s.operationApplied(ctx, tx, requestID, "HOMEPAGE_UPDATE", homepage.EncounterNo); err != nil {
			return err
		} else if applied {
			return nil
		}
		var encounterAccess struct {
			Status string `db:"status"`
		}
		if err := tx.GetContext(ctx, &encounterAccess, `SELECT status
 FROM inpatient_encounters WHERE encounter_no=?`, homepage.EncounterNo); err != nil {
			return notFound(err)
		}
		if err := requireEncounterAccess(ctx, tx, actorID, homepage.EncounterNo, now); err != nil {
			return err
		}
		if encounterAccess.Status == "ARCHIVED" {
			return errno.ErrInvalidParam.WithMsg("archived homepage is read-only")
		}
		current, err := getHomepageByLock(ctx, tx, homepage.EncounterNo, true)
		if err != nil {
			return err
		}
		if current.Version != expectedVersion {
			return errno.ErrSessionBusy.WithMsg("homepage version conflict")
		}
		changed := false
		for _, field := range changedFields {
			if value, ok := homepage.Fields[field]; ok && current.Fields[field] != value {
				current.Fields[field] = value
				changed = true
			}
			if state, ok := homepage.FieldStates[field]; ok && current.FieldStates[field] != state {
				current.FieldStates[field] = state
				changed = true
			}
		}
		if !changed {
			return errno.ErrInvalidParam.WithMsg("no homepage fields changed")
		}
		nextVersion := current.Version + 1
		current.Version = nextVersion
		current.Status = "DRAFT"
		current.ConfirmedBy = ""
		current.ConfirmedAtMs = 0
		current.UpdatedAtMs = now
		if current.FieldUpdatedAtMs == nil {
			current.FieldUpdatedAtMs = map[string]int64{}
		}
		for _, field := range changedFields {
			current.FieldUpdatedAtMs[field] = now
		}
		if err := writeHomepageDocumentTx(
			ctx, tx, current, actorID, reason, requestID, now,
		); err != nil {
			return err
		}
		return s.audit(ctx, tx, actorID, "HOMEPAGE_UPDATE", "homepage", homepage.EncounterNo,
			requestID, map[string]any{"version": nextVersion, "changed_fields": changedFields}, now)
	})
	if err != nil {
		return nil, err
	}
	return s.GetHomepage(ctx, homepage.EncounterNo, actorID)
}

func (s *Store) ConfirmHomepage(
	ctx context.Context,
	encounterNo string,
	expectedVersion int32,
	primary string,
	diagnoses []string,
	reason, actorID, requestID string,
) (*mra.HomepageDTO, error) {
	now := s.now().UnixMilli()
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		if applied, err := s.operationApplied(ctx, tx, requestID, "HOMEPAGE_CONFIRM", encounterNo); err != nil {
			return err
		} else if applied {
			return nil
		}
		current, err := getHomepageByLock(ctx, tx, encounterNo, true)
		if err != nil {
			return err
		}
		var access struct {
			Status string `db:"status"`
		}
		if err := tx.GetContext(ctx, &access, `SELECT status
 FROM inpatient_encounters WHERE encounter_no=?`, encounterNo); err != nil {
			return err
		}
		if err := requireEncounterAccess(ctx, tx, actorID, encounterNo, now); err != nil {
			return err
		}
		if access.Status == "ARCHIVED" {
			return errno.ErrInvalidParam.WithMsg("archived homepage is read-only")
		}
		if current.Version != expectedVersion {
			return errno.ErrSessionBusy.WithMsg("homepage version conflict")
		}
		if !slices.Contains(diagnoses, primary) {
			return errno.ErrInvalidParam.WithMsg("primary diagnosis must be in discharge diagnoses")
		}
		if current.FieldUpdatedAtMs == nil {
			current.FieldUpdatedAtMs = map[string]int64{}
		}
		current.FieldUpdatedAtMs["diagnoses"] = now
		current.FieldUpdatedAtMs["primary_diagnosis"] = now
		current.Version++
		current.Status, current.Diagnoses, current.PrimaryDiagnosis = "CONFIRMED", diagnoses, primary
		current.ConfirmedBy, current.ConfirmedAtMs, current.UpdatedAtMs = actorID, now, now
		if err := writeHomepageDocumentTx(
			ctx, tx, current, actorID, reason, requestID, now,
		); err != nil {
			return err
		}
		return s.audit(ctx, tx, actorID, "HOMEPAGE_CONFIRM", "homepage", encounterNo,
			requestID, map[string]any{"primary_diagnosis": primary, "reason": reason}, now)
	})
	if err != nil {
		return nil, err
	}
	return s.GetHomepage(ctx, encounterNo, actorID)
}

type standardPackageRow struct {
	PackageId       string `db:"package_id"`
	PackageKind     string `db:"package_kind"`
	Name            string `db:"name"`
	Version         string `db:"version"`
	StandardProfile string `db:"standard_profile"`
	Source          string `db:"source"`
	Status          string `db:"status"`
	Demo            bool   `db:"demo"`
	CreatedAtMs     int64  `db:"created_at_ms"`
}

func (r standardPackageRow) dto() *mra.StandardPackageDTO {
	return &mra.StandardPackageDTO{
		PackageId: r.PackageId, PackageKind: r.PackageKind, Name: r.Name,
		Version: r.Version, StandardProfile: r.StandardProfile, Source: r.Source,
		Status: r.Status, Demo: r.Demo, CreatedAtMs: r.CreatedAtMs,
	}
}

const standardPackageSelect = `SELECT package_id,package_kind,name,version,standard_profile,
 source,status,demo,created_at_ms FROM standard_packages`

func (s *Store) ImportStandardPackage(
	ctx context.Context,
	item *mra.StandardPackageDTO,
	contentJSON, actorID, requestID string,
) (*mra.StandardPackageDTO, error) {
	if existing, err := s.packageByRequest(ctx, requestID); err == nil {
		return existing, nil
	} else if !errors.Is(err, errno.ErrNotFound) {
		return nil, err
	}
	if !strings.HasPrefix(strings.TrimSpace(contentJSON), "{") {
		return nil, errno.ErrInvalidParam.WithMsg("package content must be a JSON object")
	}
	var content struct {
		Items []struct {
			Code            string            `json:"code"`
			Term            string            `json:"term"`
			Synonyms        []string          `json:"synonyms"`
			DocType         string            `json:"doc_type"`
			Name            string            `json:"name"`
			Sections        []string          `json:"sections"`
			DueMinutes      int32             `json:"due_minutes"`
			DepartmentName  string            `json:"department_name"`
			DiseaseCode     string            `json:"disease_code"`
			DefaultSections map[string]string `json:"default_sections"`
			DataSources     map[string]string `json:"data_sources"`
			AISections      []string          `json:"ai_sections"`
			AllowedRoles    []string          `json:"allowed_roles"`
			BoundRuleCodes  []string          `json:"bound_rule_codes"`
			Version         int32             `json:"version"`
			Title           string            `json:"title"`
			Description     string            `json:"description"`
			Category        string            `json:"category"`
			Severity        string            `json:"severity"`
			Blocking        bool              `json:"blocking"`
			Config          map[string]any    `json:"config"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(contentJSON), &content); err != nil {
		return nil, errno.ErrInvalidParam.WithMsg("invalid package content")
	}
	if item.PackageKind == "ICD10" || item.PackageKind == "TERMINOLOGY" {
		if len(content.Items) == 0 {
			return nil, errno.ErrInvalidParam.WithMsg("catalog package requires items")
		}
		seenCodes := make(map[string]struct{}, len(content.Items))
		for _, entry := range content.Items {
			code, term := strings.TrimSpace(entry.Code), strings.TrimSpace(entry.Term)
			if code == "" || len(code) > 64 || term == "" || len([]rune(term)) > 256 {
				return nil, errno.ErrInvalidParam.WithMsg("invalid ICD catalog item")
			}
			if _, duplicate := seenCodes[code]; duplicate {
				return nil, errno.ErrInvalidParam.WithMsg("duplicate ICD code")
			}
			seenCodes[code] = struct{}{}
		}
	}
	now := s.now().UnixMilli()
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO standard_packages
 (package_id,package_kind,name,version,standard_profile,source,content_json,status,demo,
 created_by,request_id,created_at_ms) VALUES(?,?,?,?,'DEMO_CASE_V1',?,?,'ACTIVE',?,?,?,?)`,
			item.PackageId, item.PackageKind, item.Name, item.Version, item.Source,
			contentJSON, item.Demo, actorID, requestID, now); err != nil {
			return duplicateConflict(err, "standard package version already exists")
		}
		if item.PackageKind == "ICD10" || item.PackageKind == "TERMINOLOGY" {
			for _, entry := range content.Items {
				synonyms, _ := jsonValue(entry.Synonyms)
				if _, err := tx.ExecContext(ctx, `INSERT INTO standard_catalog_items
 (package_id,item_code,term,synonyms_json,active) VALUES(?,?,?,?,1)`,
					item.PackageId, entry.Code, entry.Term, synonyms); err != nil {
					return err
				}
			}
		}
		if item.PackageKind == "TEMPLATE" {
			if len(content.Items) == 0 {
				return errno.ErrInvalidParam.WithMsg("template package requires items")
			}
			for index, entry := range content.Items {
				sections := cleanStringList(entry.Sections)
				if !validPackageText(entry.DocType, 64) || !validPackageText(entry.Name, 128) ||
					len(sections) == 0 || entry.DueMinutes < 0 {
					return errno.ErrInvalidParam.WithMsg("invalid template package item")
				}
				var latestVersion int32
				if err := tx.GetContext(ctx, &latestVersion, `SELECT COALESCE(MAX(version),0)
 FROM document_templates WHERE doc_type=?`, entry.DocType); err != nil {
					return err
				}
				sectionsJSON, _ := jsonValue(sections)
				defaultJSON, _ := jsonValue(entry.DefaultSections)
				sourcesJSON, _ := jsonValue(entry.DataSources)
				aiJSON, _ := jsonValue(entry.AISections)
				rolesJSON, _ := jsonValue(entry.AllowedRoles)
				rulesJSON, _ := jsonValue(entry.BoundRuleCodes)
				if _, err := tx.ExecContext(ctx, `INSERT INTO document_templates
 (template_id,doc_type,name,department_name,disease_code,standard_profile,version,sections_json,
 default_sections_json,data_sources_json,ai_sections_json,allowed_roles_json,bound_rule_codes_json,
 due_minutes,published,request_id,created_at_ms)
 VALUES(?,?,?,?,?,'DEMO_CASE_V1',?,?,?,?,?,?,?,?,1,?,?)`,
					newID("TPL_"), strings.TrimSpace(entry.DocType), strings.TrimSpace(entry.Name),
					strings.TrimSpace(entry.DepartmentName), strings.TrimSpace(entry.DiseaseCode),
					latestVersion+1, sectionsJSON, defaultJSON, sourcesJSON, aiJSON, rolesJSON, rulesJSON,
					entry.DueMinutes, fmt.Sprintf("%s:TPL:%d", requestID, index), now); err != nil {
					return duplicateConflict(err, "template package item conflicts with an existing version")
				}
			}
		}
		if item.PackageKind == "QC_RULE" {
			if len(content.Items) == 0 {
				return errno.ErrInvalidParam.WithMsg("quality rule package requires items")
			}
			for _, entry := range content.Items {
				if !validPackageText(entry.Code, 64) || entry.Version <= 0 ||
					!slices.Contains([]string{"BLOCKER", "WARNING", "INFO"}, entry.Severity) {
					return errno.ErrInvalidParam.WithMsg("invalid quality rule package item")
				}
				config := entry.Config
				if config == nil {
					config = map[string]any{}
				}
				configJSON, _ := jsonValue(config)
				title := strings.TrimSpace(entry.Title)
				if title == "" {
					title = strings.TrimSpace(entry.Term)
				}
				if _, err := tx.ExecContext(ctx, `INSERT INTO quality_rules
 (rule_id,rule_code,version,standard_profile,category,title,description,severity,blocking,
 enabled,config_json,demo,created_at_ms)
 VALUES(?,?,?,'DEMO_CASE_V1',?,?,?,?,?,1,?,?,?)`,
					newID("QR_"), strings.TrimSpace(entry.Code), entry.Version,
					strings.TrimSpace(entry.Category), title, strings.TrimSpace(entry.Description),
					entry.Severity, entry.Blocking, configJSON, item.Demo, now); err != nil {
					return duplicateConflict(err, "quality rule version already exists")
				}
			}
		}
		return s.audit(ctx, tx, actorID, "STANDARD_PACKAGE_IMPORT", "standard_package",
			item.PackageId, requestID, map[string]any{
				"kind": item.PackageKind, "version": item.Version, "items": len(content.Items),
			}, now)
	})
	if err != nil {
		return nil, err
	}
	item.Status, item.StandardProfile, item.CreatedAtMs = "ACTIVE", "DEMO_CASE_V1", now
	return item, nil
}

func (s *Store) packageByRequest(ctx context.Context, requestID string) (*mra.StandardPackageDTO, error) {
	var row standardPackageRow
	if err := s.db.GetContext(ctx, &row,
		standardPackageSelect+" WHERE request_id=?", requestID); err != nil {
		return nil, notFound(err)
	}
	return row.dto(), nil
}

func (s *Store) ListStandardPackages(
	ctx context.Context, kind string, includeDisabled bool, limit, offset int32,
) ([]*mra.StandardPackageDTO, error) {
	query := standardPackageSelect + " WHERE 1=1"
	args := []any{}
	if kind != "" {
		query += " AND package_kind=?"
		args = append(args, kind)
	}
	if !includeDisabled {
		query += " AND status='ACTIVE'"
	}
	query += " ORDER BY created_at_ms DESC,package_id DESC LIMIT ? OFFSET ?"
	args = append(args, limit, offset)
	var rows []standardPackageRow
	if err := sqlx.SelectContext(ctx, s.db, &rows, query, args...); err != nil {
		return nil, err
	}
	out := make([]*mra.StandardPackageDTO, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.dto())
	}
	return out, nil
}

func (s *Store) SuggestTerminology(
	ctx context.Context, term, catalogVersion string, limit int32,
) ([]*mra.CatalogTermDTO, error) {
	query := `SELECT i.item_code,i.term,i.synonyms_json,p.version
 FROM standard_catalog_items i JOIN standard_packages p ON p.package_id=i.package_id
 WHERE p.package_kind='TERMINOLOGY' AND p.status='ACTIVE' AND i.active=1`
	args := []any{}
	if catalogVersion != "" {
		query += " AND p.version=?"
		args = append(args, catalogVersion)
	}
	query += " ORDER BY p.created_at_ms DESC,i.term,i.item_code"
	var rows []struct {
		Code         string `db:"item_code"`
		Term         string `db:"term"`
		SynonymsJSON []byte `db:"synonyms_json"`
		Version      string `db:"version"`
	}
	if err := sqlx.SelectContext(ctx, s.db, &rows, query, args...); err != nil {
		return nil, err
	}
	needle := strings.ToLower(strings.TrimSpace(term))
	result := make([]*mra.CatalogTermDTO, 0, limit)
	for _, row := range rows {
		var synonyms []string
		_ = json.Unmarshal(row.SynonymsJSON, &synonyms)
		matched := strings.Contains(strings.ToLower(row.Term), needle)
		if !matched {
			for _, synonym := range synonyms {
				if strings.Contains(strings.ToLower(synonym), needle) {
					matched = true
					break
				}
			}
		}
		if !matched {
			continue
		}
		result = append(result, &mra.CatalogTermDTO{
			Code: row.Code, Term: row.Term, Synonyms: synonyms,
			CatalogVersion: row.Version,
		})
		if int32(len(result)) >= limit {
			break
		}
	}
	return result, nil
}

func (s *Store) SuggestIcdMappings(
	ctx context.Context,
	encounterNo, diagnosis, role, catalogVersion, actorID, requestID string,
) ([]*mra.IcdSuggestionDTO, error) {
	now := s.now().UnixMilli()
	result := []*mra.IcdSuggestionDTO{}
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		if applied, err := s.operationApplied(ctx, tx, requestID, "ICD_SUGGEST", encounterNo); err != nil {
			return err
		} else if applied {
			return nil
		}
		encounter, err := getEncounterBy(ctx, tx, "encounter_no=?", encounterNo, true)
		if err != nil {
			return notFound(err)
		}
		if err := requireEncounterAccess(ctx, tx, actorID, encounterNo, now); err != nil {
			return err
		}
		if encounter.Status == "ARCHIVED" {
			return errno.ErrInvalidParam.WithMsg("archived encounter is read-only")
		}
		var packageID string
		if catalogVersion == "" {
			err := tx.GetContext(ctx, &packageID, `SELECT package_id FROM standard_packages
 WHERE package_kind='ICD10' AND status='ACTIVE' ORDER BY created_at_ms DESC LIMIT 1`)
			if err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					return errno.ErrNotFound.WithMsg("ICD catalog is unavailable")
				}
				return err
			}
		} else {
			if err := tx.GetContext(ctx, &packageID, `SELECT package_id FROM standard_packages
 WHERE package_kind='ICD10' AND version=? AND status='ACTIVE'`, catalogVersion); err != nil {
				return notFound(err)
			}
		}
		var items []struct {
			Code         string `db:"item_code"`
			Term         string `db:"term"`
			SynonymsJSON []byte `db:"synonyms_json"`
		}
		if err := sqlx.SelectContext(ctx, tx, &items, `SELECT item_code,term,synonyms_json
 FROM standard_catalog_items WHERE package_id=? AND active=1 ORDER BY item_code`, packageID); err != nil {
			return err
		}
		bestCode, bestConfidence, bestEvidence := "", 0.0, ""
		normalized := strings.TrimSpace(diagnosis)
		for _, item := range items {
			var synonyms []string
			_ = json.Unmarshal(item.SynonymsJSON, &synonyms)
			if normalized == item.Term || slices.Contains(synonyms, normalized) {
				confidence := 1.0
				if normalized != item.Term {
					confidence = 0.95
				}
				if confidence > bestConfidence {
					bestCode, bestConfidence = item.Code, confidence
					bestEvidence = "diagnosis=" + normalized + ";catalog=" + catalogVersion
				}
			}
		}
		status := "UNMAPPED"
		if bestCode != "" {
			status = "SUGGESTED"
		}
		suggestion := &mra.IcdSuggestionDTO{
			MappingId: newID("ICD_"), EncounterNo: encounterNo, Diagnosis: normalized,
			DiagnosisRole: role, Code: bestCode, CatalogVersion: catalogVersion,
			Confidence: bestConfidence, Source: "DETERMINISTIC", Status: status,
			Evidence: bestEvidence, CreatedAtMs: now,
		}
		if suggestion.CatalogVersion == "" {
			_ = tx.GetContext(ctx, &suggestion.CatalogVersion, `SELECT version FROM standard_packages
 WHERE package_id=?`, packageID)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO icd_mappings
 (mapping_id,encounter_no,diagnosis,diagnosis_role,code,catalog_version,confidence,
 source,status,evidence,request_id,created_at_ms)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
			suggestion.MappingId, encounterNo, normalized, role, bestCode,
			suggestion.CatalogVersion, bestConfidence, "DETERMINISTIC", status,
			bestEvidence, requestID, now); err != nil {
			return duplicateConflict(err, "ICD suggestion request already applied")
		}
		if err := s.audit(ctx, tx, actorID, "ICD_SUGGEST", "encounter", encounterNo,
			requestID, map[string]any{
				"mapping_id": suggestion.MappingId, "status": status, "code": bestCode,
			}, now); err != nil {
			return err
		}
		result = append(result, suggestion)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func (s *Store) ConfirmIcdMapping(
	ctx context.Context,
	mappingID, code, catalogVersion, reason, actorID, requestID string,
) (*mra.IcdSuggestionDTO, error) {
	now := s.now().UnixMilli()
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		if applied, err := s.operationApplied(ctx, tx, requestID, "ICD_CONFIRM", mappingID); err != nil {
			return err
		} else if applied {
			return nil
		}
		var row struct {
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
			RevisionsJSON  []byte  `db:"revisions_json"`
		}
		if err := sqlx.GetContext(ctx, tx, &row, `SELECT mapping_id,encounter_no,diagnosis,
 diagnosis_role,code,catalog_version,confidence,source,status,evidence,confirmed_by,
  confirmed_at_ms,created_at_ms,revisions_json FROM icd_mappings
  WHERE mapping_id=? FOR UPDATE`, mappingID); err != nil {
			return notFound(err)
		}
		var encounterAccess struct {
			Status string `db:"status"`
		}
		if err := tx.GetContext(ctx, &encounterAccess, `SELECT status
 FROM inpatient_encounters WHERE encounter_no=?`, row.EncounterNo); err != nil {
			return err
		}
		if err := requireEncounterAccess(ctx, tx, actorID, row.EncounterNo, now); err != nil {
			return err
		}
		if encounterAccess.Status == "ARCHIVED" {
			return errno.ErrInvalidParam.WithMsg("archived ICD mapping is read-only")
		}
		if catalogVersion == "" {
			catalogVersion = row.CatalogVersion
		}
		var count int
		if err := tx.GetContext(ctx, &count, `SELECT COUNT(*) FROM standard_catalog_items i
 JOIN standard_packages p ON p.package_id=i.package_id
 WHERE p.package_kind='ICD10' AND p.status='ACTIVE' AND p.version=? AND i.item_code=? AND i.active=1`,
			catalogVersion, code); err != nil {
			return err
		}
		if count != 1 && code != "" {
			return errno.ErrInvalidParam.WithMsg("code is not in selected ICD catalog")
		}
		revisions, err := decodeICDRevisionRecords(row.RevisionsJSON)
		if err != nil {
			return err
		}
		revisions = append(revisions, icdMappingRevisionRecord{
			RevisionId:           newID("ICDR_"),
			BeforeCode:           row.Code,
			AfterCode:            code,
			BeforeCatalogVersion: row.CatalogVersion,
			AfterCatalogVersion:  catalogVersion,
			BeforeStatus:         row.Status,
			AfterStatus:          "CONFIRMED",
			ActorId:              actorID,
			Reason:               reason,
			RequestId:            requestID,
			CreatedAtMs:          now,
		})
		revisionsJSON, err := jsonValue(revisions)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE icd_mappings SET
 code=?,catalog_version=?,source='DOCTOR',status='CONFIRMED',confirmed_by=?,
 confirmed_at_ms=?,revisions_json=? WHERE mapping_id=?`,
			code, catalogVersion, actorID, now, revisionsJSON, mappingID); err != nil {
			return err
		}
		row.Code, row.CatalogVersion, row.Source, row.Status = code, catalogVersion, "DOCTOR", "CONFIRMED"
		row.ConfirmedBy, row.ConfirmedAtMs = actorID, now
		return s.audit(ctx, tx, actorID, "ICD_CONFIRM", "icd_mapping", mappingID,
			requestID, map[string]any{"code": code, "catalog_version": catalogVersion, "reason": reason}, now)
	})
	if err != nil {
		return nil, err
	}
	var row struct {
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
	if err := sqlx.GetContext(ctx, s.db, &row, `SELECT mapping_id,encounter_no,diagnosis,
 diagnosis_role,code,catalog_version,confidence,source,status,evidence,confirmed_by,
 confirmed_at_ms,created_at_ms FROM icd_mappings WHERE mapping_id=?`, mappingID); err != nil {
		return nil, notFound(err)
	}
	return &mra.IcdSuggestionDTO{
		MappingId: row.MappingId, EncounterNo: row.EncounterNo, Diagnosis: row.Diagnosis,
		DiagnosisRole: row.DiagnosisRole, Code: row.Code, CatalogVersion: row.CatalogVersion,
		Confidence: row.Confidence, Source: row.Source, Status: row.Status,
		Evidence: row.Evidence, ConfirmedBy: row.ConfirmedBy,
		ConfirmedAtMs: row.ConfirmedAtMs, CreatedAtMs: row.CreatedAtMs,
	}, nil
}

type icdMappingRevisionRecord struct {
	RevisionId           string `json:"revision_id"`
	BeforeCode           string `json:"before_code"`
	AfterCode            string `json:"after_code"`
	BeforeCatalogVersion string `json:"before_catalog_version"`
	AfterCatalogVersion  string `json:"after_catalog_version"`
	BeforeStatus         string `json:"before_status"`
	AfterStatus          string `json:"after_status"`
	ActorId              string `json:"actor_id"`
	Reason               string `json:"reason"`
	RequestId            string `json:"request_id"`
	CreatedAtMs          int64  `json:"created_at_ms"`
}

func decodeICDRevisionRecords(raw []byte) ([]icdMappingRevisionRecord, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return []icdMappingRevisionRecord{}, nil
	}
	var records []icdMappingRevisionRecord
	if err := json.Unmarshal(raw, &records); err != nil {
		return nil, err
	}
	return records, nil
}

func cleanStringList(values []string) []string {
	result := make([]string, 0, len(values))
	seen := map[string]struct{}{}
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, duplicate := seen[value]; duplicate {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}

func validPackageText(value string, max int) bool {
	value = strings.TrimSpace(value)
	return value != "" && len([]rune(value)) <= max
}
