package mediastore

import (
	"bytes"
	"errors"
	"testing"

	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

func TestSaveOwnerAndLoadImage(t *testing.T) {
	dir := t.TempDir()
	png := []byte("\x89PNG\r\n\x1a\npayload")

	if !ValidID("IMG_ABC123") || ValidID("IMG_a-b") || ValidID("../IMG_1") || ValidID("IMG_") {
		t.Fatal("unexpected ValidID behavior")
	}
	if err := Save(dir, "IMG_BAD1", "P1", []byte("not-an-image")); !errors.Is(err, errno.ErrInvalidParam) {
		t.Fatalf("expected ErrInvalidParam for invalid MIME, got %v", err)
	}
	if err := Save(dir, "IMG_TEST1", "P10001", png); err != nil {
		t.Fatalf("save failed: %v", err)
	}
	owner, ok := Owner(dir, "IMG_TEST1")
	if !ok || owner != "P10001" {
		t.Fatalf("unexpected owner: %q %v", owner, ok)
	}
	if _, ok := Owner(dir, "../etc/passwd"); ok {
		t.Fatal("path traversal must fail")
	}
	mime, got, err := LoadImage(t.Context(), dir, "IMG_TEST1")
	if err != nil || mime != "image/png" || !bytes.Equal(got, png) {
		t.Fatalf("load mismatch: mime=%q err=%v", mime, err)
	}
	if _, _, err := LoadImage(t.Context(), dir, "IMG_a-b"); !errors.Is(err, errno.ErrInvalidParam) {
		t.Fatalf("expected ErrInvalidParam, got %v", err)
	}
}
