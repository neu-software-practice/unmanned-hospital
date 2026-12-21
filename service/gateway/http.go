package gateway

import (
	"context"
	"net/http"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

func New(addr string) *server.Hertz {
	h := server.New(server.WithHostPorts(addr))
	h.NoRoute(func(_ context.Context, c *app.RequestContext) {
		c.JSON(http.StatusNotImplemented, errno.ToBaseResp(errno.ErrInternal.WithMsg("not implemented")))
	})
	return h
}
