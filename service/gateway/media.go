package gateway

import (
	"bytes"
	"context"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"regexp"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/pkg/idgen"
)

var mediaID = regexp.MustCompile(`^IMG_[A-Za-z0-9]+$`)

func (g *Gateway) owns(sub, id string) bool {
	if sub == "" || !mediaID.MatchString(id) {
		return false
	}
	owner, err := os.ReadFile(filepath.Join(g.dir, id, "owner"))
	return err == nil && string(owner) == sub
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
	b, err := io.ReadAll(io.LimitReader(part, (5<<20)+1))
	if err != nil || len(b) > 5<<20 {
		return nil
	}
	if _, err := reader.NextPart(); err != io.EOF {
		return nil
	}
	switch http.DetectContentType(b) {
	case "image/jpeg", "image/png", "image/webp":
		return b
	}
	return nil
}

func (g *Gateway) upload(_ context.Context, c *app.RequestContext) {
	b := readUpload(c)
	if b == nil {
		reply(c, errno.ErrInvalidParam, nil)
		return
	}
	id := idgen.NewMediaID()
	dir := filepath.Join(g.dir, id)
	if err := os.MkdirAll(g.dir, 0750); err != nil {
		reply(c, errno.ErrInternal, nil)
		return
	}
	if err := os.Mkdir(dir, 0750); err != nil {
		reply(c, errno.ErrInternal, nil)
		return
	}
	if os.WriteFile(filepath.Join(dir, "image"), b, 0640) != nil || os.WriteFile(filepath.Join(dir, "owner"), []byte(c.GetString("sub")), 0600) != nil {
		os.RemoveAll(dir)
		reply(c, errno.ErrInternal, nil)
		return
	}
	reply(c, errno.OK, map[string]string{"media_id": id})
}

func (g *Gateway) image(_ context.Context, c *app.RequestContext) {
	id := c.Param("id")
	if !g.owns(c.GetString("sub"), id) {
		reply(c, errno.ErrUnauthorized, nil)
		return
	}
	b, err := os.ReadFile(filepath.Join(g.dir, id, "image"))
	if err != nil {
		reply(c, errno.ErrNotFound, nil)
		return
	}
	c.Header("Cache-Control", "private, no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Data(200, http.DetectContentType(b), b)
}
