package dal

import (
	"context"
	"encoding/json"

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

type caseRevisionRow struct {
	RevisionId    string `db:"revision_id"`
	CaseNo        string `db:"case_no"`
	Version       int64  `db:"version"`
	SourceType    string `db:"source_type"`
	ActorId       string `db:"actor_id"`
	Reason        string `db:"reason"`
	ChangedFields []byte `db:"changed_fields_json"`
	BeforeJSON    []byte `db:"before_json"`
	AfterJSON     []byte `db:"after_json"`
	RequestId     string `db:"request_id"`
	CreatedAtMs   int64  `db:"created_at_ms"`
}

func (s *Store) ListCaseRevisions(
	ctx context.Context, caseNo string, limit, offset int32,
) ([]*mra.CaseRevisionDTO, error) {
	var rows []caseRevisionRow
	if err := sqlx.SelectContext(ctx, s.db, &rows, `SELECT revision_id,case_no,
 version,source_type,actor_id,reason,changed_fields_json,before_json,after_json,
 request_id,created_at_ms FROM case_revisions WHERE case_no=?
 ORDER BY version DESC,revision_id DESC LIMIT ? OFFSET ?`,
		caseNo, limit, offset); err != nil {
		return nil, err
	}
	out := make([]*mra.CaseRevisionDTO, 0, len(rows))
	for _, row := range rows {
		var changed []string
		_ = json.Unmarshal(row.ChangedFields, &changed)
		out = append(out, &mra.CaseRevisionDTO{
			RevisionId: row.RevisionId, CaseNo: row.CaseNo, Version: row.Version,
			SourceType: row.SourceType, ActorId: row.ActorId, Reason: row.Reason,
			ChangedFields: changed, BeforeJson: string(row.BeforeJSON),
			AfterJson: string(row.AfterJSON), RequestId: row.RequestId,
			CreatedAtMs: row.CreatedAtMs,
		})
	}
	return out, nil
}
