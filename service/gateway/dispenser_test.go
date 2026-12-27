package gateway

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cloudwego/kitex/client/callopt"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing/billingservice"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy/pharmacyservice"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type pickupTerminal struct {
	pharmacyservice.Client
	calls  []pharmacy.RedeemPickupReq
	result pharmacy.RedeemPickupResp
}

func (p *pickupTerminal) RedeemPickup(_ context.Context, q *pharmacy.RedeemPickupReq, _ ...callopt.Option) (*pharmacy.RedeemPickupResp, error) {
	p.calls = append(p.calls, *q)
	res := p.result
	return &res, nil
}

type billingPickupSyncClient struct {
	billingservice.Client
	mu      sync.Mutex
	calls   []billing.MarkOrderPickedUpReq
	started chan struct{}
	release chan struct{}
}

func (b *billingPickupSyncClient) MarkOrderPickedUp(ctx context.Context, q *billing.MarkOrderPickedUpReq, _ ...callopt.Option) (*billing.OrderResp, error) {
	if b.started != nil {
		select {
		case b.started <- struct{}{}:
		default:
		}
	}
	if b.release != nil {
		select {
		case <-b.release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	b.mu.Lock()
	b.calls = append(b.calls, *q)
	b.mu.Unlock()
	return &billing.OrderResp{Base: errno.OkBaseResp(), OrderNo: q.OrderNo, Status: "PICKED_UP"}, nil
}

func (b *billingPickupSyncClient) markedOrders() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]string, 0, len(b.calls))
	for _, c := range b.calls {
		out = append(out, c.OrderNo)
	}
	return out
}

func TestDispenserCredentialAndReceipt(t *testing.T) {
	const code = `{"pickup_code":"PICK-ABC123"}`
	const secret = "test-terminal"
	const root = "/v1/dispenser"
	cfg := config.GatewayConfig{JWTSecret: "jwt", AdminToken: "admin", RateLimitBurst: 40}
	g, disabled, _ := setupWithConfig(t, cfg)
	if got := send(disabled, "GET", root+"/status", secret, ""); got.Code != 404 {
		t.Fatal(got.Code)
	}
	g.dispenserToken = secret
	service := &pickupTerminal{result: pharmacy.RedeemPickupResp{
		Base:    errno.OkBaseResp(),
		Status:  "READY",
		OrderNo: "ORD_1",
		Items:   []*pharmacy.PickupItem{{DrugId: 7, DrugName: "演示药品", Spec: "一盒", Boxes: 2}},
	}}
	billingSync := &billingPickupSyncClient{}
	g.clients.Pharmacy = service
	g.clients.Billing = billingSync
	h := g.Public(":8081")
	p, _ := g.sign(rolePatient, "P1")
	d, _ := g.sign(roleDoctor, "DOC_A")
	for _, token := range []string{"", "wrong", "admin", p, d} {
		if got := send(h, "POST", root+"/confirm", token, code); got.Code != 401 {
			t.Fatal(got.Code)
		}
	}
	if got := send(h, "GET", root+"/status", secret, ""); got.Code != 200 || !strings.Contains(got.Body.String(), `"enabled":true`) {
		t.Fatal(got.Body)
	}
	for _, body := range []string{`{}`, `{"pickup_code":"PICK-ABCD"}`, `{"pickup_code":"PICK-ABC123","confirm":"true"}`, `{"pickup_code":"PICK-ABC123","order_no":"ORD_2"}`} {
		if got := send(h, "POST", root+"/preview", secret, body); got.Code != 400 {
			t.Fatal(got.Code)
		}
	}
	if len(service.calls) != 0 {
		t.Fatal("invalid terminal request reached pharmacy")
	}
	steps := []struct {
		action         string
		pharmacyStatus string
		newlyPicked    bool
		wantStatus     string
		wantSyncCount  int
	}{
		{action: "preview", pharmacyStatus: "READY", newlyPicked: false, wantStatus: "PAID", wantSyncCount: 0},
		{action: "confirm", pharmacyStatus: "PICKED_UP", newlyPicked: true, wantStatus: "PICKED_UP", wantSyncCount: 1},
		{action: "preview", pharmacyStatus: "PICKED_UP", newlyPicked: false, wantStatus: "PICKED_UP", wantSyncCount: 1},
	}
	for _, step := range steps {
		service.result.Status = step.pharmacyStatus
		service.result.NewlyPicked_ = step.newlyPicked
		got := send(h, "POST", root+"/"+step.action, secret, code)
		if got.Code != 200 || field(t, got, "status") != step.wantStatus || !strings.Contains(got.Body.String(), "演示药品") || got.Header().Get("Cache-Control") != "no-store" {
			t.Fatal(got.Code, got.Body.String())
		}
		if strings.Contains(got.Body.String(), "drug_id") || strings.Contains(got.Body.String(), "PICK-ABC123") || strings.Contains(got.Body.String(), "ORD_1") || strings.Contains(got.Body.String(), "order_no") {
			t.Fatal("private order fields exposed:", got.Body.String())
		}
		if last := service.calls[len(service.calls)-1]; last.PickupCode != "PICK-ABC123" || last.Confirm != (step.action == "confirm") {
			t.Fatal(last)
		}
		g.WaitAsync()
		if synced := billingSync.markedOrders(); len(synced) != step.wantSyncCount || (step.wantSyncCount > 0 && synced[0] != "ORD_1") {
			t.Fatalf("step %s: markedOrders=%v want count=%d", step.action, synced, step.wantSyncCount)
		}
	}
	service.result.Base = errno.ToBaseResp(errno.ErrNotFound.WithMsg("private patient detail"))
	if got := send(h, "POST", root+"/confirm", secret, code); got.Code != 404 || strings.Contains(got.Body.String(), "private") {
		t.Fatal(got.Body)
	}
}

func TestDispenserConfirmAsyncBillingSyncNonBlockingAndNilSafe(t *testing.T) {
	const code = `{"pickup_code":"PICK-ABC123"}`
	const secret = "test-terminal"
	g, _, _ := setupWithConfig(t, config.GatewayConfig{JWTSecret: "jwt", AdminToken: "admin", DispenserToken: secret, RateLimitBurst: 40})
	service := &pickupTerminal{result: pharmacy.RedeemPickupResp{
		Base:         errno.OkBaseResp(),
		Status:       "PICKED_UP",
		OrderNo:      "ORD_ASYNC",
		NewlyPicked_: true,
		Items:        []*pharmacy.PickupItem{{DrugId: 7, DrugName: "演示药品", Spec: "一盒", Boxes: 1}},
	}}
	billingSync := &billingPickupSyncClient{
		started: make(chan struct{}, 1),
		release: make(chan struct{}),
	}
	g.clients.Pharmacy = service
	g.clients.Billing = billingSync
	h := g.Public(":8081")

	got := send(h, "POST", "/v1/dispenser/confirm", secret, code)
	if got.Code != 200 || field(t, got, "status") != "PICKED_UP" {
		t.Fatalf("confirm failed: code=%d body=%s", got.Code, got.Body.String())
	}
	// HTTP response returned while MarkOrderPickedUp is still blocked on release.
	select {
	case <-billingSync.started:
	case <-time.After(2 * time.Second):
		t.Fatal("async billing sync did not start")
	}
	if len(billingSync.markedOrders()) != 0 {
		t.Fatal("billing sync should still be waiting on release")
	}
	close(billingSync.release)
	g.WaitAsync()
	if synced := billingSync.markedOrders(); len(synced) != 1 || synced[0] != "ORD_ASYNC" {
		t.Fatalf("unexpected synced orders: %v", synced)
	}

	// Nil billing client must be tolerated gracefully.
	g.clients.Billing = nil
	got = send(h, "POST", "/v1/dispenser/confirm", secret, code)
	if got.Code != 200 || field(t, got, "status") != "PICKED_UP" {
		t.Fatalf("nil billing confirm failed: code=%d body=%s", got.Code, got.Body.String())
	}
	g.WaitAsync()
}

func TestDispenserLimitsInvalidAttempts(t *testing.T) {
	g, _, _ := setupWithConfig(t, config.GatewayConfig{JWTSecret: "jwt", RateLimitBurst: 1, RateLimitRate: 1})
	g.dispenserToken = "kiosk"
	h := g.Public(":8081")
	send(h, "GET", "/v1/dispenser/status", "bad", "")
	if got := send(h, "GET", "/v1/dispenser/status", "kiosk", ""); got.Code != 429 || got.Header().Get("Retry-After") == "" {
		t.Fatal(got.Code)
	}
}
