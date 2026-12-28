package gateway

import (
	"context"
	"github.com/cloudwego/kitex/client/callopt"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"testing"
)

type drugLookup struct {
	drugs
	req *pharmacy.QueryDrugSpecsReq
}

func (d *drugLookup) QueryDrugSpecs(_ context.Context, req *pharmacy.QueryDrugSpecsReq, _ ...callopt.Option) (*pharmacy.QueryDrugSpecsResp, error) {
	d.req = req
	return &pharmacy.QueryDrugSpecsResp{Base: errno.OkBaseResp()}, nil
}

func TestDoctorDrugMatchMode(t *testing.T) {
	g, _, _ := setupWithConfig(t, config.GatewayConfig{JWTSecret: "test", RateLimitBurst: 50})
	lookup := new(drugLookup)
	g.clients.Pharmacy = lookup
	h := g.Public(":8080")
	token, _ := g.sign(roleDoctor, "D1")
	patient, _ := g.sign(rolePatient, "P1")
	const path = "/v1/doctor/drugs/specs?names=amxl,blf"
	if r := send(h, "GET", path+"&match=fuzzy", patient, ""); r.Code != 401 || lookup.req != nil {
		t.Fatal(r.Code)
	}
	if r := send(h, "GET", path+"&match=unknown", token, ""); r.Code != 400 || lookup.req != nil {
		t.Fatal(r.Code)
	}
	for _, mode := range []string{"", "&match=fuzzy", "&match=exact"} {
		lookup.req = nil
		r := send(h, "GET", path+mode, token, "")
		if r.Code != 200 || lookup.req == nil || lookup.req.GetFuzzy() != (mode == "&match=fuzzy") || len(lookup.req.DrugNames) != 2 || lookup.req.DrugNames[1] != "blf" {
			t.Fatalf("%s: %d %+v", mode, r.Code, lookup.req)
		}
	}
}
