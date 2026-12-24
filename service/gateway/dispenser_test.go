package gateway

import (
	"context"
	"strings"
	"testing"

	"github.com/cloudwego/kitex/client/callopt"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing/billingservice"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type pickupTerminal struct {
	billingservice.Client
	calls  []billing.RedeemPickupReq
	result billing.RedeemPickupResp
}

func (p *pickupTerminal) RedeemPickup(_ context.Context, q *billing.RedeemPickupReq, _ ...callopt.Option) (*billing.RedeemPickupResp, error) {
	p.calls = append(p.calls, *q)
	return &p.result, nil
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
	service := &pickupTerminal{result: billing.RedeemPickupResp{Base: errno.OkBaseResp(), Status: "PAID", Items: []*billing.PickupItem{{DrugId: 7, DrugName: "演示药品", Spec: "一盒", Boxes: 2}}}}
	g.clients.Billing = service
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
		t.Fatal("invalid terminal request reached billing")
	}
	for _, action := range []string{"preview", "confirm", "preview"} {
		if action == "confirm" {
			service.result.Status = "PICKED_UP"
		}
		got := send(h, "POST", root+"/"+action, secret, code)
		if got.Code != 200 || field(t, got, "status") != service.result.Status || !strings.Contains(got.Body.String(), "演示药品") || got.Header().Get("Cache-Control") != "no-store" {
			t.Fatal(got.Code, got.Body.String())
		}
		if strings.Contains(got.Body.String(), "drug_id") || strings.Contains(got.Body.String(), "PICK-ABC123") {
			t.Fatal("private order fields exposed")
		}
		if last := service.calls[len(service.calls)-1]; last.PickupCode != "PICK-ABC123" || last.Confirm != (action == "confirm") {
			t.Fatal(last)
		}
	}
	service.result.Base = errno.ToBaseResp(errno.ErrNotFound.WithMsg("private patient detail"))
	if got := send(h, "POST", root+"/confirm", secret, code); got.Code != 404 || strings.Contains(got.Body.String(), "private") {
		t.Fatal(got.Body)
	}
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
