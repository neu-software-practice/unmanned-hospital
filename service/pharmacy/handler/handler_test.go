package handler

import (
	"context"
	"errors"
	"testing"

	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/service/pharmacy/biz"
	"github.com/neu-software-practice/unmanned-hospital/service/pharmacy/cache"
)

type mockCache struct{ offline bool }

func (m mockCache) Query(context.Context, []string) ([]cache.DrugSnapshot, error) {
	if m.offline {
		return nil, errors.New("offline")
	}
	return []cache.DrugSnapshot{{DrugID: 1, Name: "drug", Status: 0, Stock: 0}}, nil
}

type mockWriter struct{ Writer }

func (mockWriter) ConfirmPickup(_ context.Context, req *pharmacy.ConfirmPickupReq) (*pharmacy.ConfirmPickupResp, error) {
	return &pharmacy.ConfirmPickupResp{Base: errno.OkBaseResp()}, nil
}

func TestReadAndInjection(t *testing.T) {
	ctx := t.Context()
	h := &Handler{Writer: mockWriter{}}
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
	if res, err := h.ConfirmPickup(ctx, &pharmacy.ConfirmPickupReq{}); err != nil || res.Base.Code != 0 {
		t.Fatal(res, err)
	}
}
