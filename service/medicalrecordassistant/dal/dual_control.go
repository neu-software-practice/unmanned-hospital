package dal

import (
	"context"
	"errors"

	"github.com/jmoiron/sqlx"
	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/dbx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type dualControlRow struct {
	ApprovalId           string `db:"approval_id"`
	Action               string `db:"action"`
	ResourceType         string `db:"resource_type"`
	ResourceId           string `db:"resource_id"`
	PayloadHash          string `db:"payload_hash"`
	Status               string `db:"status"`
	RequestedBy          string `db:"requested_by"`
	DecidedBy            string `db:"decided_by"`
	RequestReason        string `db:"request_reason"`
	DecisionReason       string `db:"decision_reason"`
	RowVersion           int64  `db:"row_version"`
	RequestId            string `db:"request_id"`
	CreatedAtMs          int64  `db:"created_at_ms"`
	DecidedAtMs          int64  `db:"decided_at_ms"`
	AppliedAtMs          int64  `db:"applied_at_ms"`
	ApplicationRequestID string `db:"application_request_id"`
	WardId               string `db:"ward_id"`
	ExpiresAtMs          int64  `db:"expires_at_ms"`
}

func (r dualControlRow) dto() *mra.DualControlApprovalDTO {
	return &mra.DualControlApprovalDTO{
		ApprovalId: r.ApprovalId, Action: r.Action, ResourceType: r.ResourceType,
		ResourceId: r.ResourceId, PayloadHash: r.PayloadHash, Status: r.Status,
		RequestedBy: r.RequestedBy, DecidedBy: r.DecidedBy,
		RequestReason: r.RequestReason, DecisionReason: r.DecisionReason,
		Version: r.RowVersion, CreatedAtMs: r.CreatedAtMs,
		DecidedAtMs: r.DecidedAtMs, AppliedAtMs: r.AppliedAtMs,
		ApplicationRequestId: r.ApplicationRequestID,
		WardId:               r.WardId,
		ExpiresAtMs:          r.ExpiresAtMs,
	}
}

const dualControlSelect = `SELECT approval_id,action,resource_type,resource_id,
 payload_hash,status,requested_by,decided_by,request_reason,decision_reason,
 row_version,request_id,created_at_ms,decided_at_ms,applied_at_ms,expires_at_ms,
 application_request_id,ward_id
 FROM dual_control_approvals`

func (s *Store) CreateDualControlApproval(
	ctx context.Context, item *mra.DualControlApprovalDTO, actorID, requestID string,
) (*mra.DualControlApprovalDTO, error) {
	if existing, err := s.dualControlByRequest(ctx, requestID); err == nil {
		if existing.Action != item.Action || existing.ResourceType != item.ResourceType ||
			existing.ResourceId != item.ResourceId || existing.PayloadHash != item.PayloadHash ||
			existing.RequestedBy != actorID || existing.RequestReason != item.RequestReason {
			return nil, errno.ErrSessionBusy.WithMsg(
				"dual-control approval request payload mismatch",
			)
		}
		return existing, nil
	} else if !errors.Is(err, errno.ErrNotFound) {
		return nil, err
	}
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO dual_control_approvals
 (approval_id,action,resource_type,resource_id,payload_hash,status,requested_by,
 decided_by,request_reason,decision_reason,row_version,request_id,created_at_ms,
 decided_at_ms,applied_at_ms,expires_at_ms,application_request_id,ward_id)
 VALUES(?,?,?,?,?,'PENDING',?,'',?,'',1,?,?,0,0,?,'',?)`,
			item.ApprovalId, item.Action, item.ResourceType, item.ResourceId,
			item.PayloadHash, actorID, item.RequestReason, requestID,
			item.CreatedAtMs, item.ExpiresAtMs, item.WardId); err != nil {
			return duplicateConflict(err, "dual-control approval request already applied")
		}
		return s.audit(ctx, tx, actorID, "DUAL_CONTROL_REQUEST", item.ResourceType,
			item.ResourceId, requestID, map[string]any{
				"approval_id": item.ApprovalId, "action": item.Action,
				"payload_hash": item.PayloadHash, "reason": item.RequestReason,
			}, item.CreatedAtMs)
	})
	if err != nil {
		if existing, getErr := s.dualControlByRequest(ctx, requestID); getErr == nil &&
			existing.Action == item.Action && existing.ResourceType == item.ResourceType &&
			existing.ResourceId == item.ResourceId && existing.PayloadHash == item.PayloadHash {
			return existing, nil
		}
		return nil, err
	}
	return s.GetDualControlApproval(ctx, item.ApprovalId)
}

func (s *Store) dualControlByRequest(
	ctx context.Context, requestID string,
) (*mra.DualControlApprovalDTO, error) {
	var row dualControlRow
	if err := sqlx.GetContext(ctx, s.db, &row,
		dualControlSelect+" WHERE request_id=?", requestID); err != nil {
		return nil, notFound(err)
	}
	return row.dto(), nil
}

func (s *Store) GetDualControlApproval(
	ctx context.Context, approvalID string,
) (*mra.DualControlApprovalDTO, error) {
	var row dualControlRow
	if err := sqlx.GetContext(ctx, s.db, &row,
		dualControlSelect+" WHERE approval_id=?", approvalID); err != nil {
		return nil, notFound(err)
	}
	return row.dto(), nil
}

func (s *Store) DecideDualControlApproval(
	ctx context.Context, approvalID string, expectedVersion int64, decision,
	reason, actorID, requestID string, atMS int64,
) (*mra.DualControlApprovalDTO, error) {
	next := "APPROVED"
	if decision == "REJECT" {
		next = "REJECTED"
	}
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		if applied, err := s.operationApplied(ctx, tx, requestID,
			"DUAL_CONTROL_DECIDE", approvalID); err != nil {
			return err
		} else if applied {
			return nil
		}
		var row dualControlRow
		if err := sqlx.GetContext(ctx, tx, &row, dualControlSelect+
			" WHERE approval_id=? FOR UPDATE", approvalID); err != nil {
			return notFound(err)
		}
		if row.RowVersion != expectedVersion {
			return errno.ErrSessionBusy.WithMsg("approval version conflict")
		}
		if row.Status != "PENDING" || row.ExpiresAtMs <= atMS {
			return errno.ErrInvalidParam.WithMsg("approval is no longer pending")
		}
		if row.RequestedBy == actorID {
			return errno.ErrInvalidParam.WithMsg("requester cannot approve own command")
		}
		result, err := tx.ExecContext(ctx, `UPDATE dual_control_approvals
 SET status=?,decided_by=?,decision_reason=?,row_version=row_version+1,decided_at_ms=?
 WHERE approval_id=? AND row_version=?`, next, actorID, reason, atMS, approvalID,
			expectedVersion)
		if err != nil {
			return err
		}
		if affected, err := result.RowsAffected(); err != nil || affected != 1 {
			if err != nil {
				return err
			}
			return errno.ErrSessionBusy.WithMsg("approval version conflict")
		}
		return s.audit(ctx, tx, actorID, "DUAL_CONTROL_DECIDE", row.ResourceType,
			row.ResourceId, requestID, map[string]any{
				"approval_id": approvalID, "decision": next,
				"requested_by": row.RequestedBy, "reason": reason,
			}, atMS)
	})
	if err != nil {
		return nil, err
	}
	return s.GetDualControlApproval(ctx, approvalID)
}

func (s *Store) MarkDualControlApprovalApplied(
	ctx context.Context, approvalID, actorID, requestID string,
) (*mra.DualControlApprovalDTO, error) {
	now := s.now().UnixMilli()
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		if applied, err := s.operationApplied(ctx, tx, requestID,
			"DUAL_CONTROL_APPLY", approvalID); err != nil {
			return err
		} else if applied {
			return nil
		}
		var row dualControlRow
		if err := sqlx.GetContext(ctx, tx, &row, dualControlSelect+
			" WHERE approval_id=? FOR UPDATE", approvalID); err != nil {
			return notFound(err)
		}
		if row.Status == "APPLIED" {
			return nil
		}
		if row.Status != "APPROVED" || row.ExpiresAtMs <= now ||
			row.RequestedBy != actorID &&
				row.Action != "INPATIENT_PRICE_PUBLISH" &&
				row.Action != "INPATIENT_PRICE_ADJUSTMENT" {
			return errno.ErrInvalidParam.WithMsg("approval cannot be applied by this actor")
		}
		result, err := tx.ExecContext(ctx, `UPDATE dual_control_approvals
 SET status='APPLIED',applied_at_ms=?,application_request_id=?,row_version=row_version+1
 WHERE approval_id=? AND status='APPROVED'`, now, requestID, approvalID)
		if err != nil {
			return err
		}
		if affected, err := result.RowsAffected(); err != nil || affected != 1 {
			if err != nil {
				return err
			}
			return errno.ErrSessionBusy.WithMsg("approval was applied by another request")
		}
		return s.audit(ctx, tx, actorID, "DUAL_CONTROL_APPLY", row.ResourceType,
			row.ResourceId, requestID, map[string]any{
				"approval_id": approvalID, "decided_by": row.DecidedBy,
			}, now)
	})
	if err != nil {
		return nil, err
	}
	return s.GetDualControlApproval(ctx, approvalID)
}
