package gateway

import (
	"context"
	"regexp"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

var pharmacyOrderNo = regexp.MustCompile(`^ORD_[A-Za-z0-9_-]{1,60}$`)

func (g *Gateway) registerPharmacyDesk(h *server.Hertz) {
	if g.pharmacyToken == "" {
		return
	}
	desk := h.Group("/v1/pharmacy", g.requireStation("PHARMACY", g.pharmacyToken), maxBody(jsonBodyLimit))
	desk.GET("/queue", g.pickupQueue)
	desk.POST("/confirm", g.pharmacyConfirm)
}

func (g *Gateway) pickupQueue(ctx context.Context, c *app.RequestContext) {
	limit, e1 := parseQueryInt(c.Query("limit"))
	offset, e2 := parseQueryInt(c.Query("offset"))
	if e1 != nil || e2 != nil || limit > 100 {
		reply(c, errno.ErrInvalidParam, nil)
		return
	}
	resp, err := invoke(ctx, 2*time.Second, 0, g.clients.Pharmacy.ListPickupQueue, &pharmacy.ListPickupQueueReq{Limit: limit, Offset: offset})
	if status := rpcStatus(resp, err); status.Code != 0 {
		reply(c, status.WithMsg("暂时无法读取待取药队列，请稍后重试"), nil)
		return
	}
	if resp.Items == nil {
		resp.Items = []*pharmacy.PickupQueueEntry{}
	}
	reply(c, errno.OK, map[string]any{"items": resp.Items, "total": resp.Total})
}

func (g *Gateway) pharmacyConfirm(ctx context.Context, c *app.RequestContext) {
	var input map[string]string
	if bindJSON(c, &input).Code != 0 || len(input) != 2 || !pharmacyOrderNo.MatchString(input["order_no"]) || !dispenserCode.MatchString(input["pickup_code"]) {
		reply(c, errno.ErrInvalidParam.WithMsg("请核对订单号和取药码"), nil)
		return
	}
	order := input["order_no"]
	result, err := invoke(ctx, 3*time.Second, 0, g.clients.Pharmacy.RedeemPickup, &pharmacy.RedeemPickupReq{
		PickupCode: input["pickup_code"], OrderNo: &order, Confirm: true,
	})
	if status := rpcStatus(result, err); status.Code != 0 {
		switch status.Code {
		case errno.ErrNotFound.Code, errno.ErrInvalidParam.Code:
			status = errno.ErrNotFound.WithMsg("取药码与订单不匹配或已失效")
		case errno.ErrSessionBusy.Code:
			status.Msg = "取药状态冲突或已取药，请刷新核对，勿重复发放"
		default:
			status.Msg = "核销结果未确认，请刷新核对，勿重复发放"
		}
		reply(c, status, nil)
		return
	}
	if result.Status != "PICKED_UP" {
		reply(c, errno.ErrInternal, nil)
		return
	}
	reply(c, errno.OK, map[string]string{"status": result.Status})
	if result.OrderNo != "" {
		g.syncBillingPickedUp(result.OrderNo)
	}
}
