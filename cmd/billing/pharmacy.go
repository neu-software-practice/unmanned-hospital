package main

import (
	"context"
	"errors"
	"time"

	"github.com/cloudwego/kitex/pkg/kerrors"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/base"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy/pharmacyservice"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type pharmacyClient struct{ client pharmacyservice.Client }

func callPharmacy[T interface{ GetBase() *base.BaseResp }](ctx context.Context, f func(context.Context) (T, error)) (T, error) {
	for attempt := 0; ; attempt++ {
		sub, cancel := context.WithTimeout(ctx, time.Second)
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

func (d pharmacyClient) Dispense(ctx context.Context, q *pharmacy.DispenseDrugsReq) (string, error) {
	r, err := callPharmacy(ctx, func(c context.Context) (*pharmacy.DispenseDrugsResp, error) { return d.client.DispenseDrugs(c, q) })
	if err != nil {
		return "", err
	}
	return r.PickupCode, nil
}

func (d pharmacyClient) Cancel(ctx context.Context, no string) error {
	_, err := callPharmacy(ctx, func(c context.Context) (*pharmacy.CancelDispenseResp, error) {
		return d.client.CancelDispense(c, &pharmacy.CancelDispenseReq{OrderNo: no})
	})
	return err
}

func (d pharmacyClient) Pickup(ctx context.Context, no, code string) error {
	_, err := callPharmacy(ctx, func(c context.Context) (*pharmacy.ConfirmPickupResp, error) {
		return d.client.ConfirmPickup(c, &pharmacy.ConfirmPickupReq{OrderNo: no, PickupCode: code})
	})
	return err
}
