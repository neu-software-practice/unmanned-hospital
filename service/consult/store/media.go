package store

import (
	"context"
	"io"
	"net/http"
	"os"
	"regexp"

	"github.com/neu-software-practice/unmanned-hospital/pkg/contract"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

// Media reads the gateway's shared volume layout <IMG_id>/{image,owner}.
type Media struct{ Dir string }

var _ contract.MediaReader = Media{}
var mediaID = regexp.MustCompile(`^IMG_[A-Za-z0-9]+$`)

func (m Media) LoadImage(ctx context.Context, id string) (string, []byte, error) {
	if err := ctx.Err(); err != nil {
		return "", nil, err
	}
	if !mediaID.MatchString(id) {
		return "", nil, errno.ErrInvalidParam
	}
	root, err := os.OpenRoot(m.Dir)
	if err != nil {
		return "", nil, err
	}
	defer root.Close()
	f, err := root.Open(id + "/image")
	if err != nil {
		return "", nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, (5<<20)+1))
	if err != nil {
		return "", nil, err
	}
	mime := http.DetectContentType(b)
	if len(b) > 5<<20 || (mime != "image/jpeg" && mime != "image/png" && mime != "image/webp") {
		return "", nil, errno.ErrInvalidParam
	}
	return mime, b, ctx.Err()
}
