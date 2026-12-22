package biz

import (
	"context"

	"github.com/jmoiron/sqlx"

	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/service/pharmacy/dal"
)

func (w *DrugWriter) UpdateDrugStock(ctx context.Context, req *pharmacy.UpdateDrugStockReq) (*pharmacy.UpdateDrugStockResp, error) {
	if req == nil || req.Stock < 0 || (req.Status != 0 && req.Status != 1) {
		return &pharmacy.UpdateDrugStockResp{Base: errno.ToBaseResp(errno.ErrInvalidParam)}, nil
	}
	snaps, err := w.writeTx(ctx, func(tx *sqlx.Tx) ([]int64, bool, error) {
		if err := dal.SetStock(ctx, tx, req.DrugId, req.Stock, req.Status); err != nil {
			return nil, false, err
		}
		return []int64{req.DrugId}, true, nil
	})
	b, err := writeResult(err)
	if err != nil {
		return nil, err
	}
	resp := &pharmacy.UpdateDrugStockResp{Base: b}
	if len(snaps) > 0 {
		resp.DataVersion = snaps[0].DataVersion
	}
	return resp, nil
}
