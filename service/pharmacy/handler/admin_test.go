package handler

import (
	"context"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/jmoiron/sqlx"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy"
	"github.com/neu-software-practice/unmanned-hospital/service/pharmacy/biz"
	"github.com/neu-software-practice/unmanned-hospital/service/pharmacy/cache"
)

func TestAdminDrugInventoryReadsMySQLPage(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	h := &Handler{Inventory: biz.NewDrugInventoryReader(sqlx.NewDb(db, "mysql"))}
	columns := []string{"drug_id", "name", "spec", "unit_price_cents", "stock", "status", "data_version", "updated_at_ms"}
	mock.ExpectQuery(`SELECT drug_id,name,spec,unit_price_cents,stock,status,data_version,.*ORDER BY drug_id ASC LIMIT \? OFFSET \?`).
		WithArgs(2, 3).WillReturnRows(sqlmock.NewRows(columns).
		AddRow(int64(7), "阿莫西林胶囊", "0.25g*24粒/盒", int64(1280), 15, 0, int64(9), int64(1766500000000)))
	resp, err := h.ListDrugs(t.Context(), &pharmacy.ListDrugsReq{Limit: 2, Offset: 3})
	if err != nil || resp.Base.Code != 0 || len(resp.Drugs) != 1 {
		t.Fatalf("list failed: %+v err=%v", resp, err)
	}
	got := resp.Drugs[0]
	if got.DrugId != 7 || got.Name != "阿莫西林胶囊" || got.Spec != "0.25g*24粒/盒" || got.UnitPriceCents != 1280 ||
		got.Stock != 15 || got.Status != 0 || got.DataVersion != 9 || got.UpdatedAtMs != 1766500000000 {
		t.Fatalf("inventory row mismatch: %+v", got)
	}

	mock.ExpectQuery(`FROM drugs ORDER BY drug_id ASC LIMIT \? OFFSET \?`).WithArgs(20, 0).
		WillReturnRows(sqlmock.NewRows(columns))
	if resp, err = h.ListDrugs(t.Context(), &pharmacy.ListDrugsReq{}); err != nil || resp.Base.Code != 0 || resp.Drugs == nil || len(resp.Drugs) != 0 {
		t.Fatalf("default page failed: %+v err=%v", resp, err)
	}
	mock.ExpectQuery(`FROM drugs ORDER BY drug_id ASC LIMIT \? OFFSET \?`).WithArgs(100, 5).
		WillReturnRows(sqlmock.NewRows(columns))
	if resp, err = h.ListDrugs(t.Context(), &pharmacy.ListDrugsReq{Limit: 1000, Offset: 5}); err != nil || resp.Base.Code != 0 || len(resp.Drugs) != 0 {
		t.Fatalf("capped page failed: %+v err=%v", resp, err)
	}
	if err = mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAdminDrugInventoryValidationAndFailure(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	h := &Handler{Inventory: biz.NewDrugInventoryReader(sqlx.NewDb(db, "mysql"))}
	for _, req := range []*pharmacy.ListDrugsReq{nil, {Limit: -1}, {Offset: -1}, {Limit: -1, Offset: -1}} {
		resp, err := h.ListDrugs(t.Context(), req)
		if err != nil || resp.Base.Code != 40001 || resp.Drugs == nil || len(resp.Drugs) != 0 {
			t.Fatalf("invalid request %+v accepted: %+v err=%v", req, resp, err)
		}
	}
	failure := errors.New("mysql unavailable")
	mock.ExpectQuery(`FROM drugs ORDER BY drug_id ASC`).WithArgs(20, 0).WillReturnError(failure)
	if resp, err := h.ListDrugs(t.Context(), &pharmacy.ListDrugsReq{}); !errors.Is(err, failure) || resp != nil {
		t.Fatalf("database failure was not returned to the RPC layer: %+v err=%v", resp, err)
	}
	if err = mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

type adminStubSyncer struct {
	recorded, synced []cache.DrugSnapshot
}

func (s *adminStubSyncer) RecordOutboxInTx(_ context.Context, _ *sqlx.Tx, d cache.DrugSnapshot) error {
	s.recorded = append(s.recorded, d)
	return nil
}

func (s *adminStubSyncer) SyncAfterCommit(_ context.Context, d cache.DrugSnapshot) {
	s.synced = append(s.synced, d)
}

func TestAdminDrugCreateAndUpdateDelegation(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	syncer := &adminStubSyncer{}
	h := &Handler{Writer: biz.NewDrugWriter(sqlx.NewDb(db, "mysql"), syncer)}
	cols := []string{"drug_id", "name", "spec", "unit_price_cents", "stock", "status", "data_version"}

	// Validation errors delegate cleanly through Writer.
	if resp, err := h.CreateDrug(t.Context(), &pharmacy.CreateDrugReq{}); err != nil || resp.Base.Code != 40001 {
		t.Fatalf("invalid create not rejected: resp=%+v err=%v", resp, err)
	}
	if resp, err := h.UpdateDrug(t.Context(), &pharmacy.UpdateDrugReq{DrugId: 7}); err != nil || resp.Base.Code != 40001 {
		t.Fatalf("empty patch not rejected: resp=%+v err=%v", resp, err)
	}

	// CreateDrug happy path.
	mock.ExpectBegin()
	mock.ExpectExec(`INSERT INTO drugs`).
		WithArgs(int64(12), "阿莫西林胶囊", "0.25g*24粒/盒", int64(1280), int32(25), int32(1)).
		WillReturnResult(sqlmock.NewResult(12, 1))
	mock.ExpectQuery(`SELECT COALESCE\(FLOOR\(UNIX_TIMESTAMP\(updated_at\) \* 1000\), 0\) FROM drugs WHERE drug_id=\?`).
		WithArgs(int64(12)).
		WillReturnRows(sqlmock.NewRows([]string{"ms"}).AddRow(int64(1766500001000)))
	mock.ExpectQuery(`SELECT drug_id,name,spec,unit_price_cents,stock,status,data_version FROM drugs WHERE drug_id=\?`).
		WithArgs(int64(12)).
		WillReturnRows(sqlmock.NewRows(cols).AddRow(int64(12), "阿莫西林胶囊", "0.25g*24粒/盒", int64(1280), int32(25), int32(1), int64(1)))
	mock.ExpectCommit()

	createResp, err := h.CreateDrug(t.Context(), &pharmacy.CreateDrugReq{
		DrugId: 12, Name: "阿莫西林胶囊", Spec: "0.25g*24粒/盒", UnitPriceCents: 1280, Stock: 25, Status: 1,
	})
	if err != nil || createResp.Base.Code != 0 || createResp.Drug == nil ||
		createResp.Drug.DrugId != 12 || createResp.Drug.DataVersion != 1 || createResp.Drug.UpdatedAtMs != 1766500001000 {
		t.Fatalf("CreateDrug delegation failed: resp=%+v err=%v", createResp, err)
	}

	// UpdateDrug happy path.
	newName := "阿莫西林颗粒"
	ver := int64(1)
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT drug_id,name,spec,unit_price_cents,stock,status,data_version FROM drugs WHERE drug_id=\? FOR UPDATE`).
		WithArgs(int64(12)).
		WillReturnRows(sqlmock.NewRows(cols).AddRow(int64(12), "阿莫西林胶囊", "0.25g*24粒/盒", int64(1280), int32(25), int32(1), int64(1)))
	mock.ExpectExec(`UPDATE drugs SET name=\?,spec=\?,unit_price_cents=\?,stock=\?,status=\?,data_version=data_version\+1 WHERE drug_id=\? AND data_version=\?`).
		WithArgs(newName, "0.25g*24粒/盒", int64(1280), int32(25), int32(1), int64(12), int64(1)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`SELECT COALESCE\(FLOOR\(UNIX_TIMESTAMP\(updated_at\) \* 1000\), 0\) FROM drugs WHERE drug_id=\?`).
		WithArgs(int64(12)).
		WillReturnRows(sqlmock.NewRows([]string{"ms"}).AddRow(int64(1766500002000)))
	mock.ExpectQuery(`SELECT drug_id,name,spec,unit_price_cents,stock,status,data_version FROM drugs WHERE drug_id=\?`).
		WithArgs(int64(12)).
		WillReturnRows(sqlmock.NewRows(cols).AddRow(int64(12), newName, "0.25g*24粒/盒", int64(1280), int32(25), int32(1), int64(2)))
	mock.ExpectCommit()

	updateResp, err := h.UpdateDrug(t.Context(), &pharmacy.UpdateDrugReq{
		DrugId: 12, Name: &newName, DataVersion: &ver,
	})
	if err != nil || updateResp.Base.Code != 0 || updateResp.Drug == nil ||
		updateResp.Drug.DrugId != 12 || updateResp.Drug.Name != newName || updateResp.Drug.DataVersion != 2 || updateResp.Drug.UpdatedAtMs != 1766500002000 {
		t.Fatalf("UpdateDrug delegation failed: resp=%+v err=%v", updateResp, err)
	}
	if len(syncer.recorded) != 2 || len(syncer.synced) != 2 || syncer.synced[1].Name != newName {
		t.Fatalf("syncer mismatch: recorded=%+v synced=%+v", syncer.recorded, syncer.synced)
	}

	// Business error (40401) and DB error propagation.
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT drug_id,name,spec,unit_price_cents,stock,status,data_version FROM drugs WHERE drug_id=\? FOR UPDATE`).
		WithArgs(int64(999)).
		WillReturnRows(sqlmock.NewRows(cols))
	mock.ExpectRollback()
	if resp, err := h.UpdateDrug(t.Context(), &pharmacy.UpdateDrugReq{DrugId: 999, Name: &newName}); err != nil || resp.Base.Code != 40401 {
		t.Fatalf("missing drug expected 40401: resp=%+v err=%v", resp, err)
	}

	dbErr := errors.New("mysql down")
	mock.ExpectBegin().WillReturnError(dbErr)
	if resp, err := h.CreateDrug(t.Context(), &pharmacy.CreateDrugReq{
		DrugId: 13, Name: "布洛芬片", Spec: "0.2g*20片", UnitPriceCents: 800, Stock: 10, Status: 1,
	}); !errors.Is(err, dbErr) || resp != nil {
		t.Fatalf("DB failure was not returned to RPC layer: resp=%+v err=%v", resp, err)
	}

	if err = mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestHandlerPickupQueueAndRedeemDelegation(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	h := &Handler{Writer: biz.NewDrugWriter(sqlx.NewDb(db, "mysql"), &adminStubSyncer{})}

	// Validation errors delegate through Writer.
	if resp, err := h.RedeemPickup(t.Context(), &pharmacy.RedeemPickupReq{PickupCode: "BAD"}); err != nil || resp.Base.Code != 40001 {
		t.Fatalf("invalid RedeemPickup not rejected: resp=%+v err=%v", resp, err)
	}
	if resp, err := h.ListPickupQueue(t.Context(), &pharmacy.ListPickupQueueReq{Limit: -1}); err != nil || resp.Base.Code != 40001 {
		t.Fatalf("invalid ListPickupQueue not rejected: resp=%+v err=%v", resp, err)
	}

	// RedeemPickup preview happy path.
	mock.ExpectQuery(`SELECT order_no,pickup_code,status,source,paid_at_ms,items_json,item_details_json FROM dispense_orders WHERE pickup_code=\?`).
		WithArgs("PICK-ABC123").
		WillReturnRows(sqlmock.NewRows([]string{"order_no", "pickup_code", "status", "source", "paid_at_ms", "items_json", "item_details_json"}).
			AddRow("ORD-1", "PICK-ABC123", "READY", "ONLINE", int64(1766500001000), `[{"drug_id":1,"boxes":2}]`, `[{"drug_id":1,"drug_name":"阿莫西林胶囊","spec":"0.25g*24粒/盒","boxes":2,"unit_price_cents":1280}]`))
	redeemResp, err := h.RedeemPickup(t.Context(), &pharmacy.RedeemPickupReq{PickupCode: "PICK-ABC123", Confirm: false})
	if err != nil || redeemResp.Base.Code != 0 || redeemResp.Status != "READY" || redeemResp.OrderNo != "ORD-1" || redeemResp.NewlyPicked_ || len(redeemResp.Items) != 1 {
		t.Fatalf("RedeemPickup delegation failed: resp=%+v err=%v", redeemResp, err)
	}

	// ListPickupQueue happy path.
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT COUNT\(\*\) FROM dispense_orders WHERE status='READY'`).
		WillReturnRows(sqlmock.NewRows([]string{"cnt"}).AddRow(int64(1)))
	mock.ExpectQuery(`SELECT order_no,source,paid_at_ms,items_json,item_details_json`).
		WithArgs(int32(20), int32(0)).
		WillReturnRows(sqlmock.NewRows([]string{"order_no", "source", "paid_at_ms", "items_json", "item_details_json"}).
			AddRow("ORD-1", "OUTPATIENT", int64(1766500001000), `[{"drug_id":1,"boxes":2}]`, `[{"drug_id":1,"drug_name":"阿莫西林胶囊","spec":"0.25g*24粒/盒","boxes":2,"unit_price_cents":1280}]`))
	mock.ExpectCommit()
	queueResp, err := h.ListPickupQueue(t.Context(), &pharmacy.ListPickupQueueReq{})
	if err != nil || queueResp.Base.Code != 0 || queueResp.Total != 1 || len(queueResp.Items) != 1 || queueResp.Items[0].OrderNo != "ORD-1" {
		t.Fatalf("ListPickupQueue delegation failed: resp=%+v err=%v", queueResp, err)
	}

	if err = mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
