package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/kitex/client/callopt"
	"github.com/cloudwego/kitex/pkg/kerrors"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/base"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/consult"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/record"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type response interface{ GetBase() *base.BaseResp }
type rpc[T any, R response] func(context.Context, *T, ...callopt.Option) (R, error)

func invoke[T any, R response](ctx context.Context, timeout time.Duration, retries int, fn rpc[T, R], req *T) (R, error) {
	for {
		call, cancel := context.WithTimeout(ctx, timeout)
		res, err := fn(call, req, callopt.WithRPCTimeout(timeout))
		cancel()
		if err == nil || ctx.Err() != nil || retries == 0 {
			return res, err
		}
		retries--
	}
}

func route[T any, R response](g *Gateway, timeout time.Duration, retries int, fn rpc[T, R]) app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		req := new(T)
		if err := g.bind(c, req); err != nil {
			reply(c, *err, nil)
			return
		}
		res, err := invoke(ctx, timeout, retries, fn, req)
		g.respond(c, res, err)
	}
}

// Zero is actionable (withdraw all, disable, clear stock). Never infer it
// from a missing or null JSON field.
func explicitFields(req any, b []byte) bool {
	var required []string
	switch req.(type) {
	case *billing.WithdrawAccountReq, *billing.RechargeAccountReq:
		required = []string{"amount_cents"}
	case *billing.UpdateAccountSettingsReq:
		required = []string{"auto_deduct"}
	case *record.UpdateDoctorStatusReq:
		required = []string{"online_status"}
	case *pharmacy.UpdateDrugStockReq:
		required = []string{"stock", "status"}
	default:
		return true
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(b, &fields) != nil {
		return false
	}
	for _, name := range required {
		if v := fields[name]; len(v) == 0 || string(v) == "null" {
			return false
		}
	}
	return true
}

func (g *Gateway) bind(c *app.RequestContext, req any) *errno.Errno {
	invalid := &errno.ErrInvalidParam
	if !c.IsGet() {
		b := bytes.TrimSpace(c.Request.Body())
		if len(b) == 0 {
			switch req.(type) {
			case *pharmacy.TriggerWarmupReq, *billing.RefundOrderReq:
			default:
				return invalid
			}
		} else if b[0] != '{' || json.Unmarshal(b, req) != nil || !explicitFields(req, b) {
			return invalid
		}
	}
	role, sub := c.GetString("role"), c.GetString("sub")
	if q, ok := req.(interface{ SetPatientId(string) }); ok && role == patient {
		q.SetPatientId(sub)
	}
	if q, ok := req.(interface{ SetDoctorId(string) }); ok && role == doctor {
		q.SetDoctorId(sub)
	}
	if q, ok := req.(interface{ SetSessionId(string) }); ok {
		q.SetSessionId(c.Param("id"))
	}
	if q, ok := req.(interface{ SetOrderNo(string) }); ok {
		q.SetOrderNo(c.Param("no"))
	}
	if q, ok := req.(interface{ GetMediaIds() []string }); ok {
		if len(q.GetMediaIds()) > 3 {
			return invalid
		}
		for _, id := range q.GetMediaIds() {
			if !g.owns(sub, id) {
				return &errno.ErrUnauthorized
			}
		}
	}
	if q, ok := req.(interface {
		SetRequestId(string)
		GetRequestId() string
	}); ok && q.GetRequestId() == "" {
		// A fresh server-generated trace ID cannot deduplicate an HTTP retry.
		id := string(c.GetHeader("X-Request-ID"))
		if !requestID.MatchString(id) {
			return invalid
		}
		q.SetRequestId(id)
	}
	var err error
	switch q := req.(type) {
	case *record.ListDoctorsReq:
		if v := c.Query("online_only"); v != "" {
			q.OnlineOnly, err = strconv.ParseBool(v)
		}
	case *record.ListPatientRecordsReq:
		q.Limit, err = number(c.Query("limit"))
		if err == nil {
			q.Offset, err = number(c.Query("offset"))
		}
	case *billing.GetAccountReq:
		q.LedgerLimit, err = number(c.Query("ledger_limit"))
	case *consult.StartSessionReq:
		if q.ConsultMode == "" {
			q.ConsultMode = "AI"
		}
	case *pharmacy.QueryDrugSpecsReq:
		q.DrugNames = strings.Split(c.Query("names"), ",")
		if len(q.DrugNames) > 20 {
			return invalid
		}
		for i, n := range q.DrugNames {
			q.DrugNames[i] = strings.TrimSpace(n)
			if q.DrugNames[i] == "" {
				return invalid
			}
		}
	case *pharmacy.UpdateDrugStockReq:
		q.DrugId, err = strconv.ParseInt(c.Param("drug_id"), 10, 64)
		if q.DrugId <= 0 {
			return invalid
		}
	}
	if err != nil {
		return invalid
	}
	return nil
}

func number(v string) (int32, error) {
	if v == "" {
		return 0, nil
	}
	n, err := strconv.ParseUint(v, 10, 31)
	return int32(n), err
}

func rpcStatus(res response, err error) errno.Errno {
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || kerrors.IsTimeoutError(err) {
			return errno.ErrUpstreamTimeout
		}
		return errno.ErrInternal
	}
	b := res.GetBase()
	if b == nil {
		return errno.ErrInternal
	}
	return errno.Errno{Code: b.Code, Msg: b.Msg}
}

func (g *Gateway) respond(c *app.RequestContext, res response, err error) {
	e := rpcStatus(res, err)
	if err != nil || res.GetBase() == nil {
		reply(c, e, nil)
		return
	}
	if e.Code != 0 {
		keep := false
		switch r := res.(type) {
		case *billing.OrderResp:
			keep = r.Status != ""
		case *consult.ConsultStepResp:
			keep = r.FsmState != ""
		}
		if !keep {
			reply(c, e, nil)
			return
		}
	}
	// Preserve i64 values without decoding monetary amounts through float64.
	raw, err := json.Marshal(res)
	var data map[string]json.RawMessage
	if err != nil || json.Unmarshal(raw, &data) != nil {
		reply(c, errno.ErrInternal, nil)
		return
	}
	delete(data, "base")
	var role, id string
	switch r := res.(type) {
	case *record.AuthPatientResp:
		role, id = patient, r.PatientId
	case *record.AuthDoctorResp:
		role = doctor
		if r.Doctor != nil {
			id = r.Doctor.DoctorId
		}
	}
	if role != "" {
		token, err := g.sign(role, id)
		if err != nil {
			reply(c, errno.ErrInternal, nil)
			return
		}
		data[strings.ToLower(role)+"_token"], _ = json.Marshal(token)
	}
	reply(c, e, data)
}
