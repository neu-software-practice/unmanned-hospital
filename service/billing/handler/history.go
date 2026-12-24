package handler

import (
	"context"
	"database/sql"

	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

func (h *Handler) ListOrders(ctx context.Context, r *billing.ListOrdersReq) (*billing.ListOrdersResp, error) {
	failure := func(err error) (*billing.ListOrdersResp, error) {
		return &billing.ListOrdersResp{Base: errno.ToBaseResp(report(err)), Orders: []*billing.OrderResp{}}, nil
	}
	if r == nil || !validID(r.PatientId) || (r.SessionId != "" && !validID(r.SessionId)) || r.Limit < 0 || r.Limit > 100 || r.Offset < 0 {
		return failure(errno.ErrInvalidParam)
	}
	limit := r.Limit
	if limit == 0 {
		limit = 20
	}
	// One repeatable read gives the page and total the same view of the ledger.
	tx, err := h.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return failure(err)
	}
	defer tx.Rollback()
	resp := &billing.ListOrdersResp{Base: errno.OkBaseResp(), Orders: []*billing.OrderResp{}}
	const filter = "patient_id=? AND (?='' OR session_id=?)"
	var balance int64
	err = tx.QueryRowContext(ctx, `SELECT COUNT(*),
        COALESCE((SELECT balance_cents FROM patient_accounts WHERE patient_id=?),0)
        FROM pay_orders WHERE `+filter, r.PatientId, r.PatientId, r.SessionId, r.SessionId).Scan(&resp.Total, &balance)
	if err != nil {
		return failure(err)
	}
	rows, err := tx.QueryContext(ctx, selectOrder+filter+" ORDER BY created_at_ms DESC,order_no DESC LIMIT ? OFFSET ?", r.PatientId, r.SessionId, r.SessionId, limit, r.Offset)
	if err != nil {
		return failure(err)
	}
	defer rows.Close()
	for rows.Next() {
		o := new(order)
		if err = o.load(rows, r.PatientId); err != nil {
			return failure(err)
		}
		o.Base = errno.OkBaseResp()
		o.CurrentBalanceCents = balance
		resp.Orders = append(resp.Orders, &o.OrderResp)
	}
	if err = rows.Err(); err != nil {
		return failure(err)
	}
	if err = tx.Commit(); err != nil {
		return failure(err)
	}
	return resp, nil
}
