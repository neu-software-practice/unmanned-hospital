package handler

import (
	"testing"

	b "github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

func TestCancelAndReplaceOrder(t *testing.T) {
	for _, failedCharge := range []bool{false, true} {
		h, m := setup(t, 500)
		ctx := t.Context()
		first, _ := h.CreateAndSettleOrder(ctx, visitRx())
		if failedCharge {
			m.chargeErr = errno.ErrUpstreamTimeout
			if got := pay(t, h, first, true); got.Status != failed {
				t.Fatal(got)
			}
		}
		if other, _ := h.CancelOrder(ctx, &b.CancelOrderReq{OrderNo: first.OrderNo, PatientId: "P2"}); other.Base.Code != 40101 {
			t.Fatal(other)
		}
		for range 2 {
			got, err := h.CancelOrder(ctx, &b.CancelOrderReq{OrderNo: first.OrderNo, PatientId: "P"})
			if err != nil || got.Base.Code != 0 || got.Status != cancelled || got.CurrentBalanceCents != 500 {
				t.Fatal(got, err)
			}
		}
		if got := pay(t, h, first, true); got.Base.Code != 40901 || m.calls != 0 || len(m.refunds) != 0 || len(m.events) != 0 {
			t.Fatal(got, m)
		}
		second := visitRx()
		second.PrescriptionId = "RX_REPLACEMENT"
		replacement, _ := h.CreateAndSettleOrder(ctx, second)
		if replacement.Base.Code != 0 || replacement.OrderNo == first.OrderNo || replacement.Status != unpaid {
			t.Fatal(replacement)
		}
		second.PrescriptionId = "RX_CONFLICT"
		if other, _ := h.CreateAndSettleOrder(ctx, second); other.Base.Code != 40001 {
			t.Fatal(other)
		}
		replay, _ := h.CreateAndSettleOrder(ctx, visitRx())
		if replay.OrderNo != first.OrderNo || replay.Status != cancelled {
			t.Fatal(replay)
		}
		page := listOrders(t, h, &b.ListOrdersReq{PatientId: "P", Status: cancelled, SessionId: "ENC_1", PrescriptionId: first.PrescriptionId})
		if !page.PrescriptionFilterApplied || page.Total != 1 || len(page.Orders) != 1 || page.Orders[0].OrderNo != first.OrderNo {
			t.Fatal(page)
		}
		page = listOrders(t, h, &b.ListOrdersReq{PatientId: "P", Status: unpaid, PrescriptionId: first.PrescriptionId})
		if page.Total != 0 || len(page.Orders) != 0 {
			t.Fatal(page)
		}
	}
}

func TestCancelOrderOnlyBeforePayment(t *testing.T) {
	h, m := setup(t, 100)
	ctx := t.Context()
	o := create(t, h)
	for range 2 {
		got, _ := h.CancelOrder(ctx, &b.CancelOrderReq{OrderNo: o.OrderNo, PatientId: "P"})
		if got.Status != cancelled || got.Base.Code != 0 {
			t.Fatal(got)
		}
	}
	if len(m.events) != 1 {
		t.Fatalf("online cancellation events=%d", len(m.events))
	}
	for i, status := range []string{paying, paid, dispensePending, picked, refunding, refunded} {
		insertOrderForHistory(t, h, status, "P", status, int64(i+1))
		got, _ := h.CancelOrder(ctx, &b.CancelOrderReq{OrderNo: status, PatientId: "P"})
		if got.Base.Code != 40901 {
			t.Fatal(status, got)
		}
	}
}

func TestDispenserPreviewAndConfirmation(t *testing.T) {
	h, m := setup(t, 5000)
	ctx := t.Context()
	o, _ := h.CreateAndSettleOrder(ctx, visitRx())
	preview, err := h.RedeemPickup(ctx, &b.RedeemPickupReq{PickupCode: o.PickupCode})
	if err != nil || preview.Base.Code != 0 || preview.Status != paid || len(preview.Items) != 1 ||
		*preview.Items[0] != (b.PickupItem{DrugId: 1, DrugName: "药品甲", Spec: "规格甲", Boxes: 1}) || m.pickups != 0 {
		t.Fatal(preview, err)
	}
	for _, confirm := range []bool{true, true, false} {
		got, err := h.RedeemPickup(ctx, &b.RedeemPickupReq{PickupCode: o.PickupCode, Confirm: confirm})
		if err != nil || got.Base.Code != 0 || got.Status != picked || len(got.Items) != 1 || *got.Items[0] != *preview.Items[0] || m.pickups != 1 {
			t.Fatal(got, err)
		}
	}
	if got, _ := h.RefundOrder(ctx, &b.RefundOrderReq{PatientId: "P", OrderNo: o.OrderNo}); got.Base.Code != 40001 {
		t.Fatal(got)
	}
}

func TestDispenserRejectsMissingAmbiguousOrRefundedCode(t *testing.T) {
	h, m := setup(t, 10000)
	ctx := t.Context()
	invalid := func(code string, want int32) {
		t.Helper()
		got, err := h.RedeemPickup(ctx, &b.RedeemPickupReq{PickupCode: code, Confirm: true})
		if err != nil || got.Base.Code != want || len(got.Items) != 0 || m.pickups != 0 {
			t.Fatal(got, err)
		}
	}
	invalid("", 40001)
	invalid("PICK-ABCDEF", 40401)
	first := create(t, h)
	// The test pharmacy deliberately returns the same code for every order.
	second, _ := h.CreateAndSettleOrder(ctx, visitRx())
	invalid(first.PickupCode, 40901)
	for _, o := range []*b.OrderResp{first, second} {
		got, err := h.RefundOrder(ctx, &b.RefundOrderReq{OrderNo: o.OrderNo, PatientId: "P"})
		if err != nil || got.Status != refunded {
			t.Fatal(got, err)
		}
	}
	invalid(first.PickupCode, 40401)
}

func TestPharmacyDeskOnlyShowsPaidOrdersAndRequiresMatchingCredentials(t *testing.T) {
	h, m := setup(t, 5000)
	ctx := t.Context()
	visit, err := h.CreateAndSettleOrder(ctx, visitRx())
	if err != nil || visit.Status != paid {
		t.Fatal(visit, err)
	}
	for _, status := range []string{unpaid, failed, refunded, refunding, dispensePending, paying, picked, cancelled, paid} {
		insertOrderForHistory(t, h, "ORD_"+status, "P2", status, 42)
	}
	for i, want := range []string{"ORD_PAID", visit.OrderNo} {
		q, err := h.ListPickupQueue(ctx, &b.ListPickupQueueReq{Limit: 1, Offset: int32(i)})
		if err != nil || q.Base.Code != 0 || q.Total != 2 || len(q.Items) != 1 || q.Items[0].OrderNo != want {
			t.Fatal(q, err)
		}
		if i == 1 && (q.Items[0].Source != outpatient || q.Items[0].Items[0].DrugName != "药品甲" || q.Items[0].PaidAtMs != visit.PaidAtMs) {
			t.Fatal(q)
		}
	}
	no := "ORD_WRONG"
	call := &b.RedeemPickupReq{OrderNo: &no, PickupCode: visit.PickupCode, Confirm: true}
	if got, _ := h.RedeemPickup(ctx, call); got.Base.Code != 40401 || m.pickups != 0 {
		t.Fatal(got)
	}
	call.OrderNo = &visit.OrderNo
	if got, _ := h.RedeemPickup(ctx, call); got.Base.Code != 0 || got.Status != picked || m.pickups != 1 {
		t.Fatal(got)
	}
	if got, _ := h.RedeemPickup(ctx, call); got.Base.Code != 40901 || m.pickups != 1 {
		t.Fatal(got)
	}
	if got, _ := h.RedeemPickup(ctx, &b.RedeemPickupReq{PickupCode: visit.PickupCode, Confirm: true}); got.Base.Code != 0 || got.Status != picked || m.pickups != 1 {
		t.Fatal(got)
	}
	if q, err := h.ListPickupQueue(ctx, &b.ListPickupQueueReq{}); err != nil || q.Total != 1 || len(q.Items) != 1 || q.Items[0].OrderNo != "ORD_PAID" {
		t.Fatal(q, err)
	}
}
