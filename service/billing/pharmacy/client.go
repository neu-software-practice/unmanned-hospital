// Package pharmacy adapts Kitex PharmacyService RPC calls for billing.
package pharmacy

import (
	"context"
	"errors"
	"time"

	"github.com/cloudwego/kitex/pkg/kerrors"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/base"
	pb "github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy/pharmacyservice"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

// Client calls PharmacyService with per-attempt 1s deadlines and a single timeout retry.
type Client struct {
	rpc     pharmacyservice.Client
	timeout time.Duration
}

func NewClient(rpc pharmacyservice.Client) Client {
	return Client{rpc: rpc, timeout: time.Second}
}

func call[T interface{ GetBase() *base.BaseResp }](ctx context.Context, timeout time.Duration, f func(context.Context) (T, error)) (T, error) {
	if timeout <= 0 {
		timeout = time.Second
	}
	for attempt := 0; ; attempt++ {
		sub, cancel := context.WithTimeout(ctx, timeout)
		r, err := f(sub)
		cancel()
		if err != nil {
			if kerrors.IsTimeoutError(err) || errors.Is(err, context.DeadlineExceeded) {
				if attempt == 0 && ctx.Err() == nil {
					continue
				}
				return r, errno.ErrUpstreamTimeout
			}
			return r, err
		}
		b := r.GetBase()
		if b == nil {
			return r, errno.ErrInternal
		}
		if b.Code != 0 {
			return r, errno.Errno{Code: b.Code, Msg: b.Msg}
		}
		return r, nil
	}
}

func (c Client) Dispense(ctx context.Context, q *pb.DispenseDrugsReq) (string, error) {
	r, err := call(ctx, c.timeout, func(sub context.Context) (*pb.DispenseDrugsResp, error) {
		return c.rpc.DispenseDrugs(sub, q)
	})
	if err != nil {
		return "", err
	}
	return r.PickupCode, nil
}

func (c Client) Cancel(ctx context.Context, no string) error {
	_, err := call(ctx, c.timeout, func(sub context.Context) (*pb.CancelDispenseResp, error) {
		return c.rpc.CancelDispense(sub, &pb.CancelDispenseReq{OrderNo: no})
	})
	return err
}

func (c Client) Pickup(ctx context.Context, no, code string) error {
	_, err := call(ctx, c.timeout, func(sub context.Context) (*pb.ConfirmPickupResp, error) {
		return c.rpc.ConfirmPickup(sub, &pb.ConfirmPickupReq{OrderNo: no, PickupCode: code})
	})
	return err
}
