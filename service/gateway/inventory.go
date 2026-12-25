package gateway

import (
	"context"
	"strconv"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

func (g *Gateway) registerInventory(h *server.Hertz, doctorRole app.HandlerFunc) {
	managers := config.LoadInventoryManagers()
	h.GET("/v1/doctor/inventory", doctorRole, func(ctx context.Context, c *app.RequestContext) {
		limit, limitErr := parseQueryInt(c.Query("limit"))
		offset, offsetErr := parseQueryInt(c.Query("offset"))
		if limitErr != nil || offsetErr != nil || limit > 100 {
			reply(c, errno.ErrInvalidParam, nil)
			return
		}
		res, err := invoke(ctx, 500*time.Millisecond, 1, g.clients.PharmacyAdmin.ListDrugs, &pharmacy.ListDrugsReq{
			Limit: limit, Offset: offset,
		})
		if status := rpcStatus(res, err); status.Code != 0 {
			reply(c, status, nil)
			return
		}
		if res.Drugs == nil {
			res.Drugs = []*pharmacy.AdminDrugInfo{}
		}
		reply(c, errno.OK, map[string]any{"can_edit": managers[c.GetString("sub")], "drugs": res.Drugs})
	})
	h.PUT("/v1/doctor/inventory/:drug_id/stock", doctorRole, maxBody(jsonBodyLimit), route(g, 2*time.Second, 0, func(c *app.RequestContext, q *pharmacy.UpdateDrugStockReq) errno.Errno {
		if !managers[c.GetString("sub")] {
			return errno.ErrUnauthorized.WithMsg("本账号仅能查看库存")
		}
		id, err := strconv.ParseInt(c.Param("drug_id"), 10, 64)
		if err != nil || id <= 0 {
			return errno.ErrInvalidParam
		}
		if status := bindJSON(c, q, "stock", "status", "data_version"); status.Code != 0 {
			return status
		}
		if q.Stock < 0 || (q.Status != 0 && q.Status != 1) || q.GetDataVersion() <= 0 {
			return errno.ErrInvalidParam
		}
		q.DrugId = id
		return errno.OK
	}, g.clients.PharmacyAdmin.UpdateDrugStock))
}
