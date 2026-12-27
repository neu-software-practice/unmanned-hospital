package handler

import (
	"encoding/json"
	"testing"

	b "github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy"
	"github.com/neu-software-practice/unmanned-hospital/pkg/contract"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

func TestMarkOrderPickedUpTransitionsAndPublishesOnce(t *testing.T) {
	h, m := setup(t, 5000)
	ctx := t.Context()

	// Online paid medication order: first sync transitions PAID -> PICKED_UP and emits 1 Kafka event.
	o := create(t, h)
	if o.Status != paid || len(m.events) != 0 {
		t.Fatalf("expected auto-paid online order with 0 prior events: %+v events=%d", o, len(m.events))
	}

	first, err := h.MarkOrderPickedUp(ctx, &b.MarkOrderPickedUpReq{OrderNo: o.OrderNo})
	if err != nil || first.Base.Code != 0 || first.Status != picked || first.CurrentBalanceCents != 1500 {
		t.Fatalf("first MarkOrderPickedUp failed: %+v err=%v", first, err)
	}
	if len(m.events) != 1 || m.events[0].EventType != contract.EventOrderStatusChanged {
		t.Fatalf("expected 1 order status event, got %+v", m.events)
	}
	var payload contract.OrderStatusChangedPayload
	if err := json.Unmarshal(m.events[0].Payload, &payload); err != nil {
		t.Fatal(err)
	}
	if payload.OrderNo != o.OrderNo || payload.PrescriptionID != o.PrescriptionId || payload.OrderStatus != picked || payload.PickupCode != o.PickupCode {
		t.Fatalf("unexpected event payload: %+v", payload)
	}

	// Idempotent repeat: stays PICKED_UP with OK and does NOT emit a duplicate event.
	second, err := h.MarkOrderPickedUp(ctx, &b.MarkOrderPickedUpReq{OrderNo: o.OrderNo})
	if err != nil || second.Base.Code != 0 || second.Status != picked || second.CurrentBalanceCents != 1500 {
		t.Fatalf("idempotent MarkOrderPickedUp failed: %+v err=%v", second, err)
	}
	if len(m.events) != 1 {
		t.Fatalf("idempotent repeat emitted duplicate event: %d", len(m.events))
	}

	// Subsequent refund must be rejected.
	if ref, err := h.RefundOrder(ctx, &b.RefundOrderReq{OrderNo: o.OrderNo, PatientId: "P"}); err != nil || ref.Base.Code != errno.ErrInvalidParam.Code {
		t.Fatalf("refund after pickup sync should fail: %+v err=%v", ref, err)
	}

	// Outpatient paid medication order: transitions PAID -> PICKED_UP without emitting online Kafka events.
	visit, err := h.CreateAndSettleOrder(ctx, visitRx())
	if err != nil || visit.Status != unpaid {
		t.Fatalf("expected unpaid outpatient order: %+v err=%v", visit, err)
	}
	visitPaid := pay(t, h, visit, false)
	if visitPaid.Status != paid {
		t.Fatalf("expected paid outpatient order: %+v", visitPaid)
	}
	syncedVisit, err := h.MarkOrderPickedUp(ctx, &b.MarkOrderPickedUpReq{OrderNo: visitPaid.OrderNo})
	if err != nil || syncedVisit.Base.Code != 0 || syncedVisit.Status != picked {
		t.Fatalf("outpatient MarkOrderPickedUp failed: %+v err=%v", syncedVisit, err)
	}
	if len(m.events) != 1 {
		t.Fatalf("outpatient pickup sync must not publish online event: %d", len(m.events))
	}
}

func TestMarkOrderPickedUpRejectsInvalidStatesAndTypes(t *testing.T) {
	h, m := setup(t, 10000)
	ctx := t.Context()

	for _, req := range []*b.MarkOrderPickedUpReq{nil, {}, {OrderNo: " "}, {OrderNo: " ORD_1"}} {
		got, err := h.MarkOrderPickedUp(ctx, req)
		if err != nil || got.Base.Code != errno.ErrInvalidParam.Code {
			t.Fatalf("invalid req %+v accepted: %+v err=%v", req, got, err)
		}
	}

	missing, err := h.MarkOrderPickedUp(ctx, &b.MarkOrderPickedUpReq{OrderNo: "ORD_DOES_NOT_EXIST"})
	if err != nil || missing.Base.Code != errno.ErrNotFound.Code {
		t.Fatalf("missing order expected 40401, got %+v err=%v", missing, err)
	}

	for i, status := range []string{unpaid, failed, paying, dispensePending, refunding, refunded, cancelled} {
		orderNo := "ORD_STATUS_" + status
		insertOrderForHistory(t, h, orderNo, "P", status, int64(i+1))
		got, err := h.MarkOrderPickedUp(ctx, &b.MarkOrderPickedUpReq{OrderNo: orderNo})
		if err != nil || got.Base.Code != errno.ErrInvalidParam.Code {
			t.Fatalf("status %s expected 40001, got %+v err=%v", status, got, err)
		}
		detail, err := h.GetOrder(ctx, &b.GetOrderReq{OrderNo: orderNo, PatientId: "P"})
		if err != nil || detail.Status != status {
			t.Fatalf("rejected sync mutated status %s -> %+v err=%v", status, detail, err)
		}
	}

	// Paid examination order must be rejected by MarkOrderPickedUp.
	exam, err := h.CreateAndSettleOrder(ctx, examReq("EXAM_SYNC"))
	if err != nil || exam.Status != paid {
		t.Fatalf("expected paid exam order: %+v err=%v", exam, err)
	}
	gotExam, err := h.MarkOrderPickedUp(ctx, &b.MarkOrderPickedUpReq{OrderNo: exam.OrderNo})
	if err != nil || gotExam.Base.Code != errno.ErrInvalidParam.Code {
		t.Fatalf("exam order MarkOrderPickedUp expected 40001, got %+v err=%v", gotExam, err)
	}
	if detail, err := h.GetOrder(ctx, &b.GetOrderReq{OrderNo: exam.OrderNo, PatientId: "P"}); err != nil || detail.Status != paid {
		t.Fatalf("exam order status mutated: %+v err=%v", detail, err)
	}
	if len(m.events) != 0 {
		t.Fatalf("rejected MarkOrderPickedUp must not emit events: %+v", m.events)
	}
}

func TestDispensePopulatesSnapshotMetadata(t *testing.T) {
	t.Run("outpatient auto-deduct with full snapshot", func(t *testing.T) {
		h, m := setup(t, 5000)
		req := visitRx()
		o, err := h.CreateAndSettleOrder(t.Context(), req)
		if err != nil || o.Base.Code != 0 || o.Status != paid {
			t.Fatalf("create outpatient order failed: %+v err=%v", o, err)
		}
		if len(m.dispenseReqs) != 1 {
			t.Fatalf("expected 1 dispense request, got %d", len(m.dispenseReqs))
		}
		d := m.dispenseReqs[0]
		if d.OrderNo != o.OrderNo || d.PrescriptionId != o.PrescriptionId {
			t.Fatalf("dispense identity mismatch: %+v", d)
		}
		if d.Source == nil || *d.Source != outpatient {
			t.Fatalf("expected source=%s, got %v", outpatient, d.Source)
		}
		if d.PaidAtMs == nil || *d.PaidAtMs != o.PaidAtMs || *d.PaidAtMs <= 0 {
			t.Fatalf("expected paid_at_ms=%d, got %v", o.PaidAtMs, d.PaidAtMs)
		}
		wantDetail := pharmacy.DispenseOrderItem{
			DrugId:         req.ItemDetails[0].DrugId,
			DrugName:       req.ItemDetails[0].DrugName,
			Spec:           req.ItemDetails[0].Spec,
			Boxes:          req.ItemDetails[0].Boxes,
			UnitPriceCents: req.ItemDetails[0].UnitPriceCents,
			Dosage:         req.ItemDetails[0].Dosage,
			Frequency:      req.ItemDetails[0].Frequency,
			Duration:       req.ItemDetails[0].Duration,
		}
		if len(d.ItemDetails) != 1 || *d.ItemDetails[0] != wantDetail {
			t.Fatalf("dispense item_details mismatch: got=%+v want=%+v", d.ItemDetails, wantDetail)
		}
	})

	t.Run("online PayOrder with full snapshot", func(t *testing.T) {
		h, m := setup(t, 0)
		req := rx()
		req.ItemDetails = []*b.OrderItem{{
			DrugId: 1, DrugName: "阿莫西林胶囊", Spec: "0.25g*24粒/盒",
			Boxes: 1, UnitPriceCents: 3500, Dosage: "每次2粒", Frequency: "每日3次", Duration: "7天",
		}}
		o, err := h.CreateAndSettleOrder(t.Context(), req)
		if err != nil || o.Status != unpaid {
			t.Fatalf("expected unpaid online order: %+v err=%v", o, err)
		}
		p := pay(t, h, o, false)
		if p.Status != paid || len(m.dispenseReqs) != 1 {
			t.Fatalf("pay online order failed: %+v calls=%d", p, len(m.dispenseReqs))
		}
		d := m.dispenseReqs[0]
		if d.Source == nil || *d.Source != online {
			t.Fatalf("expected source=%s, got %v", online, d.Source)
		}
		if d.PaidAtMs == nil || *d.PaidAtMs != p.PaidAtMs || *d.PaidAtMs <= 0 {
			t.Fatalf("expected paid_at_ms=%d, got %v", p.PaidAtMs, d.PaidAtMs)
		}
		if len(d.ItemDetails) != 1 || d.ItemDetails[0].DrugName != "阿莫西林胶囊" || d.ItemDetails[0].Spec != "0.25g*24粒/盒" {
			t.Fatalf("online dispense item_details mismatch: %+v", d.ItemDetails)
		}
	})

	t.Run("legacy online order without snapshot omits item_details for pharmacy backfill", func(t *testing.T) {
		h, m := setup(t, 5000)
		o := create(t, h)
		if o.Status != paid || len(m.dispenseReqs) != 1 {
			t.Fatalf("expected paid legacy order: %+v calls=%d", o, len(m.dispenseReqs))
		}
		d := m.dispenseReqs[0]
		if d.Source == nil || *d.Source != online || d.PaidAtMs == nil || *d.PaidAtMs <= 0 {
			t.Fatalf("legacy dispense metadata wrong: %+v", d)
		}
		if d.ItemDetails != nil {
			t.Fatalf("expected nil item_details for legacy order without snapshot, got %+v", d.ItemDetails)
		}
	})
}
