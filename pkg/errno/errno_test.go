package errno

import (
	"errors"
	"fmt"
	"net/http"
	"testing"
)

func TestMapping(t *testing.T) {
	custom := ErrInsufficientStock.WithMsg("sold out")
	wrapped := fmt.Errorf("checkout: %w", custom)
	resp := ToBaseResp(wrapped)
	if !errors.Is(wrapped, ErrInsufficientStock) || !IsBusiness(wrapped) || CodeOf(wrapped) != 40902 || resp.Code != 40902 || resp.Msg != "sold out" {
		t.Fatal(resp)
	}
	raw := errors.New("private")
	if IsBusiness(raw) || IsBusiness(nil) {
		t.Fatal("non-domain error reported as business errno")
	}
	if resp := ToBaseResp(raw); resp.Code != 50001 || resp.Msg != ErrInternal.Msg {
		t.Fatal(resp)
	}
	if CodeOf(nil) != 0 || OkBaseResp().Msg != "ok" {
		t.Fatal("unexpected success response")
	}
	for _, tc := range []struct {
		err  Errno
		want int
	}{
		{OK, http.StatusOK},
		{ErrInvalidParam, http.StatusBadRequest},
		{ErrUnauthorized, http.StatusUnauthorized},
		{ErrForbidden, http.StatusForbidden},
		{ErrNotFound, http.StatusNotFound},
		{ErrSessionBusy, http.StatusConflict},
		{ErrInsufficientStock, http.StatusConflict},
		{ErrRateLimited, http.StatusTooManyRequests},
		{ErrInternal, http.StatusInternalServerError},
		{ErrCacheUnavailable, http.StatusServiceUnavailable},
		{ErrUpstreamTimeout, http.StatusGatewayTimeout},
		{Errno{Code: 99999, Msg: "unknown"}, http.StatusInternalServerError},
	} {
		if got := tc.err.HTTPStatus(); got != tc.want {
			t.Errorf("code %d HTTPStatus()=%d want %d", tc.err.Code, got, tc.want)
		}
	}
}
