package biz

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"

	"github.com/jmoiron/sqlx"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/service/pharmacy/dal"
)

var pickupCodePattern = regexp.MustCompile(`^PICK-[A-Z0-9]{6}$`)

func decodeOrderItems(ctx context.Context, q sqlx.QueryerContext, o dal.PickupOrder) ([]*pharmacy.DispenseOrderItem, error) {
	if len(o.ItemDetails) > 0 {
		var details []*pharmacy.DispenseOrderItem
		if err := json.Unmarshal(o.ItemDetails, &details); err != nil {
			return nil, err
		}
		if len(details) > 0 {
			for _, item := range details {
				if item == nil || item.DrugId <= 0 || item.Boxes <= 0 {
					return nil, errors.New("invalid stored dispense item details")
				}
			}
			return details, nil
		}
	}
	rawItems, err := decodeItems(o.Items)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, len(rawItems))
	for i, it := range rawItems {
		ids[i] = it.DrugId
	}
	meta, err := dal.LookupDrugMeta(ctx, q, ids)
	if err != nil {
		return nil, err
	}
	out := make([]*pharmacy.DispenseOrderItem, len(rawItems))
	for i, it := range rawItems {
		row := meta[it.DrugId]
		out[i] = &pharmacy.DispenseOrderItem{
			DrugId:         it.DrugId,
			DrugName:       row.Name,
			Spec:           row.Spec,
			Boxes:          it.Boxes,
			UnitPriceCents: row.UnitPriceCents,
		}
	}
	return out, nil
}

func toPickupItems(details []*pharmacy.DispenseOrderItem) []*pharmacy.PickupItem {
	out := make([]*pharmacy.PickupItem, len(details))
	for i, d := range details {
		out[i] = &pharmacy.PickupItem{
			DrugId:   d.DrugId,
			DrugName: d.DrugName,
			Spec:     d.Spec,
			Boxes:    d.Boxes,
		}
	}
	return out
}

// RedeemPickup resolves a pickup code directly against pharmacy.dispense_orders
// (indexed by UNIQUE pickup_code) so pickup kiosks and pharmacy desks never
// scan billing's master-ledger pay_orders table.
func (w *DrugWriter) RedeemPickup(ctx context.Context, req *pharmacy.RedeemPickupReq) (*pharmacy.RedeemPickupResp, error) {
	failure := func(err error) (*pharmacy.RedeemPickupResp, error) {
		b, wrapErr := writeResult(err)
		if wrapErr != nil {
			return nil, wrapErr
		}
		return &pharmacy.RedeemPickupResp{Base: b, Items: []*pharmacy.PickupItem{}}, nil
	}
	if req == nil || !pickupCodePattern.MatchString(req.PickupCode) ||
		(req.OrderNo != nil && (!req.Confirm || !validID(*req.OrderNo))) {
		return failure(errno.ErrInvalidParam)
	}
	if !req.Confirm {
		order, err := dal.LoadOrderByCode(ctx, w.db, req.PickupCode)
		if err != nil {
			return failure(err)
		}
		if order.Status != ready && order.Status != pickedUp {
			return failure(errno.ErrNotFound)
		}
		details, err := decodeOrderItems(ctx, w.db, order)
		if err != nil {
			return nil, err
		}
		return &pharmacy.RedeemPickupResp{
			Base:        errno.OkBaseResp(),
			Status:      order.Status,
			Items:       toPickupItems(details),
			OrderNo:      order.OrderNo,
			NewlyPicked_: false,
		}, nil
	}

	tx, err := w.db.BeginTxx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	order, err := dal.LockOrderByCode(ctx, tx, req.PickupCode)
	if err != nil {
		return failure(err)
	}
	if req.OrderNo != nil && *req.OrderNo != order.OrderNo {
		return failure(errno.ErrNotFound)
	}
	if order.Status != ready && order.Status != pickedUp {
		return failure(errno.ErrNotFound)
	}
	details, err := decodeOrderItems(ctx, tx, order)
	if err != nil {
		return nil, err
	}
	newlyPicked := false
	switch order.Status {
	case pickedUp:
		if req.OrderNo != nil {
			return failure(errno.ErrSessionBusy.WithMsg("已取药，请勿重复发放"))
		}
	case ready:
		if err := dal.Transition(ctx, tx, order.OrderNo, pickedUp); err != nil {
			return failure(err)
		}
		if err := tx.Commit(); err != nil {
			return nil, err
		}
		order.Status = pickedUp
		newlyPicked = true
	}
	return &pharmacy.RedeemPickupResp{
		Base:        errno.OkBaseResp(),
		Status:      order.Status,
		Items:       toPickupItems(details),
		OrderNo:      order.OrderNo,
		NewlyPicked_: newlyPicked,
	}, nil
}

// ListPickupQueue serves the pharmacy desk waiting queue directly from
// pharmacy.dispense_orders using idx_dispense_pickup_queue(status, paid_at_ms, order_no).
// Credentials (pickup_code) and patient identities are never stored or returned here.
func (w *DrugWriter) ListPickupQueue(ctx context.Context, req *pharmacy.ListPickupQueueReq) (*pharmacy.ListPickupQueueResp, error) {
	failure := func(err error) (*pharmacy.ListPickupQueueResp, error) {
		b, wrapErr := writeResult(err)
		if wrapErr != nil {
			return nil, wrapErr
		}
		return &pharmacy.ListPickupQueueResp{Base: b, Items: []*pharmacy.PickupQueueEntry{}}, nil
	}
	if req == nil || req.Limit < 0 || req.Limit > 100 || req.Offset < 0 {
		return failure(errno.ErrInvalidParam)
	}
	limit := req.Limit
	if limit == 0 {
		limit = 20
	}
	tx, err := w.db.BeginTxx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	orders, total, err := dal.ListReadyOrders(ctx, tx, limit, req.Offset)
	if err != nil {
		return nil, err
	}
	entries := make([]*pharmacy.PickupQueueEntry, 0, len(orders))
	for _, o := range orders {
		details, err := decodeOrderItems(ctx, tx, o)
		if err != nil {
			return nil, err
		}
		src := o.Source
		if src == "" {
			src = sourceOnline
		}
		entries = append(entries, &pharmacy.PickupQueueEntry{
			OrderNo:  o.OrderNo,
			Source:   src,
			PaidAtMs: o.PaidAtMs,
			Items:    details,
		})
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &pharmacy.ListPickupQueueResp{
		Base:  errno.OkBaseResp(),
		Items: entries,
		Total: total,
	}, nil
}
