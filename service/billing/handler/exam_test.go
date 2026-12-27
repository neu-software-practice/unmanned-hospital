package handler

import (
	"testing"

	b "github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

func examReq(id string) *b.CreateAndSettleOrderReq {
	return &b.CreateAndSettleOrderReq{
		PatientId: "P", SessionId: "ENC_VISIT", OrderType: examination,
		ExamId: id, ExamName: "胸部CT平扫", TotalAmountCents: 3500,
	}
}

func assertExamResponse(t *testing.T, o *b.OrderResp) {
	t.Helper()
	if o == nil || o.Base.Code != 0 || o.OrderType != examination || o.ExamId == "" || o.ExamName == "" ||
		o.PrescriptionId != "" || o.Items == nil || len(o.Items) != 0 || o.PickupCode != "" || o.Source != outpatient {
		t.Fatalf("invalid exam response: %+v", o)
	}
}

func TestExamValidationIdempotencyAndVisitSharing(t *testing.T) {
	h, m := setup(t, 10000)
	if _, err := h.UpdateAccountSettings(t.Context(), &b.UpdateAccountSettingsReq{PatientId: "P"}); err != nil {
		t.Fatal(err)
	}

	first := examReq("EXAM_ONE")
	first.SessionId = "ENC_1"
	created, _ := h.CreateAndSettleOrder(t.Context(), first)
	assertExamResponse(t, created)
	if created.Status != unpaid {
		t.Fatalf("auto deduction was disabled: %+v", created)
	}

	// A medication order and another examination may coexist in the same visit.
	drug := visitRx()
	drug.SessionId = "ENC_1"
	medicationOrder, _ := h.CreateAndSettleOrder(t.Context(), drug)
	if medicationOrder.Base.Code != 0 || medicationOrder.OrderType != medication || medicationOrder.PrescriptionId != "RX_1" || len(medicationOrder.Items) != 1 {
		t.Fatalf("medication order changed: %+v", medicationOrder)
	}
	second := examReq("EXAM_TWO")
	second.SessionId = "ENC_1"
	secondOrder, _ := h.CreateAndSettleOrder(t.Context(), second)
	assertExamResponse(t, secondOrder)
	if secondOrder.OrderNo == created.OrderNo {
		t.Fatal("different exam ids shared an order")
	}

	replay, _ := h.CreateAndSettleOrder(t.Context(), first)
	if replay.Base.Code != 0 || replay.OrderNo != created.OrderNo {
		t.Fatalf("exam id was not idempotent: %+v", replay)
	}
	for _, mismatch := range []*b.CreateAndSettleOrderReq{
		func() *b.CreateAndSettleOrderReq { r := examReq("EXAM_ONE"); r.SessionId = "ENC_OTHER"; return r }(),
		func() *b.CreateAndSettleOrderReq {
			r := examReq("EXAM_ONE")
			r.SessionId = "ENC_1"
			r.ExamName = "腹部超声"
			return r
		}(),
		func() *b.CreateAndSettleOrderReq {
			r := examReq("EXAM_ONE")
			r.SessionId = "ENC_1"
			r.TotalAmountCents++
			return r
		}(),
	} {
		if got, _ := h.CreateAndSettleOrder(t.Context(), mismatch); got.Base.Code != errno.ErrInvalidParam.Code {
			t.Fatalf("exam replay mismatch accepted: %+v", got)
		}
	}

	page := listOrders(t, h, &b.ListOrdersReq{PatientId: "P", SessionId: "ENC_1"})
	if page.Base.Code != 0 || page.Total != 3 || len(page.Orders) != 3 {
		t.Fatalf("same-visit orders were not retained: %+v", page)
	}
	foundExam := false
	for _, order := range page.Orders {
		if order.OrderType == examination {
			foundExam = true
			if order.PrescriptionId != "" || order.Items == nil || len(order.Items) != 0 || order.PickupCode != "" {
				t.Fatalf("exam summary leaked medication fields: %+v", order)
			}
		}
	}
	if !foundExam {
		t.Fatal("exam fields missing from order history")
	}
	var storedPrescription any
	if err := h.db.QueryRow("SELECT prescription_id FROM pay_orders WHERE order_no=?", created.OrderNo).Scan(&storedPrescription); err != nil || storedPrescription != nil {
		t.Fatalf("exam prescription_id must be SQL NULL: value=%v err=%v", storedPrescription, err)
	}
	if m.calls != 0 || len(m.charges) != 0 {
		t.Fatalf("create used pharmacy or channel: calls=%d charges=%v", m.calls, m.charges)
	}
}

func TestExamCreateRejectsInvalidShape(t *testing.T) {
	h, _ := setup(t, 0)
	cases := map[string]*b.CreateAndSettleOrderReq{
		"unknown type":   func() *b.CreateAndSettleOrderReq { r := examReq("EXAM_BAD1"); r.OrderType = "OTHER"; return r }(),
		"prescription":   func() *b.CreateAndSettleOrderReq { r := examReq("EXAM_BAD2"); r.PrescriptionId = "RX"; return r }(),
		"online session": func() *b.CreateAndSettleOrderReq { r := examReq("EXAM_BAD3"); r.SessionId = "SES"; return r }(),
		"exam prefix":    func() *b.CreateAndSettleOrderReq { r := examReq("BAD_4"); return r }(),
		"blank name":     func() *b.CreateAndSettleOrderReq { r := examReq("EXAM_BAD5"); r.ExamName = " "; return r }(),
		"zero amount":    func() *b.CreateAndSettleOrderReq { r := examReq("EXAM_BAD6"); r.TotalAmountCents = 0; return r }(),
		"items present": func() *b.CreateAndSettleOrderReq {
			r := examReq("EXAM_BAD7")
			r.Items = []*pharmacy.DispenseItem{{DrugId: 1, Boxes: 1}}
			return r
		}(),
		"item details present": func() *b.CreateAndSettleOrderReq {
			r := examReq("EXAM_BAD8")
			r.ItemDetails = []*b.OrderItem{}
			return r
		}(),
	}
	for name, req := range cases {
		if got, _ := h.CreateAndSettleOrder(t.Context(), req); got.Base.Code != errno.ErrInvalidParam.Code {
			t.Fatalf("%s accepted: %+v", name, got)
		}
	}
	var count int
	if err := h.db.QueryRow("SELECT COUNT(*) FROM pay_orders").Scan(&count); err != nil || count != 0 {
		t.Fatalf("invalid exam created rows: count=%d err=%v", count, err)
	}
}

func TestExamAutoPayBalanceRefundAndAuthorization(t *testing.T) {
	h, m := setup(t, 5000)
	o, _ := h.CreateAndSettleOrder(t.Context(), examReq("EXAM_AUTO"))
	assertExamResponse(t, o)
	if o.Status != paid || o.BalancePaidCents != 3500 || o.ChannelPaidCents != 0 || o.CurrentBalanceCents != 1500 || o.PaidAtMs == 0 {
		t.Fatalf("auto-pay state wrong: %+v", o)
	}
	if synced, _ := h.MarkOrderPickedUp(t.Context(), &b.MarkOrderPickedUpReq{OrderNo: o.OrderNo}); synced.Base.Code != errno.ErrInvalidParam.Code {
		t.Fatalf("exam pickup sync was accepted: %+v", synced)
	}
	if pickup, _ := h.PickupOrder(t.Context(), &b.PickupOrderReq{OrderNo: o.OrderNo, PatientId: "P", PickupCode: "PICK-123456"}); pickup.Base.Code != errno.ErrInvalidParam.Code {
		t.Fatalf("exam pickup was accepted: %+v", pickup)
	}
	if got, _ := h.RefundOrder(t.Context(), &b.RefundOrderReq{OrderNo: o.OrderNo, PatientId: "P"}); got.Base.Code != errno.ErrUnauthorized.Code {
		t.Fatalf("exam refund without authorization was accepted: %+v", got)
	}
	stillPaid, _ := h.GetOrder(t.Context(), &b.GetOrderReq{OrderNo: o.OrderNo, PatientId: "P"})
	if stillPaid.Status != paid || account(t, h).BalanceCents != 1500 {
		t.Fatalf("rejected refund changed state: %+v", stillPaid)
	}

	for range 2 {
		refund, _ := h.RefundOrder(t.Context(), &b.RefundOrderReq{OrderNo: o.OrderNo, PatientId: "P", Reason: "检查取消", ExamRefundAuthorized: true})
		if refund.Base.Code != 0 || refund.Status != refunded || refund.CurrentBalanceCents != 5000 || refund.PickupCode != "" {
			t.Fatalf("exam balance refund failed: %+v", refund)
		}
	}
	replay, _ := h.CreateAndSettleOrder(t.Context(), examReq("EXAM_AUTO"))
	if replay.Base.Code != 0 || replay.OrderNo != o.OrderNo || replay.Status != refunded {
		t.Fatalf("terminal exam replay was not idempotent: %+v", replay)
	}
	if m.calls != 0 || m.cancels != 0 || m.pickups != 0 || len(m.charges) != 0 || len(m.refunds) != 0 || len(m.events) != 0 {
		t.Fatalf("exam touched pharmacy, channel, or events: %+v", m)
	}
}

func TestExamDisableAutoDeductLeavesOrderPayable(t *testing.T) {
	h, _ := setup(t, 5000)
	if _, err := h.UpdateAccountSettings(t.Context(), &b.UpdateAccountSettingsReq{PatientId: "P", AutoDeduct: true}); err != nil {
		t.Fatal(err)
	}
	historical := examReq("EXAM_HISTORY")
	historical.DisableAutoDeduct = true
	o, _ := h.CreateAndSettleOrder(t.Context(), historical)
	assertExamResponse(t, o)
	if o.Status != unpaid || o.BalancePaidCents != 0 || o.PaidAtMs != 0 || account(t, h).BalanceCents != 5000 {
		t.Fatalf("historical exam was auto-deducted: %+v", o)
	}
	active := pay(t, h, o, true)
	if active.Status != paid || active.BalancePaidCents != 3500 || account(t, h).BalanceCents != 1500 {
		t.Fatalf("historical exam could not be paid actively: %+v", active)
	}
}

func TestExamMixedPaymentFailureRetry(t *testing.T) {
	h, m := setup(t, 1000)
	if _, err := h.UpdateAccountSettings(t.Context(), &b.UpdateAccountSettingsReq{PatientId: "P"}); err != nil {
		t.Fatal(err)
	}
	o, _ := h.CreateAndSettleOrder(t.Context(), examReq("EXAM_RETRY"))
	m.chargeErr = errno.ErrUpstreamTimeout
	failedOrder := pay(t, h, o, true)
	if failedOrder.Base.Code != errno.ErrUpstreamTimeout.Code || failedOrder.Status != failed || failedOrder.BalancePaidCents != 0 || account(t, h).BalanceCents != 1000 {
		t.Fatalf("failed mixed payment did not roll back balance: %+v", failedOrder)
	}
	m.chargeErr = nil
	paidOrder := pay(t, h, o, true)
	if paidOrder.Status != paid || paidOrder.BalancePaidCents != 1000 || paidOrder.ChannelPaidCents != 2500 ||
		len(m.charges) != 2 || m.calls != 0 || len(m.events) != 0 {
		t.Fatalf("failed exam payment did not retry cleanly: %+v charges=%v", paidOrder, m.charges)
	}
}

func TestExamPureBalanceMixedPayCancelAndLeases(t *testing.T) {
	h, m := setup(t, 3500)
	if _, err := h.UpdateAccountSettings(t.Context(), &b.UpdateAccountSettingsReq{PatientId: "P"}); err != nil {
		t.Fatal(err)
	}

	balanceOnly, _ := h.CreateAndSettleOrder(t.Context(), examReq("EXAM_BALANCE"))
	balanceOnly = pay(t, h, balanceOnly, true)
	if balanceOnly.Status != paid || balanceOnly.BalancePaidCents != 3500 || balanceOnly.ChannelPaidCents != 0 || len(m.charges) != 0 {
		t.Fatalf("balance-only exam payment failed: %+v", balanceOnly)
	}

	h, m = setup(t, 1000)
	if _, err := h.UpdateAccountSettings(t.Context(), &b.UpdateAccountSettingsReq{PatientId: "P"}); err != nil {
		t.Fatal(err)
	}
	mixed, _ := h.CreateAndSettleOrder(t.Context(), examReq("EXAM_MIXED"))
	mixed = pay(t, h, mixed, true)
	if mixed.Status != paid || mixed.BalancePaidCents != 1000 || mixed.ChannelPaidCents != 2500 || len(m.charges) != 1 || m.charges[0] != 2500 {
		t.Fatalf("mixed exam payment failed: %+v charges=%v", mixed, m.charges)
	}
	cancelMe, _ := h.CreateAndSettleOrder(t.Context(), examReq("EXAM_CANCEL"))
	cancelledOrder, _ := h.CancelOrder(t.Context(), &b.CancelOrderReq{OrderNo: cancelMe.OrderNo, PatientId: "P"})
	if cancelledOrder.Base.Code != 0 || cancelledOrder.Status != cancelled || m.cancels != 0 {
		t.Fatalf("exam cancellation failed: %+v", cancelledOrder)
	}

	// Expired PAYING and REFUNDING leases remain recoverable through the same fences.
	leasePay, _ := h.CreateAndSettleOrder(t.Context(), examReq("EXAM_PAY_LEASE"))
	if _, err := h.db.Exec("UPDATE pay_orders SET status='PAYING',balance_paid_cents=0,channel_paid_cents=0,updated_at_ms=0 WHERE order_no=?", leasePay.OrderNo); err != nil {
		t.Fatal(err)
	}
	recovered, _ := h.PayOrder(t.Context(), &b.PayOrderReq{OrderNo: leasePay.OrderNo, PatientId: "P", Channel: "mockpay"})
	if recovered.Base.Code != 0 || recovered.Status != paid || recovered.ChannelPaidCents != 3500 {
		t.Fatalf("expired exam payment lease was not recovered: %+v", recovered)
	}
	if _, err := h.db.Exec("UPDATE pay_orders SET status='REFUNDING',updated_at_ms=0 WHERE order_no=?", recovered.OrderNo); err != nil {
		t.Fatal(err)
	}
	refundedOrder, _ := h.RefundOrder(t.Context(), &b.RefundOrderReq{OrderNo: recovered.OrderNo, PatientId: "P", ExamRefundAuthorized: true})
	if refundedOrder.Base.Code != 0 || refundedOrder.Status != refunded || len(m.refunds) != 1 || m.refunds[0] != 3500 || m.cancels != 0 {
		t.Fatalf("expired exam refund lease was not recovered: %+v refunds=%v", refundedOrder, m.refunds)
	}
}
