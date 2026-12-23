package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/pkg/idgen"
	"github.com/neu-software-practice/unmanned-hospital/service/billing/payment"
)

const (
	unpaid          = "UNPAID"
	paying          = "PAYING"
	failed          = "FAILED"
	dispensePending = "DISPENSE_PENDING"
	paid            = "PAID"
	picked          = "PICKED_UP"
	refunding       = "REFUNDING"
	refunded        = "REFUNDED"
	leaseMS         = 12000
)

type order struct {
	billing.OrderResp
	patient string
	items   []byte
	fail    int32
	updated int64
}

const selectOrder = `SELECT order_no,prescription_id,session_id,patient_id,items_json,total_amount_cents,
 balance_paid_cents,channel_paid_cents,status,fail_code,channel,channel_trade_no,pickup_code,paid_at_ms,updated_at_ms FROM pay_orders WHERE `

func (o *order) load(row *sql.Row, patient string) error {
	err := row.Scan(&o.OrderNo, &o.PrescriptionId, &o.SessionId, &o.patient, &o.items, &o.TotalAmountCents, &o.BalancePaidCents, &o.ChannelPaidCents, &o.Status, &o.fail, &o.Channel, &o.ChannelTradeNo, &o.PickupCode, &o.PaidAtMs, &o.updated)
	if err != nil {
		return err
	}
	if o.patient != patient {
		return errno.ErrUnauthorized
	}
	return nil
}

func (o *order) save(a *wallet) error {
	o.updated = now()
	_, err := a.ExecContext(a.ctx, `UPDATE pay_orders SET status=?,balance_paid_cents=?,channel_paid_cents=?,fail_code=?,channel=?,channel_trade_no=?,pickup_code=?,paid_at_ms=?,updated_at_ms=? WHERE order_no=?`,
		o.Status, o.BalancePaidCents, o.ChannelPaidCents, o.fail, o.Channel, o.ChannelTradeNo, o.PickupCode, o.PaidAtMs, o.updated, o.OrderNo)
	return err
}

func orderError(err error) (*billing.OrderResp, error) {
	return &billing.OrderResp{Base: errno.ToBaseResp(report(err))}, nil
}

func (h *Handler) orderResult(ctx context.Context, o *order, err error) (*billing.OrderResp, error) {
	var balance int64
	e := h.db.QueryRowContext(ctx, "SELECT balance_cents FROM patient_accounts WHERE patient_id=?", o.patient).Scan(&balance)
	if e != nil && !errors.Is(e, sql.ErrNoRows) {
		return orderError(e)
	}
	o.CurrentBalanceCents = balance
	o.Base = errno.ToBaseResp(report(err))
	return &o.OrderResp, nil
}

func (h *Handler) loadOrder(ctx context.Context, patient, no string) (*order, error) {
	if !validID(no) || !validID(patient) {
		return nil, errno.ErrInvalidParam
	}
	o := new(order)
	err := o.load(h.db.QueryRowContext(ctx, selectOrder+"order_no=?", no), patient)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errno.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return o, nil
}

func (h *Handler) GetOrder(ctx context.Context, r *billing.GetOrderReq) (*billing.OrderResp, error) {
	if r == nil {
		return orderError(errno.ErrInvalidParam)
	}
	o, err := h.loadOrder(ctx, r.PatientId, r.OrderNo)
	if err != nil {
		return orderError(err)
	}
	return h.orderResult(ctx, o, nil)
}

func validOrderStatus(status string) bool {
	switch status {
	case "", unpaid, paying, paid, picked, dispensePending, refunding, refunded, failed:
		return true
	default:
		return false
	}
}

// ListOrders returns only the authenticated patient's orders, newest first.
func (h *Handler) ListOrders(ctx context.Context, r *billing.ListOrdersReq) (*billing.ListOrdersResp, error) {
	if r == nil || !validID(r.PatientId) || r.Limit < 0 || r.Offset < 0 || !validOrderStatus(r.Status) {
		return &billing.ListOrdersResp{Base: errno.ToBaseResp(errno.ErrInvalidParam), Orders: []*billing.OrderSummary{}}, nil
	}
	limit := r.Limit
	if limit == 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}
	resp := &billing.ListOrdersResp{Base: errno.OkBaseResp(), Orders: []*billing.OrderSummary{}}
	fail := func(err error) (*billing.ListOrdersResp, error) {
		resp.Orders = []*billing.OrderSummary{}
		resp.Base = errno.ToBaseResp(report(err))
		return resp, nil
	}
	err := h.db.QueryRowContext(ctx, "SELECT balance_cents FROM patient_accounts WHERE patient_id=?", r.PatientId).Scan(&resp.CurrentBalanceCents)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fail(err)
	}
	query := `SELECT order_no,prescription_id,session_id,total_amount_cents,balance_paid_cents,channel_paid_cents,
 status,channel,channel_trade_no,pickup_code,paid_at_ms,created_at_ms FROM pay_orders WHERE patient_id=?`
	args := []any{r.PatientId}
	if r.Status != "" {
		query += " AND status=?"
		args = append(args, r.Status)
	}
	query += " ORDER BY created_at_ms DESC,order_no DESC LIMIT ? OFFSET ?"
	args = append(args, limit, r.Offset)
	rows, err := h.db.QueryContext(ctx, query, args...)
	if err != nil {
		return fail(err)
	}
	defer rows.Close()
	for rows.Next() {
		o := new(billing.OrderSummary)
		if err = rows.Scan(&o.OrderNo, &o.PrescriptionId, &o.SessionId, &o.TotalAmountCents, &o.BalancePaidCents, &o.ChannelPaidCents,
			&o.Status, &o.Channel, &o.ChannelTradeNo, &o.PickupCode, &o.PaidAtMs, &o.CreatedAtMs); err != nil {
			return fail(err)
		}
		resp.Orders = append(resp.Orders, o)
	}
	if err = rows.Err(); err != nil {
		return fail(err)
	}
	return resp, nil
}

func (h *Handler) withOrder(ctx context.Context, patient, no string, run func(*wallet, *order) error) (*order, error) {
	if !validID(no) {
		return nil, errno.ErrInvalidParam
	}
	o := new(order)
	err := h.transact(ctx, patient, func(a *wallet) error {
		err := o.load(a.QueryRowContext(a.ctx, selectOrder+"order_no=?"+h.dialect.lock, no), patient) //nolint:gosec // G202: static SQL dialect constant.
		if errors.Is(err, sql.ErrNoRows) {
			return errno.ErrNotFound
		}
		if err != nil {
			return err
		}
		return run(a, o)
	})
	return o, err
}

func (h *Handler) CreateAndSettleOrder(ctx context.Context, r *billing.CreateAndSettleOrderReq) (*billing.OrderResp, error) {
	if r == nil || !validID(r.SessionId) || !validID(r.PrescriptionId) || r.TotalAmountCents <= 0 || len(r.Items) == 0 {
		return orderError(errno.ErrInvalidParam)
	}
	seen := map[int64]bool{}
	for _, item := range r.Items {
		if item == nil || item.DrugId <= 0 || item.Boxes <= 0 || seen[item.DrugId] {
			return orderError(errno.ErrInvalidParam)
		}
		seen[item.DrugId] = true
	}
	o := new(order)
	auto := false
	err := h.transact(ctx, r.PatientId, func(a *wallet) error {
		err := o.load(a.QueryRowContext(a.ctx, selectOrder+`(session_id=? AND status<>'REFUNDED') OR prescription_id=?
 ORDER BY (status='REFUNDED'), created_at_ms DESC LIMIT 1`+h.dialect.lock, r.SessionId, r.PrescriptionId), r.PatientId) //nolint:gosec // G202: static SQL dialect constant.
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		o.patient, o.SessionId, o.PrescriptionId = a.patient, r.SessionId, r.PrescriptionId
		o.OrderNo, o.Status, o.TotalAmountCents = idgen.NewOrderNo(), unpaid, r.TotalAmountCents
		o.items, err = json.Marshal(r.Items)
		if err != nil {
			return err
		}
		o.updated = now()
		auto = a.auto && a.balance >= r.TotalAmountCents
		if auto {
			o.Status, o.BalancePaidCents, o.PaidAtMs = paying, r.TotalAmountCents, o.updated
			if err = a.change(-o.BalancePaidCents, "ORDER_PAY", "", o.OrderNo, "", ""); err != nil {
				return err
			}
		}
		_, err = a.ExecContext(a.ctx, `INSERT INTO pay_orders(order_no,prescription_id,session_id,patient_id,items_json,total_amount_cents,status,balance_paid_cents,paid_at_ms,created_at_ms,updated_at_ms)
 VALUES(?,?,?,?,?,?,?,?,?,?,?)`, o.OrderNo, o.PrescriptionId, o.SessionId, a.patient, string(o.items), o.TotalAmountCents, o.Status, o.BalancePaidCents, o.PaidAtMs, o.updated, o.updated)
		return err
	})
	if err != nil {
		return orderError(err)
	}
	if !auto {
		return h.orderResult(ctx, o, nil)
	}
	work, cancel := settlementContext(ctx)
	defer cancel()
	outcome, txErr := h.dispense(work, o, rollbackReservation)
	if txErr != nil {
		return orderError(txErr)
	}
	if dispenseRejected(outcome.err) {
		return orderError(outcome.err)
	}
	// A transient failure leaves a funded order for a later pickup-code retry.
	return h.orderResult(work, outcome.order, nil)
}

func (h *Handler) PayOrder(ctx context.Context, r *billing.PayOrderReq) (*billing.OrderResp, error) {
	if r == nil || !channelOK(r.Channel) {
		return orderError(errno.ErrInvalidParam)
	}
	acquired := false
	needsCharge := false
	o, err := h.withOrder(ctx, r.PatientId, r.OrderNo, func(a *wallet, o *order) error {
		switch o.Status {
		case paid, picked, refunded:
			return nil
		case paying:
			if now()-o.updated <= leaseMS {
				return errno.ErrSessionBusy
			}
			// Take over an expired lease; charge only if funding was never recorded.
			needsCharge = o.PaidAtMs == 0
		case dispensePending:
			// Already funded; only retry dispensing.
			needsCharge = false
		case unpaid, failed:
			needsCharge = true
			o.Channel = r.Channel
			if o.Channel == "" {
				o.Channel = "mockpay"
			}
			if r.UseBalance {
				o.BalancePaidCents = min(a.balance, o.TotalAmountCents)
			}
			if err := a.change(-o.BalancePaidCents, "ORDER_PAY", "", o.OrderNo, "", ""); err != nil {
				return err
			}
		default:
			return errno.ErrInvalidParam
		}
		acquired = true
		o.Status = paying
		return o.save(a)
	})
	if err != nil {
		return orderError(err)
	}
	if acquired {
		return h.settlePayment(ctx, o, needsCharge)
	}
	if o.Status == refunded {
		err = errno.ErrInvalidParam.WithMsg("order refunded")
		if o.fail != 0 {
			err = errno.Errno{Code: o.fail, Msg: "dispense rejected, order refunded"}
		}
	}
	return h.orderResult(ctx, o, err)
}

// Fence late responses from expired owners using the expected lease status and timestamp.
func (h *Handler) finish(ctx context.Context, lease *order, expectedStatus string, run func(*wallet, *order) error) (*order, error) {
	return h.withOrder(ctx, lease.patient, lease.OrderNo, func(a *wallet, o *order) error {
		if o.Status != expectedStatus || o.updated != lease.updated {
			return errno.ErrSessionBusy
		}
		return run(a, o)
	})
}

// A cancelled caller must not cancel the compensation transaction.
func settlementContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), 8*time.Second)
}

func (h *Handler) settlePayment(ctx context.Context, o *order, needsCharge bool) (*billing.OrderResp, error) {
	work, cancel := settlementContext(ctx)
	defer cancel()
	if needsCharge {
		diff := o.TotalAmountCents - o.BalancePaidCents
		var trade string
		var chargeErr error
		if diff > 0 {
			trade, chargeErr = h.payments.Charge(work, payment.Request{OrderNo: o.OrderNo, Amount: diff, Channel: o.Channel, Patient: o.patient})
		}
		updated, err := h.finish(work, o, paying, func(a *wallet, current *order) error {
			if chargeErr != nil {
				if err := a.change(current.BalancePaidCents, "ORDER_PAY_ROLLBACK", "", current.OrderNo, "", ""); err != nil {
					return err
				}
				current.BalancePaidCents, current.Status = 0, failed
			} else {
				current.ChannelPaidCents, current.ChannelTradeNo, current.PaidAtMs = diff, trade, now()
			}
			return current.save(a)
		})
		if err != nil {
			return orderError(err)
		}
		if chargeErr != nil {
			return h.orderResult(work, updated, chargeErr)
		}
		o = updated
	}
	outcome, txErr := h.dispense(work, o, func(a *wallet, current *order, rejection error) error {
		current.fail = errno.CodeOf(rejection)
		return applyLocalRefund(a, current, "dispense rejected")
	})
	if txErr != nil {
		return orderError(txErr)
	}
	if outcome.order.Status == paid || outcome.order.Status == refunded {
		h.publish(work, outcome.order)
	}
	return h.orderResult(work, outcome.order, outcome.err)
}

func rollbackReservation(a *wallet, current *order, _ error) error {
	if err := a.change(current.BalancePaidCents, "ORDER_PAY_ROLLBACK", "", current.OrderNo, "", ""); err != nil {
		return err
	}
	_, err := a.ExecContext(a.ctx, "DELETE FROM pay_orders WHERE order_no=?", current.OrderNo)
	return err
}

func dispenseRejected(err error) bool {
	return errors.Is(err, errno.ErrInsufficientStock) || errors.Is(err, errno.ErrInvalidParam)
}

// applyLocalRefund restores local balance and marks the order REFUNDED inside a short DB tx.
// Any external payment channel refund must have already completed before opening the transaction.
func applyLocalRefund(a *wallet, o *order, reason string) error {
	if err := a.change(o.BalancePaidCents, "ORDER_REFUND", "", o.OrderNo, o.ChannelTradeNo, reason); err != nil {
		return err
	}
	o.Status, o.PickupCode = refunded, ""
	return o.save(a)
}

type dispenseOutcome struct {
	order *order
	err   error
}

// dispense calls pharmacy and (if rejected) refunds the payment channel outside any DB tx,
// then commits the resulting order state in a short fencing transaction.
// A nil error guarantees outcome.order was committed; outcome.err carries any business/upstream error.
func (h *Handler) dispense(ctx context.Context, o *order, reject func(*wallet, *order, error) error) (dispenseOutcome, error) {
	req := &pharmacy.DispenseDrugsReq{OrderNo: o.OrderNo, PrescriptionId: o.PrescriptionId}
	if err := json.Unmarshal(o.items, &req.Items); err != nil {
		return dispenseOutcome{}, err
	}
	code, dispErr := h.pharmacy.Dispense(ctx, req)
	if dispErr == nil && code == "" {
		dispErr = errno.ErrInternal
	}
	// Perform any external channel refund BEFORE entering the short local commit transaction.
	var refundErr error
	if dispenseRejected(dispErr) && o.ChannelPaidCents > 0 {
		refundErr = h.payments.Refund(ctx, payment.Request{OrderNo: o.OrderNo, Amount: o.ChannelPaidCents, Channel: o.Channel, Patient: o.patient})
	}
	updated, err := h.finish(ctx, o, paying, func(a *wallet, current *order) error {
		switch {
		case dispErr == nil:
			current.Status, current.PickupCode = paid, code
		case dispenseRejected(dispErr) && refundErr == nil:
			return reject(a, current, dispErr)
		default:
			current.Status = dispensePending
		}
		return current.save(a)
	})
	if err != nil {
		return dispenseOutcome{}, err
	}
	outcomeErr := dispErr
	if refundErr != nil {
		outcomeErr = refundErr
	}
	return dispenseOutcome{order: updated, err: outcomeErr}, nil
}

func (h *Handler) PickupOrder(ctx context.Context, r *billing.PickupOrderReq) (*billing.OrderResp, error) {
	if r == nil {
		return orderError(errno.ErrInvalidParam)
	}
	o, err := h.loadOrder(ctx, r.PatientId, r.OrderNo)
	if err != nil {
		return orderError(err)
	}
	if o.Status == picked {
		return h.orderResult(ctx, o, nil)
	}
	if o.Status != paid || r.PickupCode == "" || r.PickupCode != o.PickupCode {
		return orderError(errno.ErrInvalidParam)
	}
	// Call pharmacy outside any DB transaction; pharmacy serializes pickup vs cancel atomically.
	if err := h.pharmacy.Pickup(ctx, o.OrderNo, r.PickupCode); err != nil {
		return orderError(err)
	}
	changed := false
	updated, err := h.withOrder(ctx, r.PatientId, r.OrderNo, func(a *wallet, current *order) error {
		if current.Status == picked {
			return nil
		}
		if current.Status != paid {
			return errno.ErrInvalidParam
		}
		changed = true
		current.Status = picked
		return current.save(a)
	})
	if err != nil {
		return orderError(err)
	}
	if changed {
		h.publish(ctx, updated)
	}
	return h.orderResult(ctx, updated, nil)
}

func (h *Handler) RefundOrder(ctx context.Context, r *billing.RefundOrderReq) (*billing.OrderResp, error) {
	if r == nil || len([]rune(r.Reason)) > 255 {
		return orderError(errno.ErrInvalidParam)
	}
	acquired := false
	o, err := h.withOrder(ctx, r.PatientId, r.OrderNo, func(a *wallet, o *order) error {
		switch o.Status {
		case refunded:
			return nil
		case refunding:
			if now()-o.updated <= leaseMS {
				return errno.ErrSessionBusy
			}
		case paid:
		default:
			return errno.ErrInvalidParam
		}
		acquired = true
		o.Status = refunding
		return o.save(a)
	})
	if err != nil {
		return orderError(err)
	}
	if !acquired {
		return h.orderResult(ctx, o, nil)
	}
	work, cancel := settlementContext(ctx)
	defer cancel()

	// All outbound RPC/HTTP calls happen outside DB transactions while fenced by the REFUNDING lease.
	cancelErr := h.pharmacy.Cancel(work, o.OrderNo)
	if errors.Is(cancelErr, errno.ErrInvalidParam) {
		updated, err := h.finish(work, o, refunding, func(a *wallet, current *order) error {
			current.Status = picked
			return current.save(a)
		})
		if err != nil {
			return orderError(err)
		}
		h.publish(work, updated)
		return h.orderResult(work, updated, cancelErr)
	}
	if cancelErr != nil {
		_, _ = h.finish(work, o, refunding, func(a *wallet, current *order) error {
			current.Status = paid
			return current.save(a)
		})
		return orderError(cancelErr)
	}
	if o.ChannelPaidCents > 0 {
		if refundErr := h.payments.Refund(work, payment.Request{OrderNo: o.OrderNo, Amount: o.ChannelPaidCents, Channel: o.Channel, Patient: o.patient}); refundErr != nil {
			_, _ = h.finish(work, o, refunding, func(a *wallet, current *order) error {
				current.Status = paid
				return current.save(a)
			})
			return orderError(refundErr)
		}
	}
	updated, err := h.finish(work, o, refunding, func(a *wallet, current *order) error {
		return applyLocalRefund(a, current, r.Reason)
	})
	if err != nil {
		return orderError(err)
	}
	h.publish(work, updated)
	return h.orderResult(work, updated, nil)
}
