package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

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
	cancelled       = "CANCELLED"
	leaseMS         = 12000
	medication      = "MEDICATION"
	examination     = "EXAMINATION"
	inpatient       = "INPATIENT"
	registration    = "REGISTRATION"
)

type order struct {
	billing.OrderResp
	patient      string
	fail         int32
	updated      int64
	inpatientRef string
}

const selectOrder = `SELECT order_no,COALESCE(prescription_id,''),session_id,patient_id,items_json,total_amount_cents,
 balance_paid_cents,channel_paid_cents,status,fail_code,channel,channel_trade_no,pickup_code,paid_at_ms,created_at_ms,updated_at_ms,
 order_type,COALESCE(exam_id,''),exam_name,COALESCE(inpatient_ref,'') FROM pay_orders WHERE `

const (
	online     = "ONLINE"
	outpatient = "OUTPATIENT"
)

func orderSource(sessionID string) string {
	if strings.HasPrefix(sessionID, "ENC_") || strings.HasPrefix(sessionID, "APPT_") {
		return outpatient
	}
	return online
}

func (o *order) requiresDispense() bool { return o.OrderType == medication }

func (o *order) scan(row interface{ Scan(...any) error }) error {
	var items []byte
	err := row.Scan(&o.OrderNo, &o.PrescriptionId, &o.SessionId, &o.patient, &items, &o.TotalAmountCents,
		&o.BalancePaidCents, &o.ChannelPaidCents, &o.Status, &o.fail, &o.Channel, &o.ChannelTradeNo,
		&o.PickupCode, &o.PaidAtMs, &o.CreatedAtMs, &o.updated, &o.OrderType, &o.ExamId, &o.ExamName,
		&o.inpatientRef)
	if err != nil {
		return err
	}
	o.Source = orderSource(o.SessionId)
	if o.OrderType == "" {
		o.OrderType = medication
	}
	if o.OrderType == inpatient {
		o.Source = inpatient
		o.ExternalRef = o.inpatientRef
	}
	// Existing rows only contain drug_id and boxes. Never infer historical
	// prices or dosage from today's pharmacy catalog.
	return json.Unmarshal(items, &o.Items)
}

func (o *order) load(row interface{ Scan(...any) error }, patient string) error {
	if err := o.scan(row); err != nil {
		return err
	}
	if o.patient != patient {
		return errno.ErrUnauthorized
	}
	return nil
}

func (o *order) saveTx(ctx context.Context, tx *sql.Tx) error {
	o.updated = now()
	_, err := tx.ExecContext(ctx, `UPDATE pay_orders SET status=?,balance_paid_cents=?,channel_paid_cents=?,fail_code=?,channel=?,channel_trade_no=?,pickup_code=?,paid_at_ms=?,updated_at_ms=? WHERE order_no=?`,
		o.Status, o.BalancePaidCents, o.ChannelPaidCents, o.fail, o.Channel, o.ChannelTradeNo, o.PickupCode, o.PaidAtMs, o.updated, o.OrderNo)
	return err
}

func (o *order) save(a *wallet) error {
	return o.saveTx(a.ctx, a.Tx)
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
	case "", unpaid, paying, paid, picked, dispensePending, refunding, refunded, failed, cancelled:
		return true
	default:
		return false
	}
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

func validVisitLine(item *billing.OrderItem) bool {
	if item.Boxes > 999 || strings.TrimSpace(item.DrugName) == "" || strings.TrimSpace(item.Spec) == "" {
		return false
	}
	for _, text := range []string{item.Dosage, item.Frequency, item.Duration} {
		if strings.TrimSpace(text) == "" || utf8.RuneCountInString(text) > 100 {
			return false
		}
	}
	return true
}

// The signed snapshot must describe exactly what will be dispensed and billed.
// Pre-upgrade online clients may still send just the pharmacy lines.
func snapshot(r *billing.CreateAndSettleOrderReq) ([]*billing.OrderItem, error) {
	if len(r.Items) == 0 || len(r.Items) > 20 || r.TotalAmountCents <= 0 {
		return nil, errno.ErrInvalidParam
	}
	isVisit := orderSource(r.SessionId) == outpatient
	if (r.ItemDetails != nil || isVisit) && len(r.ItemDetails) != len(r.Items) {
		return nil, errno.ErrInvalidParam
	}
	items := make([]*billing.OrderItem, len(r.Items))
	seen := map[int64]bool{}
	var total int64
	for i, item := range r.Items {
		if item == nil || item.DrugId <= 0 || item.Boxes <= 0 || seen[item.DrugId] {
			return nil, errno.ErrInvalidParam
		}
		seen[item.DrugId] = true
		if r.ItemDetails == nil {
			items[i] = &billing.OrderItem{DrugId: item.DrugId, Boxes: item.Boxes}
			continue
		}
		line := r.ItemDetails[i]
		if line == nil || line.DrugId != item.DrugId || line.Boxes != item.Boxes ||
			line.UnitPriceCents <= 0 || line.UnitPriceCents > (r.TotalAmountCents-total)/int64(item.Boxes) {
			return nil, errno.ErrInvalidParam
		}
		if isVisit && !validVisitLine(line) {
			return nil, errno.ErrInvalidParam
		}
		total += line.UnitPriceCents * int64(item.Boxes)
		items[i] = line
	}
	if r.ItemDetails != nil && total != r.TotalAmountCents {
		return nil, errno.ErrInvalidParam
	}
	return items, nil
}

func normalizeOrderType(orderType string) (string, bool) {
	if orderType == "" {
		return medication, true
	}
	return orderType, orderType == medication || orderType == examination || orderType == inpatient || orderType == registration
}

func validPrefixedID(id, prefix string) bool {
	return validID(id) && strings.HasPrefix(id, prefix) && len(id) > len(prefix)
}

func validExamName(name string) bool {
	return name != "" && strings.TrimSpace(name) == name && utf8.RuneCountInString(name) <= 255
}

func prepareCreate(r *billing.CreateAndSettleOrderReq) (string, []*billing.OrderItem, error) {
	if r == nil || !validID(r.SessionId) {
		return "", nil, errno.ErrInvalidParam
	}
	orderType, ok := normalizeOrderType(r.OrderType)
	if !ok {
		return "", nil, errno.ErrInvalidParam
	}
	if orderType == medication {
		if !validID(r.PrescriptionId) || r.ExamId != "" || r.ExamName != "" {
			return "", nil, errno.ErrInvalidParam
		}
		items, err := snapshot(r)
		return medication, items, err
	}
	if orderType == examination {
		if r.PrescriptionId != "" || !validPrefixedID(r.SessionId, "ENC_") ||
			!validPrefixedID(r.ExamId, "EXAM_") || !validExamName(r.ExamName) ||
			r.TotalAmountCents <= 0 || len(r.Items) != 0 || r.ItemDetails != nil ||
			r.ExternalRef != "" {
			return "", nil, errno.ErrInvalidParam
		}
		return examination, []*billing.OrderItem{}, nil
	}
	if orderType == registration {
		if r.PrescriptionId != "" || r.ExamId != "" || r.ExamName != "" || r.ExternalRef != "" ||
			!validPrefixedID(r.SessionId, "APPT_") || r.TotalAmountCents <= 0 || len(r.Items) != 0 || r.ItemDetails != nil {
			return "", nil, errno.ErrInvalidParam
		}
		return registration, []*billing.OrderItem{}, nil
	}
	if r.PrescriptionId != "" || r.ExamId != "" || r.ExamName != "" ||
		!validPrefixedID(r.SessionId, "ENC_") ||
		!validPrefixedID(r.ExternalRef, "STL_") ||
		r.TotalAmountCents <= 0 || len(r.Items) != 0 || r.ItemDetails != nil {
		return "", nil, errno.ErrInvalidParam
	}
	return inpatient, []*billing.OrderItem{}, nil
}

func sameExamOrder(o *order, r *billing.CreateAndSettleOrderReq) bool {
	return o.OrderType == examination && o.PrescriptionId == "" && o.SessionId == r.SessionId &&
		o.ExamId == r.ExamId && o.ExamName == r.ExamName && o.TotalAmountCents == r.TotalAmountCents &&
		len(o.Items) == 0 && o.Source == outpatient
}

func sameInpatientOrder(o *order, r *billing.CreateAndSettleOrderReq) bool {
	return o.OrderType == inpatient && o.PrescriptionId == "" &&
		o.SessionId == r.SessionId && o.inpatientRef == r.ExternalRef &&
		o.TotalAmountCents == r.TotalAmountCents && len(o.Items) == 0 &&
		o.Source == inpatient
}

func sameRegistrationOrder(o *order, r *billing.CreateAndSettleOrderReq) bool {
	return o.OrderType == registration && o.PrescriptionId == "" && o.SessionId == r.SessionId &&
		o.TotalAmountCents == r.TotalAmountCents && len(o.Items) == 0 && o.Source == outpatient
}

func (h *Handler) createRegistrationOrder(ctx context.Context, r *billing.CreateAndSettleOrderReq) (*billing.OrderResp, error) {
	o := new(order)
	err := h.transact(ctx, r.PatientId, func(a *wallet) error {
		err := o.load(a.QueryRowContext(a.ctx, selectOrder+"order_type=? AND session_id=?"+h.dialect.lock,
			registration, r.SessionId), r.PatientId)
		if err == nil {
			if !sameRegistrationOrder(o, r) {
				return errno.ErrInvalidParam.WithMsg("挂号订单与原订单不一致")
			}
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		o.patient, o.SessionId, o.OrderType = a.patient, r.SessionId, registration
		o.PrescriptionId, o.ExamId, o.ExamName = "", "", ""
		o.OrderNo, o.Status, o.TotalAmountCents = idgen.NewOrderNo(), unpaid, r.TotalAmountCents
		o.Items, o.Source, o.CreatedAtMs = []*billing.OrderItem{}, outpatient, now()
		o.updated = o.CreatedAtMs
		_, err = a.ExecContext(a.ctx, `INSERT INTO pay_orders(order_no,prescription_id,session_id,patient_id,items_json,
 total_amount_cents,status,balance_paid_cents,paid_at_ms,created_at_ms,updated_at_ms,order_type,exam_id,exam_name)
 VALUES(?,NULL,?,?,?,?,?,0,0,?,?,?,NULL,'')`, o.OrderNo, o.SessionId, a.patient, "[]", o.TotalAmountCents,
			o.Status, o.updated, o.updated, registration)
		return err
	})
	if err != nil {
		return orderError(err)
	}
	return h.orderResult(ctx, o, nil)
}

func (h *Handler) createInpatientOrder(
	ctx context.Context, r *billing.CreateAndSettleOrderReq,
) (*billing.OrderResp, error) {
	o := new(order)
	err := h.transact(ctx, r.PatientId, func(a *wallet) error {
		err := o.load(a.QueryRowContext(a.ctx,
			selectOrder+"inpatient_ref=?"+h.dialect.lock, r.ExternalRef), r.PatientId) //nolint:gosec // G202: static SQL dialect constant.
		if err == nil {
			if !sameInpatientOrder(o, r) {
				return errno.ErrInvalidParam.WithMsg("住院总账订单与原订单不一致")
			}
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		o.patient, o.SessionId, o.OrderType = a.patient, r.SessionId, inpatient
		o.PrescriptionId, o.ExamId, o.ExamName = "", "", ""
		o.inpatientRef, o.ExternalRef = r.ExternalRef, r.ExternalRef
		o.OrderNo, o.Status, o.TotalAmountCents = idgen.NewOrderNo(), unpaid, r.TotalAmountCents
		o.Items, o.Source, o.CreatedAtMs = []*billing.OrderItem{}, inpatient, now()
		o.updated = o.CreatedAtMs
		if !r.DisableAutoDeduct && a.auto && a.balance >= o.TotalAmountCents {
			o.Status, o.BalancePaidCents, o.PaidAtMs = paid, o.TotalAmountCents, o.updated
			if err = a.change(-o.BalancePaidCents, "ORDER_PAY", "", o.OrderNo, "", "inpatient settlement"); err != nil {
				return err
			}
		}
		_, err = a.ExecContext(a.ctx, `INSERT INTO pay_orders(order_no,prescription_id,session_id,patient_id,items_json,
 total_amount_cents,status,balance_paid_cents,paid_at_ms,created_at_ms,updated_at_ms,
 order_type,exam_id,exam_name,inpatient_ref)
 VALUES(?,NULL,?,?,?,?,?,?,?,?,?,?,NULL,'',?)`, o.OrderNo, o.SessionId, a.patient, "[]",
			o.TotalAmountCents, o.Status, o.BalancePaidCents, o.PaidAtMs, o.updated, o.updated,
			inpatient, o.inpatientRef)
		return err
	})
	if err != nil {
		return orderError(err)
	}
	return h.orderResult(ctx, o, nil)
}

func (h *Handler) createExamOrder(ctx context.Context, r *billing.CreateAndSettleOrderReq) (*billing.OrderResp, error) {
	o := new(order)
	err := h.transact(ctx, r.PatientId, func(a *wallet) error {
		err := o.load(a.QueryRowContext(a.ctx, selectOrder+"exam_id=?"+h.dialect.lock, r.ExamId), r.PatientId) //nolint:gosec // G202: static SQL dialect constant.
		if err == nil {
			if !sameExamOrder(o, r) {
				return errno.ErrInvalidParam.WithMsg("检查订单与原订单不一致")
			}
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		o.patient, o.SessionId, o.OrderType = a.patient, r.SessionId, examination
		o.ExamId, o.ExamName, o.PrescriptionId = r.ExamId, r.ExamName, ""
		o.OrderNo, o.Status, o.TotalAmountCents = idgen.NewOrderNo(), unpaid, r.TotalAmountCents
		o.Items, o.Source, o.CreatedAtMs = []*billing.OrderItem{}, outpatient, now()
		o.updated = o.CreatedAtMs
		// Backfilled historical examination orders must wait for an explicit patient
		// payment; the wallet setting only auto-deducts newly opened examinations.
		if !r.DisableAutoDeduct && a.auto && a.balance >= o.TotalAmountCents {
			o.Status, o.BalancePaidCents, o.PaidAtMs = paid, o.TotalAmountCents, o.updated
			if err = a.change(-o.BalancePaidCents, "ORDER_PAY", "", o.OrderNo, "", ""); err != nil {
				return err
			}
		}
		_, err = a.ExecContext(a.ctx, `INSERT INTO pay_orders(order_no,prescription_id,session_id,patient_id,items_json,
 total_amount_cents,status,balance_paid_cents,paid_at_ms,created_at_ms,updated_at_ms,order_type,exam_id,exam_name)
 VALUES(?,NULL,?,?,?,?,?,?,?,?,?,?,?,?)`, o.OrderNo, o.SessionId, a.patient, "[]", o.TotalAmountCents,
			o.Status, o.BalancePaidCents, o.PaidAtMs, o.updated, o.updated, examination, o.ExamId, o.ExamName)
		return err
	})
	if err != nil {
		return orderError(err)
	}
	return h.orderResult(ctx, o, nil)
}

func (h *Handler) CreateAndSettleOrder(ctx context.Context, r *billing.CreateAndSettleOrderReq) (*billing.OrderResp, error) {
	orderType, items, err := prepareCreate(r)
	if err != nil {
		return orderError(err)
	}
	if orderType == examination {
		return h.createExamOrder(ctx, r)
	}
	if orderType == inpatient {
		return h.createInpatientOrder(ctx, r)
	}
	if orderType == registration {
		return h.createRegistrationOrder(ctx, r)
	}
	raw, err := json.Marshal(items)
	if err != nil {
		return orderError(err)
	}
	o := new(order)
	auto := false
	isVisit := orderSource(r.SessionId) == outpatient
	err = h.transact(ctx, r.PatientId, func(a *wallet) error {
		// A previously delivered prescription wins over any newer replacement.
		// For a new ID, only refunded or cancelled visits may be replaced.
		err := o.load(a.QueryRowContext(a.ctx, selectOrder+`prescription_id=? OR
 (session_id=? AND order_type<>'EXAMINATION' AND status<>'REFUNDED' AND (status<>'CANCELLED' OR ?=0))
 ORDER BY (prescription_id=?) DESC, created_at_ms DESC LIMIT 1`+h.dialect.lock, r.PrescriptionId, r.SessionId, isVisit, r.PrescriptionId), r.PatientId) //nolint:gosec // G202: static SQL dialect constant.
		if err == nil && (isVisit || o.Source == outpatient) {
			if o.SessionId != r.SessionId || o.PrescriptionId != r.PrescriptionId || o.TotalAmountCents != r.TotalAmountCents ||
				!slices.EqualFunc(o.Items, items, func(a, b *billing.OrderItem) bool { return a != nil && *a == *b }) {
				return errno.ErrInvalidParam.WithMsg("门诊处方与原订单不一致")
			}
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		o.patient, o.SessionId, o.PrescriptionId = a.patient, r.SessionId, r.PrescriptionId
		o.OrderNo, o.Status, o.TotalAmountCents = idgen.NewOrderNo(), unpaid, r.TotalAmountCents
		o.Items, o.Source, o.OrderType, o.CreatedAtMs = items, orderSource(r.SessionId), medication, now()
		o.updated = o.CreatedAtMs
		auto = a.auto && a.balance >= r.TotalAmountCents
		if auto {
			o.Status, o.BalancePaidCents, o.PaidAtMs = paying, r.TotalAmountCents, o.updated
			if err = a.change(-o.BalancePaidCents, "ORDER_PAY", "", o.OrderNo, "", ""); err != nil {
				return err
			}
		}
		_, err = a.ExecContext(a.ctx, `INSERT INTO pay_orders(order_no,prescription_id,session_id,patient_id,items_json,total_amount_cents,status,balance_paid_cents,paid_at_ms,created_at_ms,updated_at_ms)
 VALUES(?,?,?,?,?,?,?,?,?,?,?)`, o.OrderNo, o.PrescriptionId, o.SessionId, a.patient, string(raw), o.TotalAmountCents, o.Status, o.BalancePaidCents, o.PaidAtMs, o.updated, o.updated)
		return err
	})
	if err != nil {
		return orderError(err)
	}
	if !auto {
		if isVisit && o.Status == refunded && o.fail != 0 {
			return h.orderResult(ctx, o, errno.Errno{Code: o.fail, Msg: "发药失败，已退款"})
		}
		return h.orderResult(ctx, o, nil)
	}
	work, cancel := settlementContext(ctx)
	defer cancel()
	outcome, txErr := h.dispense(work, o, rollbackReservation)
	if txErr != nil {
		return orderError(txErr)
	}
	if dispenseRejected(outcome.err) {
		if isVisit {
			return h.orderResult(work, outcome.order, outcome.err)
		}
		return orderError(outcome.err)
	}
	// A transient failure leaves a funded order for a later pickup-code retry.
	return h.orderResult(work, outcome.order, nil)
}

func (h *Handler) CancelOrder(ctx context.Context, r *billing.CancelOrderReq) (*billing.OrderResp, error) {
	if r == nil {
		return orderError(errno.ErrInvalidParam)
	}
	changed := false
	o, err := h.withOrder(ctx, r.PatientId, r.OrderNo, func(a *wallet, current *order) error {
		if current.Status == cancelled {
			return nil
		}
		if (current.Status != unpaid && current.Status != failed) || current.BalancePaidCents != 0 || current.ChannelPaidCents != 0 || current.PaidAtMs != 0 {
			return errno.ErrSessionBusy.WithMsg("仅可取消待支付或支付失败的订单，请刷新订单状态")
		}
		current.Status = cancelled
		changed = true
		return current.save(a)
	})
	if err != nil {
		return orderError(err)
	}
	if changed {
		h.publish(ctx, o)
	}
	return h.orderResult(ctx, o, nil)
}

func (h *Handler) PayOrder(ctx context.Context, r *billing.PayOrderReq) (*billing.OrderResp, error) {
	if r == nil || !channelOK(r.Channel) {
		return orderError(errno.ErrInvalidParam)
	}
	acquired := false
	needsCharge := false
	o, err := h.withOrder(ctx, r.PatientId, r.OrderNo, func(a *wallet, o *order) error {
		switch o.Status {
		case cancelled:
			return errno.ErrSessionBusy.WithMsg("订单已取消")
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
				if !current.requiresDispense() {
					current.Status = paid
				}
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
		if !o.requiresDispense() {
			return h.orderResult(work, o, nil)
		}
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

func rollbackReservation(a *wallet, current *order, rejection error) error {
	if current.Source == outpatient {
		// Keep a terminal refund so a replayed delivery cannot reserve funds again.
		current.fail = errno.CodeOf(rejection)
		return applyLocalRefund(a, current, "dispense rejected")
	}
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
	if err := o.save(a); err != nil {
		return err
	}
	return nil
}

type dispenseOutcome struct {
	order *order
	err   error
}

func hasItemSnapshot(items []*billing.OrderItem) bool {
	for _, line := range items {
		if line != nil && (line.DrugName != "" || line.Spec != "" || line.UnitPriceCents > 0 ||
			line.Dosage != "" || line.Frequency != "" || line.Duration != "") {
			return true
		}
	}
	return false
}

// dispense calls pharmacy and (if rejected) refunds the payment channel outside any DB tx,
// then commits the resulting order state in a short fencing transaction.
// A nil error guarantees outcome.order was committed; outcome.err carries any business/upstream error.
func (h *Handler) dispense(ctx context.Context, o *order, reject func(*wallet, *order, error) error) (dispenseOutcome, error) {
	if !o.requiresDispense() {
		return dispenseOutcome{}, errno.ErrInvalidParam
	}
	source := o.Source
	if source == "" {
		source = orderSource(o.SessionId)
	}
	paidAt := o.PaidAtMs
	req := &pharmacy.DispenseDrugsReq{
		OrderNo:        o.OrderNo,
		PrescriptionId: o.PrescriptionId,
		Source:         &source,
		PaidAtMs:       &paidAt,
		Items:          make([]*pharmacy.DispenseItem, 0, len(o.Items)),
	}
	includeDetails := hasItemSnapshot(o.Items)
	if includeDetails {
		req.ItemDetails = make([]*pharmacy.DispenseOrderItem, 0, len(o.Items))
	}
	for _, line := range o.Items {
		if line == nil {
			return dispenseOutcome{}, errno.ErrInternal
		}
		req.Items = append(req.Items, &pharmacy.DispenseItem{DrugId: line.DrugId, Boxes: line.Boxes})
		if includeDetails {
			req.ItemDetails = append(req.ItemDetails, &pharmacy.DispenseOrderItem{
				DrugId:         line.DrugId,
				DrugName:       line.DrugName,
				Spec:           line.Spec,
				Boxes:          line.Boxes,
				UnitPriceCents: line.UnitPriceCents,
				Dosage:         line.Dosage,
				Frequency:      line.Frequency,
				Duration:       line.Duration,
			})
		}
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
	updated, _, err := h.confirmPickup(ctx, o, r.PickupCode)
	if err != nil {
		return orderError(err)
	}
	return h.orderResult(ctx, updated, nil)
}

// Only the first successful state transition authorizes a physical handoff.
// A repeated self-service request can still read the same final order state.
func (h *Handler) confirmPickup(ctx context.Context, o *order, code string) (*order, bool, error) {
	if !o.requiresDispense() {
		return nil, false, errno.ErrInvalidParam
	}
	if o.Status == picked {
		return o, false, nil
	}
	if o.Status != paid || code == "" || code != o.PickupCode {
		return nil, false, errno.ErrInvalidParam
	}
	// Pharmacy arbitrates pickup vs cancel atomically, outside our DB transaction.
	if err := h.pharmacy.Pickup(ctx, o.OrderNo, code); err != nil {
		return nil, false, err
	}
	changed := false
	updated, err := h.withOrder(ctx, o.patient, o.OrderNo, func(a *wallet, current *order) error {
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
		return nil, false, err
	}
	if changed {
		h.publish(ctx, updated)
	}
	return updated, changed, nil
}

func (h *Handler) RefundOrder(ctx context.Context, r *billing.RefundOrderReq) (*billing.OrderResp, error) {
	if r == nil || len([]rune(r.Reason)) > 255 {
		return orderError(errno.ErrInvalidParam)
	}
	acquired := false
	o, err := h.withOrder(ctx, r.PatientId, r.OrderNo, func(a *wallet, o *order) error {
		if o.OrderType == examination && !r.ExamRefundAuthorized {
			return errno.ErrUnauthorized.WithMsg("检查退款未获授权")
		}
		if o.OrderType == inpatient && !r.InpatientRefundAuthorized {
			return errno.ErrUnauthorized.WithMsg("住院退款未获审批授权")
		}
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
	if o.requiresDispense() {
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

// MarkOrderPickedUp asynchronously syncs a medication order's master-ledger status
// to PICKED_UP after pharmacy has already completed physical handoff.
func (h *Handler) MarkOrderPickedUp(ctx context.Context, r *billing.MarkOrderPickedUpReq) (*billing.OrderResp, error) {
	if r == nil || !validID(r.OrderNo) {
		return orderError(errno.ErrInvalidParam)
	}
	tx, err := h.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return orderError(err)
	}
	defer tx.Rollback()

	o := new(order)
	err = o.scan(tx.QueryRowContext(ctx, selectOrder+"order_no=?"+h.dialect.lock, r.OrderNo)) //nolint:gosec // G202: static SQL dialect constant.
	if errors.Is(err, sql.ErrNoRows) {
		return orderError(errno.ErrNotFound)
	}
	if err != nil {
		return orderError(err)
	}
	if !o.requiresDispense() {
		return orderError(errno.ErrInvalidParam)
	}
	changed := false
	switch o.Status {
	case picked:
	case paid:
		o.Status = picked
		if err = o.saveTx(ctx, tx); err != nil {
			return orderError(err)
		}
		changed = true
	default:
		return orderError(errno.ErrInvalidParam)
	}
	if err = tx.Commit(); err != nil {
		return orderError(err)
	}
	if changed {
		h.publish(ctx, o)
	}
	return h.orderResult(ctx, o, nil)
}
