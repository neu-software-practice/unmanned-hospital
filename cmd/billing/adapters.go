package main

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/cloudwego/kitex/pkg/kerrors"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/base"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy/pharmacyservice"
	"github.com/neu-software-practice/unmanned-hospital/pkg/contract"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/twmb/franz-go/pkg/kgo"
)

type publisher struct{ client *kgo.Client }

func (p publisher) PublishConsultEvent(ctx context.Context, e contract.ConsultEventEnvelope) error {
	data, err := json.Marshal(e)
	if err != nil {
		return err
	}
	return p.client.ProduceSync(ctx, &kgo.Record{Topic: contract.ConsultTopic, Key: []byte(e.SessionID), Value: data}).FirstErr()
}

type drugs struct{ client pharmacyservice.Client }

func call[T interface{ GetBase() *base.BaseResp }](ctx context.Context, f func(context.Context) (T, error)) (T, error) {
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

func (d drugs) Dispense(ctx context.Context, q *pharmacy.DispenseDrugsReq) (string, error) {
	r, err := call(ctx, func(c context.Context) (*pharmacy.DispenseDrugsResp, error) { return d.client.DispenseDrugs(c, q) })
	if err != nil {
		return "", err
	}
	return r.PickupCode, nil
}

func (d drugs) Cancel(ctx context.Context, no string) error {
	_, err := call(ctx, func(c context.Context) (*pharmacy.CancelDispenseResp, error) {
		return d.client.CancelDispense(c, &pharmacy.CancelDispenseReq{OrderNo: no})
	})
	return err
}

func (d drugs) Pickup(ctx context.Context, no, code string) error {
	_, err := call(ctx, func(c context.Context) (*pharmacy.ConfirmPickupResp, error) {
		return d.client.ConfirmPickup(c, &pharmacy.ConfirmPickupReq{OrderNo: no, PickupCode: code})
	})
	return err
}
