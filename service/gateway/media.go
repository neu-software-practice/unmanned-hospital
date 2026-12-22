package gateway

import (
	"bytes"
	"context"
	"io"
	"mime"
	"mime/multipart"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/neu-software-practice/unmanned-hospital/internal/mediastore"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/pkg/idgen"
)

func (g *Gateway) ownerOf(id string) (string, bool) {
	return mediastore.Owner(g.dir, id)
}

func (g *Gateway) owns(sub, id string) bool {
	if sub == "" {
		return false
	}
	owner, ok := g.ownerOf(id)
	return ok && owner == sub
}

func readUpload(c *app.RequestContext) []byte {
	typ, params, err := mime.ParseMediaType(string(c.ContentType()))
	if err != nil || typ != "multipart/form-data" {
		return nil
	}
	reader := multipart.NewReader(bytes.NewReader(c.Request.Body()), params["boundary"])
	part, err := reader.NextPart()
	if err != nil || part.FileName() == "" {
		return nil
	}
	b, err := io.ReadAll(io.LimitReader(part, mediastore.MaxSize+1))
	if err != nil || len(b) > mediastore.MaxSize {
		return nil
	}
	if _, err := reader.NextPart(); err != io.EOF {
		return nil
	}
	if _, ok := mediastore.DetectAllowedMIME(b); !ok {
		return nil
	}
	return b
}

func (g *Gateway) upload(_ context.Context, c *app.RequestContext) {
	b := readUpload(c)
	if b == nil {
		reply(c, errno.ErrInvalidParam, nil)
		return
	}
	id := idgen.NewMediaID()
	if err := mediastore.Save(g.dir, id, c.GetString("sub"), b); err != nil {
		reply(c, errno.ErrInternal, nil)
		return
	}
	reply(c, errno.OK, map[string]string{"media_id": id})
}

func (g *Gateway) image(ctx context.Context, c *app.RequestContext) {
	id := c.Param("id")
	owner, ok := g.ownerOf(id)
	if !ok {
		reply(c, errno.ErrUnauthorized, nil)
		return
	}
	sub := c.GetString("sub")
	switch c.GetString("role") {
	case rolePatient:
		if owner != sub {
			reply(c, errno.ErrUnauthorized, nil)
			return
		}
	case roleDoctor:
		// Do not disclose an image's existence or the underlying RPC failure.
		if g.doctorAccess(ctx, sub, owner).Code != 0 {
			reply(c, errno.ErrUnauthorized, nil)
			return
		}
	default:
		reply(c, errno.ErrUnauthorized, nil)
		return
	}
	mimeType, b, err := mediastore.LoadImage(ctx, g.dir, id)
	if err != nil {
		reply(c, errno.ErrNotFound, nil)
		return
	}
	c.Header("Cache-Control", "private, no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Data(200, mimeType, b)
}
