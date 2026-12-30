package dal

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/jmoiron/sqlx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/dbx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type documentDraftDeleteReplay struct {
	deletedVersion int32
	deletedAtMS    int64
}

func (s *Store) documentDraftDeleteReplay(
	ctx context.Context, q sqlx.QueryerContext, requestID, documentID string,
) (documentDraftDeleteReplay, bool, error) {
	var row struct {
		DetailsJSON []byte `db:"details_json"`
		CreatedAtMs int64  `db:"created_at_ms"`
	}
	if err := sqlx.GetContext(ctx, q, &row, `SELECT details_json,created_at_ms
 FROM audit_events WHERE request_id=? AND action='DOCUMENT_DELETE_DRAFT' AND resource_id=?`,
		requestID, documentID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return documentDraftDeleteReplay{}, false, nil
		}
		return documentDraftDeleteReplay{}, false, err
	}
	replay := documentDraftDeleteReplay{deletedAtMS: row.CreatedAtMs}
	var details map[string]any
	if json.Unmarshal(row.DetailsJSON, &details) == nil {
		if value, ok := details["deleted_version"].(float64); ok && value > 0 {
			replay.deletedVersion = int32(value)
		}
	}
	return replay, true, nil
}

func (s *Store) DeleteDocumentDraft(
	ctx context.Context,
	documentID string,
	expectedVersion int64,
	reason, actorID, requestID string,
) (int32, int64, error) {
	now := s.now().UnixMilli()
	var deletedVersion int32
	var deletedAtMS int64
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		if replay, ok, err := s.documentDraftDeleteReplay(
			ctx, tx, requestID, documentID,
		); err != nil {
			return err
		} else if ok {
			deletedVersion = replay.deletedVersion
			if deletedVersion <= 0 {
				deletedVersion = int32(expectedVersion)
			}
			deletedAtMS = replay.deletedAtMS
			return nil
		}
		if strings.HasPrefix(documentID, "HOME_") {
			return errno.ErrInvalidParam.WithMsg("homepage cannot be deleted")
		}
		row, err := getDocumentBy(ctx, tx, "document_id=?", documentID, true)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				if replay, ok, replayErr := s.documentDraftDeleteReplay(
					ctx, tx, requestID, documentID,
				); replayErr != nil {
					return replayErr
				} else if ok {
					deletedVersion = replay.deletedVersion
					if deletedVersion <= 0 {
						deletedVersion = int32(expectedVersion)
					}
					deletedAtMS = replay.deletedAtMS
					return nil
				}
			}
			return notFound(err)
		}
		if row.DocType == "HOMEPAGE" {
			return errno.ErrInvalidParam.WithMsg("homepage cannot be deleted")
		}
		var encounterStatus string
		if err := tx.GetContext(ctx, &encounterStatus, `SELECT status
 FROM inpatient_encounters WHERE encounter_no=?`, row.EncounterNo); err != nil {
			return notFound(err)
		}
		if encounterStatus == "ARCHIVED" {
			return errno.ErrInvalidParam.WithMsg("archived encounter cannot delete documents")
		}
		if int64(row.CurrentVersion) != expectedVersion {
			return errno.ErrSessionBusy.WithMsg("document version conflict")
		}
		switch row.Status {
		case "DRAFT", "GENERATED", "QC_BLOCKED", "READY_TO_SUBMIT":
		case "SUBMITTED":
			return errno.ErrInvalidParam.WithMsg(
				"submitted document cannot be deleted; sign it instead",
			)
		case "SIGNED", "ARCHIVED":
			return errno.ErrInvalidParam.WithMsg(
				"signed or archived document cannot be deleted; revise instead",
			)
		default:
			return errno.ErrInvalidParam.WithMsg(
				"only draft, generated, qc-blocked or ready-to-submit documents can be deleted",
			)
		}
		var signedVersions int
		if err := tx.GetContext(ctx, &signedVersions, `SELECT COUNT(*)
 FROM document_versions WHERE document_id=?
 AND (signed=1 OR signature_id<>'' OR signed_at_ms>0)`, documentID); err != nil {
			return err
		}
		if signedVersions > 0 {
			return errno.ErrInvalidParam.WithMsg(
				"document has signed versions and cannot be deleted; revise instead",
			)
		}
		var inFlightTasks int
		if err := tx.GetContext(ctx, &inFlightTasks, `SELECT
 (SELECT COUNT(*) FROM document_generation_tasks
  WHERE document_id=? AND status IN ('PENDING','PROCESSING')) +
 (SELECT COUNT(*) FROM quality_ai_tasks
  WHERE document_id=? AND status IN ('PENDING','PROCESSING'))`,
			documentID, documentID); err != nil {
			return err
		}
		if inFlightTasks > 0 {
			return errno.ErrSessionBusy.WithMsg("document has an in-flight AI task")
		}
		deleteRows := func(query string, args ...any) (int64, error) {
			result, err := tx.ExecContext(ctx, query, args...)
			if err != nil {
				return 0, err
			}
			return result.RowsAffected()
		}
		deletedDefects, err := deleteRows(
			`DELETE FROM quality_defects WHERE document_id=?`, documentID,
		)
		if err != nil {
			return err
		}
		deletedQualityAITasks, err := deleteRows(
			`DELETE FROM quality_ai_tasks WHERE document_id=?`, documentID,
		)
		if err != nil {
			return err
		}
		deletedQualityRuns, err := deleteRows(
			`DELETE FROM quality_runs WHERE document_id=?`, documentID,
		)
		if err != nil {
			return err
		}
		deletedGenerationTasks, err := deleteRows(
			`DELETE FROM document_generation_tasks
 WHERE document_id=? OR result_document_id=?`, documentID, documentID,
		)
		if err != nil {
			return err
		}
		deletedVersions, err := deleteRows(
			`DELETE FROM document_versions WHERE document_id=?`, documentID,
		)
		if err != nil {
			return err
		}
		result, err := tx.ExecContext(ctx, `DELETE FROM inpatient_documents
 WHERE document_id=? AND current_version=?`, documentID, expectedVersion)
		if err != nil {
			return err
		}
		if err := dbx.MustAffectOne(result); err != nil {
			return err
		}
		if err := s.event(
			ctx, tx, row.EncounterNo, "DOCUMENT_DRAFT_DELETED",
			map[string]any{
				"document_id": documentID, "doc_type": row.DocType,
				"title": row.Title, "version": row.CurrentVersion,
				"status": row.Status, "reason": reason,
			},
			now, now, actorID, requestID,
		); err != nil {
			return err
		}
		if err := s.audit(
			ctx, tx, actorID, "DOCUMENT_DELETE_DRAFT", "document", documentID,
			requestID, map[string]any{
				"document_id": documentID, "doc_type": row.DocType, "title": row.Title,
				"deleted_version": row.CurrentVersion, "deleted_status": row.Status,
				"reason": reason, "deleted_versions": deletedVersions,
				"deleted_quality_runs":     deletedQualityRuns,
				"deleted_quality_ai_tasks": deletedQualityAITasks,
				"deleted_defects":          deletedDefects,
				"deleted_generation_tasks": deletedGenerationTasks,
			}, now,
		); err != nil {
			return err
		}
		deletedVersion = row.CurrentVersion
		deletedAtMS = now
		return nil
	})
	if err != nil {
		return 0, 0, err
	}
	return deletedVersion, deletedAtMS, nil
}
