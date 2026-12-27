package handler

import (
	"context"

	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/service/pharmacy/biz"
	"github.com/neu-software-practice/unmanned-hospital/service/pharmacy/cache"
)

type Handler struct {
	Reader    biz.DrugReader
	Writer    *biz.DrugWriter
	Syncer    *cache.Syncer
	Inventory *biz.DrugInventoryReader
}

var _ pharmacy.PharmacyService = (*Handler)(nil)

func (h *Handler) QueryDrugSpecs(ctx context.Context, req *pharmacy.QueryDrugSpecsReq) (*pharmacy.QueryDrugSpecsResp, error) {
	return h.Reader.QueryDrugSpecs(ctx, req)
}

func (h *Handler) DispenseDrugs(ctx context.Context, req *pharmacy.DispenseDrugsReq) (*pharmacy.DispenseDrugsResp, error) {
	return h.Writer.DispenseDrugs(ctx, req)
}

func (h *Handler) CancelDispense(ctx context.Context, req *pharmacy.CancelDispenseReq) (*pharmacy.CancelDispenseResp, error) {
	return h.Writer.CancelDispense(ctx, req)
}

func (h *Handler) ConfirmPickup(ctx context.Context, req *pharmacy.ConfirmPickupReq) (*pharmacy.ConfirmPickupResp, error) {
	return h.Writer.ConfirmPickup(ctx, req)
}

func (h *Handler) RedeemPickup(ctx context.Context, req *pharmacy.RedeemPickupReq) (*pharmacy.RedeemPickupResp, error) {
	return h.Writer.RedeemPickup(ctx, req)
}

func (h *Handler) ListPickupQueue(ctx context.Context, req *pharmacy.ListPickupQueueReq) (*pharmacy.ListPickupQueueResp, error) {
	return h.Writer.ListPickupQueue(ctx, req)
}

func (h *Handler) UpdateDrugStock(ctx context.Context, req *pharmacy.UpdateDrugStockReq) (*pharmacy.UpdateDrugStockResp, error) {
	return h.Writer.UpdateDrugStock(ctx, req)
}

func (h *Handler) TriggerWarmup(ctx context.Context, _ *pharmacy.TriggerWarmupReq) (*pharmacy.TriggerWarmupResp, error) {
	n, err := h.Syncer.Warmup(ctx)
	if err != nil && !errno.IsBusiness(err) {
		err = errno.ErrCacheUnavailable
	}
	return &pharmacy.TriggerWarmupResp{Base: errno.ToBaseResp(err), LoadedCount: n}, nil
}

// ListDrugs serves the admin listener and authenticated doctor inventory.
func (h *Handler) ListDrugs(ctx context.Context, req *pharmacy.ListDrugsReq) (*pharmacy.ListDrugsResp, error) {
	return h.Inventory.ListDrugs(ctx, req)
}

func (h *Handler) CreateDrug(ctx context.Context, req *pharmacy.CreateDrugReq) (*pharmacy.CreateDrugResp, error) {
	return h.Writer.CreateDrug(ctx, req)
}

func (h *Handler) UpdateDrug(ctx context.Context, req *pharmacy.UpdateDrugReq) (*pharmacy.UpdateDrugResp, error) {
	return h.Writer.UpdateDrug(ctx, req)
}
