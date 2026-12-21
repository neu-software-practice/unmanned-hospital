package handler

import (
	"context"

	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

// Handler implements the frozen RPC surface. Replace each stub as its business logic lands.
type Handler struct{}

func (*Handler) QueryDrugSpecs(context.Context, *pharmacy.QueryDrugSpecsReq) (*pharmacy.QueryDrugSpecsResp, error) {
	return &pharmacy.QueryDrugSpecsResp{Base: errno.ToBaseResp(errno.ErrInternal.WithMsg("not implemented"))}, nil
}

func (*Handler) DispenseDrugs(context.Context, *pharmacy.DispenseDrugsReq) (*pharmacy.DispenseDrugsResp, error) {
	return &pharmacy.DispenseDrugsResp{Base: errno.ToBaseResp(errno.ErrInternal.WithMsg("not implemented"))}, nil
}

func (*Handler) CancelDispense(context.Context, *pharmacy.CancelDispenseReq) (*pharmacy.CancelDispenseResp, error) {
	return &pharmacy.CancelDispenseResp{Base: errno.ToBaseResp(errno.ErrInternal.WithMsg("not implemented"))}, nil
}

func (*Handler) ConfirmPickup(context.Context, *pharmacy.ConfirmPickupReq) (*pharmacy.ConfirmPickupResp, error) {
	return &pharmacy.ConfirmPickupResp{Base: errno.ToBaseResp(errno.ErrInternal.WithMsg("not implemented"))}, nil
}

func (*Handler) UpdateDrugStock(context.Context, *pharmacy.UpdateDrugStockReq) (*pharmacy.UpdateDrugStockResp, error) {
	return &pharmacy.UpdateDrugStockResp{Base: errno.ToBaseResp(errno.ErrInternal.WithMsg("not implemented"))}, nil
}

func (*Handler) TriggerWarmup(context.Context, *pharmacy.TriggerWarmupReq) (*pharmacy.TriggerWarmupResp, error) {
	return &pharmacy.TriggerWarmupResp{Base: errno.ToBaseResp(errno.ErrInternal.WithMsg("not implemented"))}, nil
}
