package handler

import (
	"context"

	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type Writer interface {
	DispenseDrugs(ctx context.Context, req *pharmacy.DispenseDrugsReq) (*pharmacy.DispenseDrugsResp, error)
	CancelDispense(ctx context.Context, req *pharmacy.CancelDispenseReq) (*pharmacy.CancelDispenseResp, error)
	ConfirmPickup(ctx context.Context, req *pharmacy.ConfirmPickupReq) (*pharmacy.ConfirmPickupResp, error)
	UpdateDrugStock(ctx context.Context, req *pharmacy.UpdateDrugStockReq) (*pharmacy.UpdateDrugStockResp, error)
}
type Reader interface {
	QueryDrugSpecs(ctx context.Context, req *pharmacy.QueryDrugSpecsReq) (*pharmacy.QueryDrugSpecsResp, error)
}
type Warmer interface {
	Warmup(context.Context) (int32, error)
}
type Handler struct {
	Reader Reader
	Writer Writer
	Warmer Warmer
}

var _ pharmacy.PharmacyService = (*Handler)(nil)

func (h *Handler) QueryDrugSpecs(ctx context.Context, req *pharmacy.QueryDrugSpecsReq) (*pharmacy.QueryDrugSpecsResp, error) {
	if h.Reader == nil {
		return &pharmacy.QueryDrugSpecsResp{Base: errno.ToBaseResp(errno.ErrInternal)}, nil
	}
	return h.Reader.QueryDrugSpecs(ctx, req)
}
func (h *Handler) DispenseDrugs(ctx context.Context, req *pharmacy.DispenseDrugsReq) (*pharmacy.DispenseDrugsResp, error) {
	if h.Writer == nil {
		return &pharmacy.DispenseDrugsResp{Base: errno.ToBaseResp(errno.ErrInternal)}, nil
	}
	return h.Writer.DispenseDrugs(ctx, req)
}
func (h *Handler) CancelDispense(ctx context.Context, req *pharmacy.CancelDispenseReq) (*pharmacy.CancelDispenseResp, error) {
	if h.Writer == nil {
		return &pharmacy.CancelDispenseResp{Base: errno.ToBaseResp(errno.ErrInternal)}, nil
	}
	return h.Writer.CancelDispense(ctx, req)
}
func (h *Handler) ConfirmPickup(ctx context.Context, req *pharmacy.ConfirmPickupReq) (*pharmacy.ConfirmPickupResp, error) {
	if h.Writer == nil {
		return &pharmacy.ConfirmPickupResp{Base: errno.ToBaseResp(errno.ErrInternal)}, nil
	}
	return h.Writer.ConfirmPickup(ctx, req)
}
func (h *Handler) UpdateDrugStock(ctx context.Context, req *pharmacy.UpdateDrugStockReq) (*pharmacy.UpdateDrugStockResp, error) {
	if h.Writer == nil {
		return &pharmacy.UpdateDrugStockResp{Base: errno.ToBaseResp(errno.ErrInternal)}, nil
	}
	return h.Writer.UpdateDrugStock(ctx, req)
}
func (h *Handler) TriggerWarmup(ctx context.Context, _ *pharmacy.TriggerWarmupReq) (*pharmacy.TriggerWarmupResp, error) {
	if h.Warmer == nil {
		return &pharmacy.TriggerWarmupResp{Base: errno.ToBaseResp(errno.ErrCacheUnavailable)}, nil
	}
	n, err := h.Warmer.Warmup(ctx)
	if err != nil && !errno.IsBusiness(err) {
		err = errno.ErrCacheUnavailable
	}
	return &pharmacy.TriggerWarmupResp{Base: errno.ToBaseResp(err), LoadedCount: n}, nil
}
