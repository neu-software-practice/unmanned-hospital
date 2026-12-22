package store

import (
	"context"

	"github.com/neu-software-practice/unmanned-hospital/internal/mediastore"
)

// Media reads the shared media volume layout <IMG_id>/{image,owner}.
type Media struct{ Dir string }

func (m Media) LoadImage(ctx context.Context, id string) (string, []byte, error) {
	return mediastore.LoadImage(ctx, m.Dir, id)
}
