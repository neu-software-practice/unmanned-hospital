package handler

import (
	"math"
	"strings"
	"testing"

	b "github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

func visitRx() *b.CreateAndSettleOrderReq {
	r := rx()
	r.PrescriptionId = "RX_1"
	r.SessionId = "ENC_1"
	r.ItemDetails = []*b.OrderItem{{
		DrugId: 1, DrugName: "药品甲", Spec: "规格甲", UnitPriceCents: 3500, Boxes: 1,
		Dosage: "用量", Frequency: "频次", Duration: "疗程",
	}}
	return r
}

func TestListOrdersPagingOwnershipAndSnapshots(t *testing.T) {
	h, _ := setup(t, 500)
	ctx := t.Context()
	req := visitRx()
	o, _ := h.CreateAndSettleOrder(ctx, req)
	if o.Base.Code != 0 || o.Status != unpaid || o.Source != outpatient || o.CreatedAtMs == 0 {
		t.Fatalf("incorrect outpatient response: %+v", o)
	}
	// Simulate a pre-upgrade online order whose JSON only contains dispense lines.
	older := create(t, h)
	if _, err := h.db.ExecContext(ctx, `UPDATE pay_orders SET created_at_ms=1,items_json='[{"drug_id":1,"boxes":2}]' WHERE order_no=?`, older.OrderNo); err != nil {
		t.Fatal(err)
	}
	other := rx()
	other.PatientId, other.SessionId, other.PrescriptionId = "P2", "SES_2", "RX_2"
	if got, _ := h.CreateAndSettleOrder(ctx, other); got.Base.Code != 0 {
		t.Fatal(got)
	}
	for index, want := range []*b.OrderResp{o, older} {
		page, err := h.ListOrders(ctx, &b.ListOrdersReq{PatientId: "P", Limit: 1, Offset: int32(index)})
		if err != nil || page.Base.Code != 0 || page.Total != 2 || len(page.Orders) != 1 || page.Orders[0].OrderNo != want.OrderNo {
			t.Fatal(page, err)
		}
		got := page.Orders[0]
		if got.Source != want.Source || got.CurrentBalanceCents != 500 || len(got.Items) != 1 {
			t.Fatal(got)
		}
		if index == 0 && *got.Items[0] != *req.ItemDetails[0] {
			t.Fatal(got.Items)
		}
		if index == 1 && *got.Items[0] != (b.OrderItem{DrugId: 1, Boxes: 2}) {
			t.Fatal(got.Items)
		}
	}
	req.ItemDetails[0].DrugName = "改变后"
	detail, _ := h.GetOrder(ctx, &b.GetOrderReq{PatientId: "P", OrderNo: o.OrderNo})
	if detail.CreatedAtMs != o.CreatedAtMs || detail.Items[0].DrugName != "药品甲" {
		t.Fatal(detail)
	}
	first, _ := h.ListOrders(ctx, &b.ListOrdersReq{PatientId: "P", SessionId: "ENC_1"})
	if first.Total != 1 || first.Orders[0].OrderNo != o.OrderNo {
		t.Fatal(first)
	}
	for _, q := range []*b.ListOrdersReq{{PatientId: "P2", SessionId: "ENC_1"}, {PatientId: "P", Offset: 2}, {PatientId: "absent"}} {
		page, _ := h.ListOrders(ctx, q)
		if page.Base.Code != 0 || page.Orders == nil || len(page.Orders) != 0 {
			t.Fatal(page)
		}
	}
	for _, q := range []*b.ListOrdersReq{nil, {}, {PatientId: "P", PrescriptionId: strings.Repeat("e", 65)}, {PatientId: "P", Offset: -1}, {PatientId: "P", SessionId: strings.Repeat("e", 65)}} {
		page, _ := h.ListOrders(ctx, q)
		if page.Base.Code != 40001 {
			t.Fatal(page)
		}
	}
}

func TestOutpatientReplayNeverPublishesOnlineEvents(t *testing.T) {
	for _, operation := range []string{"refund", "pickup", "stock"} {
		t.Run(operation, func(t *testing.T) {
			ctx := t.Context()
			h, m := setup(t, 5000)
			if operation == "stock" {
				m.dispErr = errno.ErrInsufficientStock
			}
			if operation == "pickup" {
				h.UpdateAccountSettings(ctx, &b.UpdateAccountSettingsReq{PatientId: "P"})
			}
			o, _ := h.CreateAndSettleOrder(ctx, visitRx())
			if o.OrderNo == "" {
				t.Fatal(o)
			}
			status, code, balance := refunded, int32(0), int64(5000)
			switch operation {
			case "refund":
				if o.Status != paid {
					t.Fatal(o)
				}
				got, _ := h.RefundOrder(ctx, &b.RefundOrderReq{PatientId: "P", OrderNo: o.OrderNo})
				if got.Base.Code != 0 || got.Status != refunded {
					t.Fatal(got)
				}
			case "pickup":
				if o.Status != unpaid {
					t.Fatal(o)
				}
				p := pay(t, h, o, true)
				got, _ := h.PickupOrder(ctx, &b.PickupOrderReq{PatientId: "P", OrderNo: o.OrderNo, PickupCode: p.PickupCode})
				if got.Base.Code != 0 || got.Status != picked {
					t.Fatal(got)
				}
				status, balance = picked, 1500
			case "stock":
				if o.Status != refunded || o.Base.Code != 40902 {
					t.Fatal(o)
				}
				code = 40902
			}
			ledgers := len(account(t, h).RecentLedgers)
			for range 2 {
				replayed, _ := h.CreateAndSettleOrder(ctx, visitRx())
				if replayed.OrderNo != o.OrderNo || replayed.Status != status || replayed.Base.Code != code || replayed.CurrentBalanceCents != balance {
					t.Fatal(replayed)
				}
			}
			if m.calls != 1 || len(m.charges) != 0 || len(m.events) != 0 || len(account(t, h).RecentLedgers) != ledgers {
				t.Fatal("replayed payment or online event", m)
			}
			changed := visitRx()
			changed.PrescriptionId = "RX_REPLACEMENT"
			if got, _ := h.CreateAndSettleOrder(ctx, changed); operation == "pickup" {
				if got.Base.Code != 40001 {
					t.Fatal(got)
				}
			} else if got.OrderNo == "" || got.OrderNo == o.OrderNo || got.PrescriptionId != changed.PrescriptionId {
				t.Fatalf("refunded prescription should be replaceable: %v", got)
			}
			changed = visitRx()
			changed.ItemDetails[0].Dosage = "other"
			if got, _ := h.CreateAndSettleOrder(ctx, changed); got.Base.Code != 40001 {
				t.Fatal(got)
			}
		})
	}
}

func TestSnapshotMismatchBeforePayment(t *testing.T) {
	h, m := setup(t, 5000)
	for _, edit := range []func(*b.CreateAndSettleOrderReq){
		func(r *b.CreateAndSettleOrderReq) { r.ItemDetails = nil },
		func(r *b.CreateAndSettleOrderReq) { r.ItemDetails[0] = nil },
		func(r *b.CreateAndSettleOrderReq) { r.ItemDetails[0].DrugId++ },
		func(r *b.CreateAndSettleOrderReq) { r.ItemDetails[0].Boxes++ },
		func(r *b.CreateAndSettleOrderReq) { r.ItemDetails[0].Frequency = "   " },
		func(r *b.CreateAndSettleOrderReq) { r.ItemDetails[0].Duration = strings.Repeat("天", 101) },
		func(r *b.CreateAndSettleOrderReq) {
			r.Items[0].Boxes, r.ItemDetails[0].Boxes = 1000, 1000
			r.TotalAmountCents *= 1000
		},
		func(r *b.CreateAndSettleOrderReq) { r.ItemDetails[0].UnitPriceCents-- },
		func(r *b.CreateAndSettleOrderReq) {
			r.Items[0].Boxes = 2
			r.ItemDetails[0].Boxes = 2
			r.ItemDetails[0].UnitPriceCents = math.MaxInt64
		},
	} {
		req := visitRx()
		edit(req)
		got, _ := h.CreateAndSettleOrder(t.Context(), req)
		if got.Base.Code != 40001 {
			t.Fatal(got)
		}
	}
	if m.calls != 0 || account(t, h).BalanceCents != 5000 {
		t.Fatal("invalid request debited")
	}
}
