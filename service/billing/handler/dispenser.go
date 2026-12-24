package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"

	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

var pickupCodePattern = regexp.MustCompile(`^PICK-[A-Z0-9]{6}$`)

// RedeemPickup resolves the pickup credential locally. Neither patient identity
// nor an order number is supplied by or returned to the dispenser.
func (h *Handler) RedeemPickup(ctx context.Context, r *billing.RedeemPickupReq) (*billing.RedeemPickupResp, error) {
	failure := func(err error) (*billing.RedeemPickupResp, error) {
		return &billing.RedeemPickupResp{Base: errno.ToBaseResp(report(err)), Items: []*billing.PickupItem{}}, nil
	}
	if r == nil || !pickupCodePattern.MatchString(r.PickupCode) || (r.OrderNo != nil && (!r.Confirm || !validID(*r.OrderNo))) {
		return failure(errno.ErrInvalidParam)
	}
	var no, patient string
	var count int
	err := h.db.QueryRowContext(ctx, `SELECT MIN(order_no), MIN(patient_id), COUNT(*)
	    FROM pay_orders WHERE pickup_code=? AND status IN ('PAID','PICKED_UP')
	    AND order_type <> 'EXAMINATION' HAVING COUNT(*)>0`,
		r.PickupCode).Scan(&no, &patient, &count)
	if errors.Is(err, sql.ErrNoRows) {
		return failure(errno.ErrNotFound)
	}
	if err != nil {
		return failure(err)
	}
	if count != 1 {
		return failure(errno.ErrSessionBusy.WithMsg("取药码不唯一，请联系药房"))
	}

	if r.OrderNo != nil && *r.OrderNo != no {
		return failure(errno.ErrNotFound)
	}
	o, err := h.loadOrder(ctx, patient, no)
	if err != nil {
		return failure(err)
	}
	if o.OrderType == examination {
		return failure(errno.ErrNotFound)
	}
	if o.PickupCode != r.PickupCode || (o.Status != paid && o.Status != picked) {
		return failure(errno.ErrNotFound)
	}
	if len(o.Items) == 0 {
		return failure(errno.ErrInternal)
	}
	resp := &billing.RedeemPickupResp{Base: errno.OkBaseResp(), Status: o.Status}
	for _, item := range o.Items {
		if item == nil || item.DrugId <= 0 || item.Boxes <= 0 {
			return failure(errno.ErrInternal)
		}
		resp.Items = append(resp.Items, &billing.PickupItem{
			DrugId: item.DrugId, DrugName: item.DrugName, Spec: item.Spec, Boxes: item.Boxes,
		})
	}
	if r.Confirm {
		updated, changed, err := h.confirmPickup(ctx, o, r.PickupCode)
		if err != nil {
			return failure(err)
		}
		if !changed && r.OrderNo != nil {
			return failure(errno.ErrSessionBusy.WithMsg("已取药，请勿重复发放"))
		}
		resp.Status = updated.Status
	}
	return resp, nil
}

// ListPickupQueue uses a restricted projection. Credentials and patient
// identities must never be part of the queue, even in the internal response.
func (h *Handler) ListPickupQueue(ctx context.Context, r *billing.ListPickupQueueReq) (*billing.ListPickupQueueResp, error) {
	failure := func(err error) (*billing.ListPickupQueueResp, error) {
		return &billing.ListPickupQueueResp{Base: errno.ToBaseResp(report(err)), Items: []*billing.PickupQueueEntry{}}, nil
	}
	if r == nil || r.Limit < 0 || r.Limit > 100 || r.Offset < 0 {
		return failure(errno.ErrInvalidParam)
	}
	limit := r.Limit
	if limit == 0 {
		limit = 20
	}
	tx, err := h.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return failure(err)
	}
	defer tx.Rollback()
	out := &billing.ListPickupQueueResp{Base: errno.OkBaseResp(), Items: []*billing.PickupQueueEntry{}}
	if err = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM pay_orders WHERE status='PAID' AND order_type <> 'EXAMINATION'").Scan(&out.Total); err != nil {
		return failure(err)
	}
	rows, err := tx.QueryContext(ctx, `SELECT order_no, session_id, paid_at_ms, items_json
		FROM pay_orders WHERE status='PAID' AND order_type <> 'EXAMINATION'
		ORDER BY paid_at_ms, order_no LIMIT ? OFFSET ?`, limit, r.Offset)
	if err != nil {
		return failure(err)
	}
	defer rows.Close()
	for rows.Next() {
		entry := new(billing.PickupQueueEntry)
		var session string
		var items []byte
		if err := rows.Scan(&entry.OrderNo, &session, &entry.PaidAtMs, &items); err != nil {
			return failure(err)
		}
		entry.Source = orderSource(session)
		if err := json.Unmarshal(items, &entry.Items); err != nil {
			return failure(err)
		}
		out.Items = append(out.Items, entry)
	}
	if err = rows.Err(); err != nil {
		return failure(err)
	}
	if err = tx.Commit(); err != nil {
		return failure(err)
	}
	return out, nil
}
