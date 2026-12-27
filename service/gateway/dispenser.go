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

var dispenserCode = regexp.MustCompile(`^PICK-[A-Z0-9]{6}$`)

func (g *Gateway) registerDispenser(h *server.Hertz) {
	if g.dispenserToken == "" {
		return
	}
	terminal := h.Group("/v1/dispenser", g.requireStation("DISPENSER", g.dispenserToken), maxBody(jsonBodyLimit))
	terminal.GET("/status", func(_ context.Context, c *app.RequestContext) {
		reply(c, errno.OK, map[string]bool{"enabled": true})
	})
	terminal.POST("/preview", g.redeemPickup(false))
	terminal.POST("/confirm", g.redeemPickup(true))
}

type dispenserItem struct {
	DrugName string `json:"drug_name"`
	Spec     string `json:"spec"`
	Boxes    int32  `json:"boxes"`
}

type dispenserReceipt struct {
	Status string          `json:"status"`
	Items  []dispenserItem `json:"items"`
}

// Each action validates the scanned code again. The client cannot turn a
// preview into a pickup by supplying a confirm flag or an order number.
func (g *Gateway) redeemPickup(confirm bool) app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		var input map[string]string
		if bindJSON(c, &input).Code != 0 || len(input) != 1 || !dispenserCode.MatchString(input["pickup_code"]) {
			reply(c, errno.ErrInvalidParam.WithMsg("取药码格式错误"), nil)
			return
		}
		result, err := invoke(ctx, 3*time.Second, 0, g.clients.Pharmacy.RedeemPickup, &pharmacy.RedeemPickupReq{
			PickupCode: input["pickup_code"], Confirm: confirm,
		})
		if status := rpcStatus(result, err); status.Code != 0 {
			// Keep downstream diagnostic text, which may contain order data, off the terminal.
			status.Msg = "取药服务暂时不可用，请稍后重试"
			switch status.Code {
			case errno.ErrNotFound.Code, errno.ErrInvalidParam.Code:
				status.Msg = "取药码无效或已失效"
			case errno.ErrSessionBusy.Code:
				status.Msg = "暂时无法核对取药信息，请联系药房"
			}
			reply(c, status, nil)
			return
		}
		if len(result.Items) == 0 || (result.Status != "PICKED_UP" && (confirm || result.Status != "READY")) {
			reply(c, errno.ErrInternal, nil)
			return
		}
		externalStatus := result.Status
		if externalStatus == "READY" {
			externalStatus = "PAID"
		}
		out := dispenserReceipt{Status: externalStatus, Items: make([]dispenserItem, 0, len(result.Items))}
		for _, item := range result.Items {
			if item == nil || item.Boxes < 1 {
				reply(c, errno.ErrInternal, nil)
				return
			}
			out.Items = append(out.Items, dispenserItem{DrugName: item.DrugName, Spec: item.Spec, Boxes: item.Boxes})
		}
		reply(c, errno.OK, out)
		if confirm && result.Status == "PICKED_UP" && result.OrderNo != "" {
			g.syncBillingPickedUp(result.OrderNo)
		}
	}
}
