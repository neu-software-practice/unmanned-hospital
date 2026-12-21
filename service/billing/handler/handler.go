package handler

import (
	"context"

	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

// Handler implements the frozen RPC surface. Replace each stub as its business logic lands.
type Handler struct{}

func (*Handler) CreateAndSettleOrder(context.Context, *billing.CreateAndSettleOrderReq) (*billing.OrderResp, error) {
	return &billing.OrderResp{Base: errno.ToBaseResp(errno.ErrInternal.WithMsg("not implemented"))}, nil
}

func (*Handler) PayOrder(context.Context, *billing.PayOrderReq) (*billing.OrderResp, error) {
	return &billing.OrderResp{Base: errno.ToBaseResp(errno.ErrInternal.WithMsg("not implemented"))}, nil
}

func (*Handler) GetOrder(context.Context, *billing.GetOrderReq) (*billing.OrderResp, error) {
	return &billing.OrderResp{Base: errno.ToBaseResp(errno.ErrInternal.WithMsg("not implemented"))}, nil
}

func (*Handler) RefundOrder(context.Context, *billing.RefundOrderReq) (*billing.OrderResp, error) {
	return &billing.OrderResp{Base: errno.ToBaseResp(errno.ErrInternal.WithMsg("not implemented"))}, nil
}

func (*Handler) PickupOrder(context.Context, *billing.PickupOrderReq) (*billing.OrderResp, error) {
	return &billing.OrderResp{Base: errno.ToBaseResp(errno.ErrInternal.WithMsg("not implemented"))}, nil
}

func (*Handler) GetAccount(context.Context, *billing.GetAccountReq) (*billing.AccountResp, error) {
	return &billing.AccountResp{Base: errno.ToBaseResp(errno.ErrInternal.WithMsg("not implemented"))}, nil
}

func (*Handler) RechargeAccount(context.Context, *billing.RechargeAccountReq) (*billing.AccountResp, error) {
	return &billing.AccountResp{Base: errno.ToBaseResp(errno.ErrInternal.WithMsg("not implemented"))}, nil
}

func (*Handler) WithdrawAccount(context.Context, *billing.WithdrawAccountReq) (*billing.AccountResp, error) {
	return &billing.AccountResp{Base: errno.ToBaseResp(errno.ErrInternal.WithMsg("not implemented"))}, nil
}

func (*Handler) UpdateAccountSettings(context.Context, *billing.UpdateAccountSettingsReq) (*billing.AccountResp, error) {
	return &billing.AccountResp{Base: errno.ToBaseResp(errno.ErrInternal.WithMsg("not implemented"))}, nil
}
