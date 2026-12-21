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
	unpaid   = "UNPAID"
	paying   = "PAYING"
	failed   = "FAILED"
	pending  = "DISPENSE_PENDING"
	paid     = "PAID"
	picked   = "PICKED_UP"
	refunded = "REFUNDED"
	leaseMS  = 12000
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
	_, err := a.Exec(`UPDATE pay_orders SET status=?,balance_paid_cents=?,channel_paid_cents=?,fail_code=?,channel=?,channel_trade_no=?,pickup_code=?,paid_at_ms=?,updated_at_ms=? WHERE order_no=?`,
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

func (h *Handler) GetOrder(ctx context.Context, r *billing.GetOrderReq) (*billing.OrderResp, error) {
	if r == nil || !valid(r.OrderNo) || !valid(r.PatientId) {
		return orderError(errno.ErrInvalidParam)
	}
	o := new(order)
	err := o.load(h.db.QueryRowContext(ctx, selectOrder+"order_no=?", r.OrderNo), r.PatientId)
	if errors.Is(err, sql.ErrNoRows) {
		return orderError(errno.ErrNotFound)
	}
	if err != nil {
		return orderError(err)
	}
	return h.orderResult(ctx, o, nil)
}

func (h *Handler) withOrder(ctx context.Context, patient, no string, run func(*wallet, *order) error) (*order, error) {
	if !valid(no) {
		return nil, errno.ErrInvalidParam
	}
	o := new(order)
	err := h.transact(ctx, patient, func(a *wallet) error {
		err := o.load(a.QueryRow(selectOrder+"order_no=?"+h.lock, no), patient)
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
	if r == nil || !valid(r.SessionId) || !valid(r.PrescriptionId) || r.TotalAmountCents <= 0 || len(r.Items) == 0 {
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
		err := o.load(a.QueryRow(selectOrder+`(session_id=? AND status<>'REFUNDED') OR prescription_id=?
 ORDER BY (status='REFUNDED'), created_at_ms DESC LIMIT 1`+h.lock, r.SessionId, r.PrescriptionId), r.PatientId)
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
		_, err = a.Exec(`INSERT INTO pay_orders(order_no,prescription_id,session_id,patient_id,items_json,total_amount_cents,status,balance_paid_cents,paid_at_ms,created_at_ms,updated_at_ms)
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
	updated, dispErr := h.dispense(work, o, rollbackReservation)
	if updated == nil || dispenseRejected(dispErr) {
		return orderError(dispErr)
	}
	// A transient failure leaves a funded order for a later pickup-code retry.
	return h.orderResult(work, updated, nil)
}

func (h *Handler) PayOrder(ctx context.Context, r *billing.PayOrderReq) (*billing.OrderResp, error) {
	if r == nil || !channelOK(r.Channel) {
		return orderError(errno.ErrInvalidParam)
	}
	acquired := false
	o, err := h.withOrder(ctx, r.PatientId, r.OrderNo, func(a *wallet, o *order) error {
		switch o.Status {
		case paid, picked, refunded:
			return nil
		case paying:
			if now()-o.updated <= leaseMS {
				return errno.ErrSessionBusy
			}
		// Take over the existing reservation, even if retry parameters changed.
		case pending:
		// PaidAtMs marks a funded order. Only retry dispensing.
		case unpaid, failed:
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
		return h.settlePayment(ctx, o)
	}
	if o.Status == refunded {
		err = errno.ErrInvalidParam.WithMsg("order refunded")
		if o.fail != 0 {
			err = errno.Errno{Code: o.fail, Msg: "dispense rejected, order refunded"}
		}
	}
	return h.orderResult(ctx, o, err)
}

// Fence late responses from expired owners using the timestamp of the lease.
func (h *Handler) finish(ctx context.Context, lease *order, run func(*wallet, *order) error) (*order, error) {
	return h.withOrder(ctx, lease.patient, lease.OrderNo, func(a *wallet, o *order) error {
		if o.Status != paying || o.updated != lease.updated {
			return errno.ErrSessionBusy
		}
		return run(a, o)
	})
}

// A cancelled caller must not cancel the compensation transaction.
func settlementContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), 8*time.Second)
}

func (h *Handler) settlePayment(ctx context.Context, o *order) (*billing.OrderResp, error) {
	work, cancel := settlementContext(ctx)
	defer cancel()
	if o.PaidAtMs == 0 {
		diff := o.TotalAmountCents - o.BalancePaidCents
		var trade string
		var chargeErr error
		if diff > 0 {
			trade, chargeErr = h.payments.Charge(work, payment.Request{OrderNo: o.OrderNo, Amount: diff, Channel: o.Channel, Patient: o.patient})
		}
		updated, err := h.finish(work, o, func(a *wallet, current *order) error {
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
	updated, dispErr := h.dispense(work, o, func(a *wallet, current *order, rejection error) error {
		current.fail = errno.CodeOf(rejection)
		return h.refund(work, a, current, "dispense rejected")
	})
	if updated == nil {
		return orderError(dispErr)
	}
	if updated.Status == paid || updated.Status == refunded {
		h.publish(work, updated)
	}
	return h.orderResult(work, updated, dispErr)
}

func rollbackReservation(a *wallet, current *order, _ error) error {
	if err := a.change(current.BalancePaidCents, "ORDER_PAY_ROLLBACK", "", current.OrderNo, "", ""); err != nil {
		return err
	}
	_, err := a.Exec("DELETE FROM pay_orders WHERE order_no=?", current.OrderNo)
	return err
}

func dispenseRejected(err error) bool {
	return errors.Is(err, errno.ErrInsufficientStock) || errors.Is(err, errno.ErrInvalidParam)
}

// A non-nil order means its transaction committed, even on a pharmacy error.
// A rejected prescription releases a wallet reservation during order creation,
// but a payment initiated later must be refunded through the original channels.
func (h *Handler) dispense(ctx context.Context, o *order, reject func(*wallet, *order, error) error) (*order, error) {
	req := &pharmacy.DispenseDrugsReq{OrderNo: o.OrderNo, PrescriptionId: o.PrescriptionId}
	if err := json.Unmarshal(o.items, &req.Items); err != nil {
		return nil, err
	}
	code, dispErr := h.pharmacy.Dispense(ctx, req)
	if dispErr == nil && code == "" {
		dispErr = errno.ErrInternal
	}
	updated, err := h.finish(ctx, o, func(a *wallet, current *order) error {
		switch {
		case dispErr == nil:
			current.Status, current.PickupCode = paid, code
		case dispenseRejected(dispErr):
			return reject(a, current, dispErr)
		default:
			current.Status = pending
		}
		return current.save(a)
	})
	if err != nil {
		return nil, err
	}
	return updated, dispErr
}

func (h *Handler) refund(ctx context.Context, a *wallet, o *order, reason string) error {
	if o.ChannelPaidCents > 0 {
		if err := h.payments.Refund(ctx, payment.Request{OrderNo: o.OrderNo, Amount: o.ChannelPaidCents, Channel: o.Channel, Patient: o.patient}); err != nil {
			return err
		}
	}
	if err := a.change(o.BalancePaidCents, "ORDER_REFUND", "", o.OrderNo, o.ChannelTradeNo, reason); err != nil {
		return err
	}
	o.Status, o.PickupCode = refunded, ""
	return o.save(a)
}

func (h *Handler) PickupOrder(ctx context.Context, r *billing.PickupOrderReq) (*billing.OrderResp, error) {
	if r == nil {
		return orderError(errno.ErrInvalidParam)
	}
	changed := false
	o, err := h.withOrder(ctx, r.PatientId, r.OrderNo, func(a *wallet, o *order) error {
		if o.Status == picked {
			return nil
		}
		if o.Status != paid || r.PickupCode == "" || r.PickupCode != o.PickupCode {
			return errno.ErrInvalidParam
		}
		if err := h.pharmacy.Pickup(ctx, o.OrderNo, r.PickupCode); err != nil {
			return err
		}
		changed = true
		o.Status = picked
		return o.save(a)
	})
	if err != nil {
		return orderError(err)
	}
	if changed {
		h.publish(ctx, o)
	}
	return h.orderResult(ctx, o, nil)
}

func (h *Handler) RefundOrder(ctx context.Context, r *billing.RefundOrderReq) (*billing.OrderResp, error) {
	if r == nil || len([]rune(r.Reason)) > 255 {
		return orderError(errno.ErrInvalidParam)
	}
	changed := false
	var reject error
	o, err := h.withOrder(ctx, r.PatientId, r.OrderNo, func(a *wallet, o *order) error {
		if o.Status == refunded {
			return nil
		}
		if o.Status != paid {
			return errno.ErrInvalidParam
		}
		err := h.pharmacy.Cancel(ctx, o.OrderNo)
		if errors.Is(err, errno.ErrInvalidParam) {
			changed, reject, o.Status = true, err, picked
			return o.save(a)
		}
		if err != nil {
			return err
		}
		changed = true
		return h.refund(ctx, a, o, r.Reason)
	})
	if err != nil {
		return orderError(err)
	}
	if changed {
		h.publish(ctx, o)
	}
	return h.orderResult(ctx, o, reject)
}
