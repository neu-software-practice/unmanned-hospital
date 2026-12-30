package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"strings"
	"testing"
	"time"

	"github.com/bytedance/gopkg/cloud/metainfo"
	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/cloudwego/kitex/client/callopt"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing/billingservice"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/consult"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/consult/consultservice"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy/pharmacyservice"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/record"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/record/recordservice"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
	"github.com/neu-software-practice/unmanned-hospital/pkg/contract"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/service/consult/store"
)

type records struct{ recordservice.Client }

func (records) AuthPatient(context.Context, *record.AuthPatientReq, ...callopt.Option) (*record.AuthPatientResp, error) {
	return &record.AuthPatientResp{Base: errno.OkBaseResp(), PatientId: "P1"}, nil
}

func (records) GetPatientProfile(_ context.Context, req *record.GetPatientProfileReq, _ ...callopt.Option) (*record.GetPatientProfileResp, error) {
	return &record.GetPatientProfileResp{Base: errno.OkBaseResp(), Profile: &record.PatientProfileDTO{
		PatientId: req.PatientId, IsInitialized: true,
	}}, nil
}

func (records) AuthDoctor(context.Context, *record.AuthDoctorReq, ...callopt.Option) (*record.AuthDoctorResp, error) {
	return &record.AuthDoctorResp{Base: errno.OkBaseResp(), Doctor: &record.DoctorInfoDTO{DoctorId: "D1"}}, nil
}

func (records) ListDoctors(context.Context, *record.ListDoctorsReq, ...callopt.Option) (*record.ListDoctorsResp, error) {
	return &record.ListDoctorsResp{Base: errno.OkBaseResp(), Doctors: []*record.DoctorInfoDTO{{DoctorId: "D2"}, {DoctorId: "D1"}}}, nil
}

func TestDoctorProfileReadsAuthenticatedIdentity(t *testing.T) {
	g, h, _ := setup(t)
	token, _ := g.sign(roleDoctor, "D1")
	r := send(h, "GET", "/v1/doctor/me?doctor_id=D2", token, "")
	var result struct {
		Data struct{ Doctor record.DoctorInfoDTO }
	}
	if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &result) != nil || result.Data.Doctor.DoctorId != "D1" {
		t.Fatal(r.Body)
	}
}

type bills struct {
	billingservice.Client
	calls      int
	orderQuery billing.ListOrdersReq
}

func (*bills) CreateAndSettleOrder(_ context.Context, q *billing.CreateAndSettleOrderReq, _ ...callopt.Option) (*billing.OrderResp, error) {
	if q.OrderType != registrationOrderType || q.SessionId != "APPT_123" || q.TotalAmountCents != 3500 {
		return &billing.OrderResp{Base: errno.ToBaseResp(errno.ErrInvalidParam)}, nil
	}
	return &billing.OrderResp{Base: errno.OkBaseResp(), OrderNo: "REG_O1", OrderType: registrationOrderType,
		SessionId: q.SessionId, TotalAmountCents: q.TotalAmountCents, Status: "UNPAID"}, nil
}

func (b *bills) GetAccount(context.Context, *billing.GetAccountReq, ...callopt.Option) (*billing.AccountResp, error) {
	b.calls++
	if b.calls == 1 {
		return nil, context.DeadlineExceeded
	}
	return &billing.AccountResp{Base: errno.OkBaseResp()}, nil
}

func (b *bills) PayOrder(ctx context.Context, q *billing.PayOrderReq, _ ...callopt.Option) (*billing.OrderResp, error) {
	if q.OrderNo == "REG_O1" && q.PatientId == "P1" && q.UseBalance {
		return &billing.OrderResp{Base: errno.OkBaseResp(), OrderNo: "REG_O1", OrderType: registrationOrderType,
			SessionId: "APPT_123", TotalAmountCents: 3500, BalancePaidCents: 3500, Status: "PAID"}, nil
	}
	if q.OrderNo != "O1" || q.PatientId != "P1" {
		return nil, errno.ErrInvalidParam
	}
	return &billing.OrderResp{Base: errno.ToBaseResp(errno.ErrInsufficientStock), Status: "REFUNDED", TotalAmountCents: 9007199254740993}, nil
}

func (b *bills) ListOrders(_ context.Context, q *billing.ListOrdersReq, _ ...callopt.Option) (*billing.ListOrdersResp, error) {
	b.orderQuery = *q
	if q.Status == "BOGUS" {
		return &billing.ListOrdersResp{Base: errno.ToBaseResp(errno.ErrInvalidParam), Orders: []*billing.OrderSummary{}}, nil
	}
	return &billing.ListOrdersResp{Base: errno.OkBaseResp(), CurrentBalanceCents: 1500, Orders: []*billing.OrderSummary{{
		OrderNo: "O1", PrescriptionId: "RX1", SessionId: "S1", TotalAmountCents: 3500, BalancePaidCents: 1500,
		ChannelPaidCents: 2000, Status: "PAID", Channel: "mockpay", ChannelTradeNo: "TRADE1", PickupCode: "PICK-ABC123",
		PaidAtMs: 123, CreatedAtMs: 100,
	}}}, nil
}

type consultations struct {
	consultservice.Client
	t        *testing.T
	sessions []*consult.DoctorSessionBrief
}

func (m consultations) Chat(ctx context.Context, q *consult.ChatReq, _ ...callopt.Option) (*consult.ConsultStepResp, error) {
	id, _ := metainfo.GetPersistentValue(ctx, "x-patient-id")
	rid, _ := metainfo.GetPersistentValue(ctx, "x-request-id")
	trace, _ := metainfo.GetPersistentValue(ctx, "traceparent")
	end, _ := ctx.Deadline()
	if id != "P1" || q.PatientId != id || q.SessionId != "S1" || rid != "req1" || trace == "" || time.Until(end) < contract.ConsultTurnTimeout {
		m.t.Errorf("metadata mismatch %v %s %s %s", q, id, rid, trace)
	}
	return &consult.ConsultStepResp{Base: errno.ToBaseResp(errno.ErrCacheUnavailable), FsmState: "S_BUSY"}, nil
}

func (m consultations) ListDoctorSessions(ctx context.Context, q *consult.ListDoctorSessionsReq, _ ...callopt.Option) (*consult.ListDoctorSessionsResp, error) {
	id, _ := metainfo.GetPersistentValue(ctx, "x-doctor-id")
	if id != q.DoctorId || id == "" {
		m.t.Error(q)
	}
	return &consult.ListDoctorSessionsResp{Base: errno.OkBaseResp(), Sessions: m.sessions}, nil
}

type drugs struct{ pharmacyservice.Client }

func (drugs) TriggerWarmup(context.Context, *pharmacy.TriggerWarmupReq, ...callopt.Option) (*pharmacy.TriggerWarmupResp, error) {
	return &pharmacy.TriggerWarmupResp{Base: errno.OkBaseResp(), LoadedCount: 10}, nil
}

func setup(t *testing.T) (*Gateway, *server.Hertz, *bills) {
	return setupWithConfig(t, config.GatewayConfig{MediaDir: t.TempDir(), JWTSecret: "testing", AdminToken: "ops"})
}

func setupWithConfig(t *testing.T, cfg config.GatewayConfig) (*Gateway, *server.Hertz, *bills) {
	c := consultations{t: t}
	b := &bills{}
	g := New(cfg, Clients{Consult: c, ConsultSlow: c, Billing: b, BillingPay: b, Record: records{}, Pharmacy: drugs{}, PharmacyAdmin: drugs{}})
	return g, g.Public(":8080"), b
}

func send(h *server.Hertz, method, path, token, body string) *ut.ResponseRecorder {
	return ut.PerformRequest(h.Engine, method, path, &ut.Body{Body: strings.NewReader(body), Len: len(body)}, ut.Header{Key: "Authorization", Value: "Bearer " + token}, ut.Header{Key: "X-Request-ID", Value: "req1"})
}

func field(t *testing.T, r *ut.ResponseRecorder, key string) string {
	// Auth responses also contain nested objects and booleans.
	var body struct{ Data map[string]json.RawMessage }
	if err := json.Unmarshal(r.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	var v string
	if err := json.Unmarshal(body.Data[key], &v); err != nil {
		t.Fatal(r.Body.String(), err)
	}
	return v
}

func TestRolesRoutesAndBulkhead(t *testing.T) {
	g, h, b := setup(t)
	a := g.Admin(":8090")
	p := field(t, send(h, "POST", "/v1/auth/patient/login", "", "{}"), "patient_token")
	d := field(t, send(h, "POST", "/v1/auth/doctor/login", "", "{}"), "doctor_token")
	for _, tc := range []struct {
		h                   *server.Hertz
		method, path, token string
		want                int
		wantChallenge       bool
	}{
		{h, "GET", "/v1/doctor/sessions", p, 401, true},
		{h, "GET", "/v1/doctor/sessions", d, 200, false},
		{h, "GET", "/v1/doctor/patients/P1/sessions/S1", d, 401, false},
		{h, "GET", "/v1/billing/account", d, 401, true},
		{h, "GET", "/v1/billing/account", p + "bad", 401, true},
		{a, "POST", "/admin/cache/warmup", p, 401, true},
		{a, "POST", "/admin/cache/warmup", "ops", 200, false},
		{h, "POST", "/admin/cache/warmup", "ops", 404, false},
		{a, "GET", "/v1/billing/account", p, 404, false},
	} {
		r := send(tc.h, tc.method, tc.path, tc.token, "")
		if r.Code != tc.want {
			t.Errorf("%s %d %s", tc.path, r.Code, r.Body)
		}
		gotChallenge := string(r.Header().Peek("WWW-Authenticate")) == "Bearer"
		if gotChallenge != tc.wantChallenge {
			t.Errorf("%s WWW-Authenticate=%q wantChallenge=%v", tc.path, r.Header().Peek("WWW-Authenticate"), tc.wantChallenge)
		}
	}
	const path = "/v1/consult/sessions/S1/chat"
	r := send(h, "POST", path, p, `{"session_id":"S2","patient_id":"P2","message":"hi"}`)
	if r.Code != 503 || !strings.Contains(r.Body.String(), "S_BUSY") || strings.Contains(r.Body.String(), `"base"`) {
		t.Fatal(r.Body)
	}
	r = send(h, "POST", "/v1/billing/orders/O1/pay", p, `{"order_no":"bad","patient_id":"bad"}`)
	if r.Code != 409 || !strings.Contains(r.Body.String(), "9007199254740993") {
		t.Fatal(r.Body)
	}
	for range cap(g.slow) {
		g.slow <- struct{}{}
	}
	for _, endpoint := range []string{path, "/v1/consult/sessions", "/v1/consult/triage", "/v1/consult/sessions/S1/exam-results"} {
		r = send(h, "POST", endpoint, p, "{}")
		if r.Code != 429 || len(r.Header().Peek("Retry-After")) == 0 {
			t.Fatalf("%s: %s", endpoint, r.Body)
		}
	}
	if r = send(h, "GET", "/v1/billing/account", p, ""); r.Code != 200 || b.calls != 2 {
		t.Fatal(r.Body, b.calls)
	}
	if r = send(h, "POST", path, p, strings.Repeat("x", 65537)); r.Code != 400 {
		t.Fatal(r.Body)
	}
}

func TestMediaOwnership(t *testing.T) {
	g, h, _ := setup(t)
	p, _ := g.sign(rolePatient, "P1")
	other, _ := g.sign(rolePatient, "P2")
	upload := func(content string) *ut.ResponseRecorder {
		var b bytes.Buffer
		w := multipart.NewWriter(&b)
		f, _ := w.CreateFormFile("file", "scan.png")
		f.Write([]byte(content))
		w.Close()
		return ut.PerformRequest(h.Engine, "POST", "/v1/media/images", &ut.Body{Body: &b, Len: b.Len()}, ut.Header{Key: "Authorization", Value: "Bearer " + p}, ut.Header{Key: "Content-Type", Value: w.FormDataContentType()})
	}
	if r := upload("fake"); r.Code != 400 {
		t.Fatal(r.Body)
	}
	const png = "\x89PNG\r\n\x1a\nimage"
	id := field(t, upload(png), "media_id")
	path := "/v1/media/images/" + id
	if r := send(h, "GET", path, p, ""); r.Body.String() != png {
		t.Fatal(r.Body)
	}
	if r := send(h, "GET", path, other, ""); r.Code != 401 {
		t.Fatal(r.Body)
	}
	dOther, _ := g.sign(roleDoctor, "D2")
	if r := send(h, "GET", path, dOther, ""); r.Code != 401 {
		t.Fatal(r.Body)
	}
	activeClients := g.clients
	activeClients.Consult = consultations{t: t, sessions: []*consult.DoctorSessionBrief{{SessionId: "S1", PatientId: "P1"}}}
	gActive := New(config.GatewayConfig{MediaDir: g.dir, JWTSecret: "testing", AdminToken: "ops"}, activeClients)
	dActive, _ := gActive.sign(roleDoctor, "D1")
	if r := send(gActive.Public(":8080"), "GET", path, dActive, ""); r.Code != 200 || r.Body.String() != png {
		t.Fatal(r.Code, r.Body)
	}
	if r := send(h, "POST", "/v1/consult/sessions/S1/chat", other, `{"media_ids":["`+id+`"]}`); r.Code != 401 {
		t.Fatal(r.Body)
	}
	typ, data, err := (store.Media{Dir: g.dir}).LoadImage(t.Context(), id)
	if err != nil || typ != "image/png" || string(data) != png {
		t.Fatal(typ, err)
	}
}

func TestExplicitZeroAndLimits(t *testing.T) {
	for _, body := range []string{"{}", `{"amount_cents":null}`} {
		if requireJSONFields([]byte(body), "amount_cents") {
			t.Fatal(body)
		}
	}
	if !requireJSONFields([]byte(`{"amount_cents":0}`), "amount_cents") {
		t.Fatal("explicit zero rejected")
	}
	g, _, _ := setup(t)
	for range 10 {
		if ok, _ := g.allow("P1"); !ok {
			t.Fatal("early limit")
		}
	}
	ok1, retryAfter := g.allow("P1")
	ok2, _ := g.allow("P2")
	if ok1 || !ok2 || retryAfter == "" {
		t.Fatalf("bucket isolation or retry-after failed: ok1=%v ok2=%v retryAfter=%q", ok1, ok2, retryAfter)
	}
	g.secret = nil
	if _, err := g.sign(rolePatient, "P"); err == nil {
		t.Fatal("empty signing secret accepted")
	}
}
