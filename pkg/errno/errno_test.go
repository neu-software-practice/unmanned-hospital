package errno

import (
	"errors"
	"fmt"
	"testing"
)

func TestMapping(t *testing.T) {
	custom := ErrInsufficientStock.WithMsg("sold out")
	for _, err := range []error{custom, &custom} {
		wrapped := fmt.Errorf("checkout: %w", err)
		resp := ToBaseResp(wrapped)
		if !errors.Is(wrapped, ErrInsufficientStock) || CodeOf(wrapped) != 40902 || resp.Code != 40902 || resp.Msg != "sold out" {
			t.Fatal(resp)
		}
	}
	if resp := ToBaseResp(errors.New("private")); resp.Code != 50001 || resp.Msg != ErrInternal.Msg {
		t.Fatal(resp)
	}
	if CodeOf(nil) != 0 || OkBaseResp().Msg != "ok" {
		t.Fatal("unexpected success response")
	}
}
