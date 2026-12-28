package handler

import (
	"context"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/alicebob/miniredis/v2"
	"github.com/jmoiron/sqlx"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy"
	"github.com/neu-software-practice/unmanned-hospital/service/pharmacy/biz"
	"github.com/neu-software-practice/unmanned-hospital/service/pharmacy/cache"
	"github.com/redis/go-redis/v9"
)

type mockCache struct{ offline bool }

func (m mockCache) Query(context.Context, []string) ([]cache.DrugSnapshot, error) {
	if m.offline {
		return nil, errors.New("offline")
	}
	return []cache.DrugSnapshot{{DrugID: 1, Name: "drug", Status: 0, Stock: 0}}, nil
}

func (m mockCache) Search(ctx context.Context, terms []string) ([]cache.DrugSnapshot, error) {
	return m.Query(ctx, terms)
}

func TestReadWriteAndWarmup(t *testing.T) {
	ctx := t.Context()
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mr := miniredis.RunT(t)
	r := redis.NewClient(&redis.Options{Addr: mr.Addr(), MaxRetries: -1})
	defer r.Close()
	syncer := cache.NewSyncer(sqlx.NewDb(db, "mysql"), r)
	h := &Handler{Writer: biz.NewDrugWriter(sqlx.NewDb(db, "mysql"), syncer), Syncer: syncer}

	for _, tc := range []struct {
		names   []string
		offline bool
		want    int32
	}{
		{nil, false, 40001}, {make([]string, 21), false, 40001}, {[]string{"drug"}, true, 50301}, {[]string{"drug"}, false, 0},
	} {
		h.Reader = biz.DrugReader{Cache: mockCache{tc.offline}}
		res, err := h.QueryDrugSpecs(ctx, &pharmacy.QueryDrugSpecsReq{DrugNames: tc.names})
		if err != nil || res.Base.Code != tc.want {
			t.Fatal(res, err)
		}
		if tc.want == 0 && (len(res.Drugs) != 1 || res.Drugs[0].Name != "drug") {
			t.Fatal(res)
		}
	}
	// Invalid pickup request fails validation cleanly through the concrete DrugWriter.
	if res, err := h.ConfirmPickup(ctx, &pharmacy.ConfirmPickupReq{}); err != nil || res.Base.Code != 40001 {
		t.Fatal(res, err)
	}
	// TriggerWarmup maps infrastructure errors to 50301 and succeeds with LoadedCount on healthy scan.
	mock.ExpectQuery("SELECT drug_id").WithArgs(0).WillReturnError(errors.New("db down"))
	if res, err := h.TriggerWarmup(ctx, &pharmacy.TriggerWarmupReq{}); err != nil || res.Base.Code != 50301 {
		t.Fatal(res, err)
	}
	mock.ExpectQuery("SELECT drug_id").WithArgs(0).WillReturnRows(
		sqlmock.NewRows([]string{"drug_id", "name", "spec", "unit_price_cents", "stock", "status", "data_version"}).
			AddRow(1, "drug", "box", 100, 5, 1, 1),
	)
	if res, err := h.TriggerWarmup(ctx, &pharmacy.TriggerWarmupReq{}); err != nil || res.Base.Code != 0 || res.LoadedCount != 1 {
		t.Fatal(res, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
