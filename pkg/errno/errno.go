package errno

import (
	"errors"
	"net/http"

	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/base"
)

type Errno struct {
	Code int32
	Msg  string
}

var (
	OK                   = Errno{0, "ok"}
	ErrInvalidParam      = Errno{40001, "invalid parameter"}
	ErrUnauthorized      = Errno{40101, "unauthorized"}
	ErrForbidden         = Errno{40301, "forbidden"}
	ErrNotFound          = Errno{40401, "not found"}
	ErrSessionBusy       = Errno{40901, "session busy"}
	ErrInsufficientStock = Errno{40902, "insufficient stock"}
	ErrRateLimited       = Errno{42901, "rate limited"}
	ErrInternal          = Errno{50001, "internal error"}
	ErrCacheUnavailable  = Errno{50301, "cache unavailable"}
	ErrUpstreamTimeout   = Errno{50401, "upstream timeout"}
)

func (e Errno) Error() string            { return e.Msg }
func (e Errno) WithMsg(msg string) Errno { e.Msg = msg; return e }
func (e Errno) Is(target error) bool {
	other, ok := target.(Errno)
	return ok && other.Code == e.Code
}

// HTTPStatus maps a domain Errno code to its explicit HTTP status code.
func (e Errno) HTTPStatus() int {
	switch e.Code {
	case OK.Code:
		return http.StatusOK
	case ErrInvalidParam.Code:
		return http.StatusBadRequest
	case ErrUnauthorized.Code:
		return http.StatusUnauthorized
	case ErrForbidden.Code:
		return http.StatusForbidden
	case ErrNotFound.Code:
		return http.StatusNotFound
	case ErrSessionBusy.Code, ErrInsufficientStock.Code:
		return http.StatusConflict
	case ErrRateLimited.Code:
		return http.StatusTooManyRequests
	case ErrInternal.Code:
		return http.StatusInternalServerError
	case ErrCacheUnavailable.Code:
		return http.StatusServiceUnavailable
	case ErrUpstreamTimeout.Code:
		return http.StatusGatewayTimeout
	default:
		return http.StatusInternalServerError
	}
}

func from(err error) Errno {
	if err == nil {
		return OK
	}
	if e, ok := errors.AsType[Errno](err); ok {
		return e
	}
	return ErrInternal
}

// IsBusiness reports whether err carries an explicit domain Errno rather than
// an unwrapped infrastructure or transport error.
func IsBusiness(err error) bool {
	if err == nil {
		return false
	}
	_, ok := errors.AsType[Errno](err)
	return ok
}

func CodeOf(err error) int32 { return from(err).Code }
func ToBaseResp(err error) *base.BaseResp {
	e := from(err)
	return &base.BaseResp{Code: e.Code, Msg: e.Msg}
}
func OkBaseResp() *base.BaseResp { return ToBaseResp(nil) }
