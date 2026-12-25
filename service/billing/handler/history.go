package handler

import (
	"context"
	"database/sql"

	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

func (h *Handler) ListOrders(ctx context.Context, r *billing.ListOrdersReq) (*billing.ListOrdersResp, error) {
	failure := func(err error) (*billing.ListOrdersResp, error) {
		return &billing.ListOrdersResp{Base: errno.ToBaseResp(report(err)), Orders: []*billing.OrderSummary{}}, nil
	}
	if r == nil || !validID(r.PatientId) || (r.SessionId != "" && !validID(r.SessionId)) ||
		(r.PrescriptionId != "" && !validID(r.PrescriptionId)) || !validOrderStatus(r.Status) ||
		!validOrderCategory(r.Category) || r.Limit < 0 || r.Offset < 0 {
		return failure(errno.ErrInvalidParam)
	}
	limit := min(r.Limit, 100)
	if limit == 0 {
		limit = 20
	}
	// One repeatable read gives the page and total the same view of the ledger.
	tx, err := h.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return failure(err)
	}
	defer tx.Rollback()
	resp := &billing.ListOrdersResp{
		Base: errno.OkBaseResp(), Orders: []*billing.OrderSummary{},
		PrescriptionFilterApplied: r.PrescriptionId != "",
	}
	filter := "patient_id=? AND (?='' OR session_id=?) AND (?='' OR status=?) AND (?='' OR prescription_id=?)"
	args := []any{r.PatientId, r.SessionId, r.SessionId, r.Status, r.Status, r.PrescriptionId, r.PrescriptionId}
	if clause, values := orderCategoryFilter(r.Category); clause != "" {
		filter += " AND " + clause
		args = append(args, values...)
	}
	err = tx.QueryRowContext(ctx, `SELECT COUNT(*),
        COALESCE((SELECT balance_cents FROM patient_accounts WHERE patient_id=?),0)
        FROM pay_orders WHERE `+filter, append([]any{r.PatientId}, args...)...).Scan(&resp.Total, &resp.CurrentBalanceCents)
	if err != nil {
		return failure(err)
	}
	rows, err := tx.QueryContext(ctx, selectOrder+filter+" ORDER BY created_at_ms DESC,order_no DESC LIMIT ? OFFSET ?", append(args, limit, r.Offset)...)
	if err != nil {
		return failure(err)
	}
	defer rows.Close()
	for rows.Next() {
		o := new(order)
		if err = o.load(rows, r.PatientId); err != nil {
			return failure(err)
		}
		resp.Orders = append(resp.Orders, &billing.OrderSummary{
			OrderNo: o.OrderNo, PrescriptionId: o.PrescriptionId, SessionId: o.SessionId,
			TotalAmountCents: o.TotalAmountCents, BalancePaidCents: o.BalancePaidCents,
			ChannelPaidCents: o.ChannelPaidCents, CurrentBalanceCents: resp.CurrentBalanceCents,
			Status: o.Status, Channel: o.Channel, ChannelTradeNo: o.ChannelTradeNo,
			PickupCode: o.PickupCode, PaidAtMs: o.PaidAtMs, CreatedAtMs: o.CreatedAtMs,
			Source: o.Source, Items: o.Items, OrderType: o.OrderType, ExamId: o.ExamId, ExamName: o.ExamName,
			ExternalRef: o.ExternalRef,
		})
	}
	if err = rows.Err(); err != nil {
		return failure(err)
	}
	if err = tx.Commit(); err != nil {
		return failure(err)
	}
	return resp, nil
}

func validOrderCategory(category string) bool {
	switch category {
	case "", "unpaid", "paid", "pickup", "refunded":
		return true
	default:
		return false
	}
}

func orderCategoryFilter(category string) (string, []any) {
	switch category {
	case "unpaid":
		return "status IN (?,?)", []any{unpaid, failed}
	case "paid":
		return "status IN (?,?,?,?)", []any{paid, dispensePending, picked, refunding}
	case "pickup":
		return "order_type IN (?,?) AND status=? AND pickup_code<>''", []any{"MEDICATION", "", paid}
	case "refunded":
		return "status=?", []any{refunded}
	default:
		return "", nil
	}
}
