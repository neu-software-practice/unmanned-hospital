//go:build integration

package dal_test

import (
	"context"
	"fmt"
	"math/rand/v2"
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
	db, err := sqlx.ConnectContext(ctx, "mysql", config.Load("pharmacy").MySQLDSN)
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
