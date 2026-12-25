//go:build integration

package biz_test

import (
	"context"
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/jmoiron/sqlx"

	p "github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
	"github.com/neu-software-practice/unmanned-hospital/pkg/idgen"
	"github.com/neu-software-practice/unmanned-hospital/service/pharmacy/biz"
	"github.com/neu-software-practice/unmanned-hospital/service/pharmacy/cache"
)

type countingSyncer struct {
	recorded, synced atomic.Int64
}

func (s *countingSyncer) RecordOutboxInTx(context.Context, *sqlx.Tx, cache.DrugSnapshot) error {
	s.recorded.Add(1)
	return nil
}
func (s *countingSyncer) SyncAfterCommit(context.Context, cache.DrugSnapshot) { s.synced.Add(1) }

func concurrent(n int, f func(int)) {
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range n {
		wg.Go(func() { <-start; f(i) })
	}
	close(start)
	wg.Wait()
}

// Run with -tags=integration and MYSQL_DSN pointing at a migrated MySQL test DB.
func TestMySQLConcurrency(t *testing.T) {
	ctx := t.Context()
	db, err := sqlx.ConnectContext(ctx, "mysql", config.MySQLDSN("pharmacy"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(32)
	prefix := idgen.NewOrderNo() + "-"
	a := -rand.Int64N(1<<60) - 3
	b := a + 1
	for _, id := range []int64{a, b} {
		if _, err := db.ExecContext(ctx, "INSERT INTO drugs(drug_id,name,spec,unit_price_cents,stock) VALUES(?,?,'test',100,5)", id, fmt.Sprint(prefix, id)); err != nil {
			t.Fatal(err)
		}
		defer db.Exec("DELETE FROM drugs WHERE drug_id=?", id)
	}
	defer db.Exec("DELETE FROM dispense_orders WHERE LEFT(order_no,?)=?", len(prefix), prefix)
	s := &countingSyncer{}
	w := biz.NewDrugWriter(db, s)
	order := func(i int, ids ...int64) *p.DispenseDrugsReq {
		no := fmt.Sprint(prefix, i)
		req := &p.DispenseDrugsReq{OrderNo: no, PrescriptionId: no}
		for _, id := range ids {
			req.Items = append(req.Items, &p.DispenseItem{DrugId: id, Boxes: 1})
		}
		return req
	}
	check := func(id int64, stock, version int) {
		t.Helper()
		var got, v int
		err := db.QueryRowContext(ctx, "SELECT stock,data_version FROM drugs WHERE drug_id=?", id).Scan(&got, &v)
		if err != nil || got != stock || v != version {
			t.Fatalf("drug %d got stock/version %d/%d want %d/%d: %v", id, got, v, stock, version, err)
		}
	}
	var success, shortage atomic.Int32
	concurrent(100, func(i int) {
		r, err := w.DispenseDrugs(ctx, order(i, a))
		if err != nil {
			t.Error(err)
			return
		}
		switch r.Base.Code {
		case 0:
			success.Add(1)
		case 40902:
			shortage.Add(1)
		default:
			t.Error(r)
		}
	})
	if success.Load() != 5 || shortage.Load() != 95 {
		t.Fatalf("success %d shortage %d", success.Load(), shortage.Load())
	}
	check(a, 0, 6)

	req := order(100, b)
	codes := make([]string, 10)
	concurrent(len(codes), func(i int) {
		r, err := w.DispenseDrugs(ctx, req)
		if err != nil || r.Base.Code != 0 {
			t.Errorf("replay %v %v", r, err)
			return
		}
		codes[i] = r.PickupCode
	})
	if codes[0] == "" || len(slices.Compact(codes)) != 1 {
		t.Fatal(codes)
	}
	check(b, 4, 2)
	for range 2 {
		r, err := w.ConfirmPickup(ctx, &p.ConfirmPickupReq{OrderNo: req.OrderNo, PickupCode: codes[0]})
		if err != nil || r.Base.Code != 0 || len(r.Items) != 1 || r.Items[0].DrugId != b {
			t.Fatalf("pickup %v %v", r, err)
		}
	}
	c, err := w.CancelDispense(ctx, &p.CancelDispenseReq{OrderNo: req.OrderNo})
	if err != nil || c.Base.Code != 40001 {
		t.Fatalf("cancel picked %v %v", c, err)
	}
	for _, id := range []int64{a, b} {
		r, err := w.UpdateDrugStock(ctx, &p.UpdateDrugStockReq{DrugId: id, Stock: 100, Status: 1})
		if err != nil || r.Base.Code != 0 {
			t.Fatalf("restock %v %v", r, err)
		}
	}
	concurrent(50, func(i int) {
		req := order(101+i, b, a)
		if i%2 == 0 {
			slices.Reverse(req.Items)
		}
		r, err := w.DispenseDrugs(ctx, req)
		if err != nil || r.Base.Code != 0 {
			t.Errorf("dispense %v %v", r, err)
			return
		}
		for range 2 {
			c, err := w.CancelDispense(ctx, &p.CancelDispenseReq{OrderNo: req.OrderNo})
			if err != nil || c.Base.Code != 0 {
				t.Errorf("cancel %v %v", c, err)
				return
			}
		}
		pickup, err := w.ConfirmPickup(ctx, &p.ConfirmPickupReq{OrderNo: req.OrderNo, PickupCode: r.PickupCode})
		if err != nil || pickup.Base.Code != 40001 {
			t.Errorf("pickup cancelled %v %v", pickup, err)
		}
	})
	check(a, 100, 107)
	check(b, 100, 103)
	if s.recorded.Load() != 208 || s.synced.Load() != 208 {
		t.Fatalf("recorded %d synced %d", s.recorded.Load(), s.synced.Load())
	}
}

func TestMySQLAdminDrugInventory(t *testing.T) {
	if os.Getenv("MYSQL_DSN") == "" {
		t.Skip("requires disposable MYSQL_DSN")
	}
	ctx := t.Context()
	db, err := sqlx.ConnectContext(ctx, "mysql", config.MySQLDSN("pharmacy"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	prefix := idgen.NewOrderNo() + "-"
	first := -rand.Int64N(1<<60) - 1000
	for i := range 3 {
		id := first + int64(i)
		if _, err := db.ExecContext(ctx, "INSERT INTO drugs(drug_id,name,spec,unit_price_cents,stock,status) VALUES(?,?,'test',100,?,?)",
			id, fmt.Sprint(prefix, id), 5+i, i%2); err != nil {
			t.Fatal(err)
		}
		defer db.Exec("DELETE FROM drugs WHERE drug_id=?", id)
	}
	reader := biz.NewDrugInventoryReader(db)
	page, err := reader.ListDrugs(ctx, &p.ListDrugsReq{Limit: 2})
	if err != nil || page.Base.Code != 0 || len(page.Drugs) != 2 || page.Drugs[0].DrugId != first || page.Drugs[1].DrugId != first+1 {
		t.Fatalf("MySQL inventory page mismatch: %+v err=%v", page, err)
	}
	if page.Drugs[0].Stock != 5 || page.Drugs[0].Status != 0 || page.Drugs[1].Stock != 6 || page.Drugs[1].Status != 1 ||
		page.Drugs[0].UnitPriceCents != 100 || page.Drugs[0].DataVersion != 1 || page.Drugs[0].UpdatedAtMs <= 0 {
		t.Fatalf("MySQL inventory fields mismatch: %+v", page.Drugs)
	}
	next, err := reader.ListDrugs(ctx, &p.ListDrugsReq{Limit: 2, Offset: 2})
	if err != nil || next.Base.Code != 0 || len(next.Drugs) == 0 || next.Drugs[0].DrugId != first+2 {
		t.Fatalf("MySQL inventory offset mismatch: %+v err=%v", next, err)
	}
}

func TestMySQLDoctorConcurrentAdjustment(t *testing.T) {
	if os.Getenv("MYSQL_DSN") == "" {
		t.Skip("requires disposable MYSQL_DSN")
	}
	ctx := t.Context()
	db, err := sqlx.ConnectContext(ctx, "mysql", config.MySQLDSN("pharmacy"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	id := -rand.Int64N(1<<60) - 1
	if _, err := db.ExecContext(ctx, "INSERT INTO drugs(drug_id,name,spec,unit_price_cents,stock) VALUES(?,?,'test',100,5)", id, fmt.Sprint("test", id)); err != nil {
		t.Fatal(err)
	}
	defer db.Exec("DELETE FROM drugs WHERE drug_id=?", id)
	syncer := &countingSyncer{}
	writer := biz.NewDrugWriter(db, syncer)
	var saved, conflict atomic.Int32
	version := int64(1)
	concurrent(8, func(i int) {
		res, err := writer.UpdateDrugStock(ctx, &p.UpdateDrugStockReq{DrugId: id, Stock: int32(i), Status: 1, DataVersion: &version})
		if err != nil {
			t.Error(err)
			return
		}
		switch res.Base.Code {
		case 0:
			saved.Add(1)
		case 40901:
			conflict.Add(1)
		default:
			t.Error(res.Base)
		}
	})
	if saved.Load() != 1 || conflict.Load() != 7 || syncer.recorded.Load() != 1 || syncer.synced.Load() != 1 {
		t.Fatalf("saved=%d conflict=%d outbox=%d synced=%d", saved.Load(), conflict.Load(), syncer.recorded.Load(), syncer.synced.Load())
	}
}

func TestMySQLPickupQueueAndRedeemConcurrency(t *testing.T) {
	if os.Getenv("MYSQL_DSN") == "" {
		t.Skip("requires disposable MYSQL_DSN")
	}
	ctx := t.Context()
	db, err := sqlx.ConnectContext(ctx, "mysql", config.MySQLDSN("pharmacy"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(32)

	prefix := idgen.NewOrderNo() + "-"
	drugID := rand.Int64N(1<<30) + 1_000_000
	if _, err := db.ExecContext(ctx, "INSERT INTO drugs(drug_id,name,spec,unit_price_cents,stock) VALUES(?,?,'test-spec',1200,50)", drugID, fmt.Sprint(prefix, drugID)); err != nil {
		t.Fatal(err)
	}
	defer db.Exec("DELETE FROM drugs WHERE drug_id=?", drugID)
	defer db.Exec("DELETE FROM dispense_orders WHERE LEFT(order_no,?)=?", len(prefix), prefix)

	w := biz.NewDrugWriter(db, &countingSyncer{})
	sourceDesk := "OUTPATIENT"
	paidDesk := int64(1766500001000)
	deskOrderNo := prefix + "desk"
	deskResp, err := w.DispenseDrugs(ctx, &p.DispenseDrugsReq{
		OrderNo:        deskOrderNo,
		PrescriptionId: deskOrderNo,
		Items:          []*p.DispenseItem{{DrugId: drugID, Boxes: 1}},
		Source:         &sourceDesk,
		PaidAtMs:       &paidDesk,
		ItemDetails: []*p.DispenseOrderItem{{
			DrugId:         drugID,
			DrugName:       "并发测试药品",
			Spec:           "test-spec",
			Boxes:          1,
			UnitPriceCents: 1200,
		}},
	})
	if err != nil || deskResp.Base.Code != 0 {
		t.Fatalf("dispense desk order: resp=%+v err=%v", deskResp, err)
	}

	kioskOrderNo := prefix + "kiosk"
	paidKiosk := int64(1766500002000)
	kioskResp, err := w.DispenseDrugs(ctx, &p.DispenseDrugsReq{
		OrderNo:        kioskOrderNo,
		PrescriptionId: kioskOrderNo,
		Items:          []*p.DispenseItem{{DrugId: drugID, Boxes: 2}},
		PaidAtMs:       &paidKiosk,
	})
	if err != nil || kioskResp.Base.Code != 0 {
		t.Fatalf("dispense kiosk order: resp=%+v err=%v", kioskResp, err)
	}

	// Verify ListPickupQueue works concurrently under RepeatableRead while RedeemPickup mutates rows.
	var deskWon, deskBusy atomic.Int32
	concurrent(16, func(i int) {
		if i%4 == 0 {
			q, err := w.ListPickupQueue(ctx, &p.ListPickupQueueReq{Limit: 20})
			if err != nil || q.Base.Code != 0 {
				t.Errorf("concurrent ListPickupQueue failed: resp=%+v err=%v", q, err)
			}
		}
		res, err := w.RedeemPickup(ctx, &p.RedeemPickupReq{
			PickupCode: deskResp.PickupCode,
			Confirm:    true,
			OrderNo:    &deskOrderNo,
		})
		if err != nil {
			t.Errorf("desk RedeemPickup err: %v", err)
			return
		}
		switch res.Base.Code {
		case 0:
			if res.Status != "PICKED_UP" || !res.NewlyPicked_ {
				t.Errorf("unexpected winning desk resp: %+v", res)
			}
			deskWon.Add(1)
		case 40901:
			deskBusy.Add(1)
		default:
			t.Errorf("unexpected desk code: %+v", res)
		}
	})
	if deskWon.Load() != 1 || deskBusy.Load() != 15 {
		t.Fatalf("desk concurrency mismatch: won=%d busy=%d", deskWon.Load(), deskBusy.Load())
	}

	// Self-service kiosk confirm (order_no=nil): all 16 succeed, exactly 1 gets NewlyPicked_=true.
	var kioskNew, kioskReplay atomic.Int32
	concurrent(16, func(i int) {
		res, err := w.RedeemPickup(ctx, &p.RedeemPickupReq{
			PickupCode: kioskResp.PickupCode,
			Confirm:    true,
		})
		if err != nil || res.Base.Code != 0 || res.Status != "PICKED_UP" || res.OrderNo != kioskOrderNo {
			t.Errorf("kiosk RedeemPickup failed: resp=%+v err=%v", res, err)
			return
		}
		if res.NewlyPicked_ {
			kioskNew.Add(1)
		} else {
			kioskReplay.Add(1)
		}
	})
	if kioskNew.Load() != 1 || kioskReplay.Load() != 15 {
		t.Fatalf("kiosk concurrency mismatch: new=%d replay=%d", kioskNew.Load(), kioskReplay.Load())
	}
}
