package handler

import (
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/jmoiron/sqlx"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy"
	"github.com/neu-software-practice/unmanned-hospital/service/pharmacy/biz"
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
