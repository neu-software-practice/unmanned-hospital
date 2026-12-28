package biz

import (
	"context"
	"strings"

	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/service/pharmacy/cache"
)

type DrugReader struct{ Cache cache.DrugCache }

func (r DrugReader) QueryDrugSpecs(ctx context.Context, req *pharmacy.QueryDrugSpecsReq) (*pharmacy.QueryDrugSpecsResp, error) {
	invalid := &pharmacy.QueryDrugSpecsResp{Base: errno.ToBaseResp(errno.ErrInvalidParam)}
	if req == nil || len(req.DrugNames) == 0 || len(req.DrugNames) > 20 {
		return invalid, nil
	}
	for _, n := range req.DrugNames {
		if strings.TrimSpace(n) == "" {
			return invalid, nil
		}
	}
	query := r.Cache.Query
	if req.GetFuzzy() {
		query = r.Cache.Search
	}
	rows, err := query(ctx, req.DrugNames)
	if err != nil {
		return &pharmacy.QueryDrugSpecsResp{Base: errno.ToBaseResp(errno.ErrCacheUnavailable)}, nil //nolint:nilerr // Kitex business error returned via BaseResp
	}
	resp := &pharmacy.QueryDrugSpecsResp{Base: errno.OkBaseResp(), Drugs: make([]*pharmacy.DrugSpecInfo, 0, len(rows))}
	for _, d := range rows {
		resp.Drugs = append(resp.Drugs, &pharmacy.DrugSpecInfo{DrugId: d.DrugID, Name: d.Name, Spec: d.Spec, UnitPriceCents: d.UnitPriceCents, Stock: d.Stock, Status: d.Status})
	}
	return resp, nil
}
