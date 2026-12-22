// Package mediastore owns the shared media volume contract (<dir>/<IMG_id>/{image,owner})
// shared between gateway (writer/reader) and consult (read-only reader).
package mediastore

import (
	"context"
	"io"
	"net/http"
	"os"
	"regexp"

	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

const MaxSize = 5 << 20

var idPattern = regexp.MustCompile(`^IMG_[A-Za-z0-9]+$`)

// ValidID reports whether id matches the canonical IMG_ identifier format.
func ValidID(id string) bool {
	return idPattern.MatchString(id)
}

// DetectAllowedMIME detects the image MIME type and reports whether it is permitted.
func DetectAllowedMIME(data []byte) (string, bool) {
	if len(data) == 0 || len(data) > MaxSize {
		return "", false
	}
	mime := http.DetectContentType(data)
	switch mime {
	case "image/jpeg", "image/png", "image/webp":
		return mime, true
	default:
		return "", false
	}
}

// Save writes image bytes and owner metadata into <dir>/<id>/{image,owner}
// using os.OpenRoot for path-traversal containment.
func Save(dir, id, owner string, data []byte) error {
	if !ValidID(id) || owner == "" {
		return errno.ErrInvalidParam
	}
	if _, ok := DetectAllowedMIME(data); !ok {
		return errno.ErrInvalidParam
	}
	if err := os.MkdirAll(dir, 0750); err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := root.Mkdir(id, 0750); err != nil {
		return err
	}
	if err := writeFile(root, id+"/image", data, 0640); err != nil {
		_ = root.RemoveAll(id)
		return err
	}
	if err := writeFile(root, id+"/owner", []byte(owner), 0600); err != nil {
		_ = root.RemoveAll(id)
		return err
	}
	return nil
}

func writeFile(root *os.Root, name string, data []byte, perm os.FileMode) error {
	f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	_, werr := f.Write(data)
	cerr := f.Close()
	if werr != nil {
		return werr
	}
	return cerr
}

// Owner reads the recorded owner ID for media id.
func Owner(dir, id string) (string, bool) {
	if !ValidID(id) {
		return "", false
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", false
	}
	defer root.Close()
	f, err := root.Open(id + "/owner")
	if err != nil {
		return "", false
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 256))
	if err != nil || len(b) == 0 {
		return "", false
	}
	return string(b), true
}

// LoadImage reads and validates image bytes from <dir>/<id>/image.
func LoadImage(ctx context.Context, dir, id string) (string, []byte, error) {
	if err := ctx.Err(); err != nil {
		return "", nil, err
	}
	if !ValidID(id) {
		return "", nil, errno.ErrInvalidParam
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", nil, err
	}
	defer root.Close()
	f, err := root.Open(id + "/image")
	if err != nil {
		return "", nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, MaxSize+1))
	if err != nil {
		return "", nil, err
	}
	mime, ok := DetectAllowedMIME(b)
	if !ok {
		return "", nil, errno.ErrInvalidParam
	}
	return mime, b, ctx.Err()
}
