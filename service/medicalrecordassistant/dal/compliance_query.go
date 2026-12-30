package dal

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"sort"

	"github.com/jmoiron/sqlx"
	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
)

type auditEventRow struct {
	AuditId      string `db:"audit_id"`
	ActorId      string `db:"actor_id"`
	Action       string `db:"action"`
	ResourceType string `db:"resource_type"`
	ResourceId   string `db:"resource_id"`
	RequestId    string `db:"request_id"`
	DetailsJSON  []byte `db:"details_json"`
	CreatedAtMs  int64  `db:"created_at_ms"`
}

func (s *Store) ListInpatientAudit(
	ctx context.Context, fromMS, toMS int64, action, resourceType, resourceID string,
	limit, offset int32,
) ([]*mra.InpatientAuditEventDTO, error) {
	query := `SELECT audit_id,actor_id,action,resource_type,resource_id,request_id,
 details_json,created_at_ms FROM audit_events WHERE created_at_ms>=? AND created_at_ms<=?`
	args := []any{fromMS, toMS}
	for _, filter := range []struct {
		value  string
		clause string
	}{
		{action, " AND action=?"}, {resourceType, " AND resource_type=?"},
		{resourceID, " AND resource_id=?"},
	} {
		if filter.value != "" {
			query += filter.clause
			args = append(args, filter.value)
		}
	}
	query += " ORDER BY created_at_ms DESC,audit_id DESC LIMIT ? OFFSET ?"
	args = append(args, limit, offset)
	var rows []auditEventRow
	if err := sqlx.SelectContext(ctx, s.db, &rows, query, args...); err != nil {
		return nil, err
	}
	out := make([]*mra.InpatientAuditEventDTO, 0, len(rows))
	for _, row := range rows {
		out = append(out, &mra.InpatientAuditEventDTO{
			AuditId: row.AuditId, ActorId: row.ActorId, Action: row.Action,
			ResourceType: row.ResourceType, ResourceId: row.ResourceId,
			RequestId: row.RequestId, DetailsJson: string(row.DetailsJSON),
			CreatedAtMs: row.CreatedAtMs,
		})
	}
	return out, nil
}

type caseRevisionRecord struct {
	RevisionId       string `json:"revision_id"`
	Version          int64  `json:"version"`
	SourceType       string `json:"source_type"`
	ActorId          string `json:"actor_id"`
	Reason           string `json:"reason"`
	ChangedFieldsRaw string `json:"changed_fields_json"`
	BeforeJSON       string `json:"before_json"`
	AfterJSON        string `json:"after_json"`
	RequestId        string `json:"request_id"`
	CreatedAtMs      int64  `json:"created_at_ms"`
}

func decodeCaseRevisionRecords(raw []byte) ([]caseRevisionRecord, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return []caseRevisionRecord{}, nil
	}
	var records []caseRevisionRecord
	if err := json.Unmarshal(raw, &records); err != nil {
		return nil, err
	}
	return records, nil
}

func (s *Store) ListCaseRevisions(
	ctx context.Context, caseNo string, limit, offset int32,
) ([]*mra.CaseRevisionDTO, error) {
	var raw []byte
	if err := s.db.GetContext(ctx, &raw, `SELECT revisions_json FROM inpatient_cases
 WHERE case_no=?`, caseNo); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return []*mra.CaseRevisionDTO{}, nil
		}
		return nil, err
	}
	records, err := decodeCaseRevisionRecords(raw)
	if err != nil {
		return nil, err
	}
	sort.Slice(records, func(i, j int) bool {
		if records[i].Version == records[j].Version {
			return records[i].RevisionId > records[j].RevisionId
		}
		return records[i].Version > records[j].Version
	})
	start := int(offset)
	if start >= len(records) {
		return []*mra.CaseRevisionDTO{}, nil
	}
	end := start + int(limit)
	if end > len(records) {
		end = len(records)
	}
	out := make([]*mra.CaseRevisionDTO, 0, end-start)
	for _, row := range records[start:end] {
		var changed []string
		_ = json.Unmarshal([]byte(row.ChangedFieldsRaw), &changed)
		out = append(out, &mra.CaseRevisionDTO{
			RevisionId: row.RevisionId, CaseNo: caseNo, Version: row.Version,
			SourceType: row.SourceType, ActorId: row.ActorId, Reason: row.Reason,
			ChangedFields: changed, BeforeJson: row.BeforeJSON,
			AfterJson: row.AfterJSON, RequestId: row.RequestId,
			CreatedAtMs: row.CreatedAtMs,
		})
	}
	return out, nil
}
