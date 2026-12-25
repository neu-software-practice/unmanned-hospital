package gateway

import (
	"context"
	"strings"
	"testing"

	"github.com/cloudwego/kitex/client/callopt"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type pharmacyDeskClient struct {
	pickupTerminal
	queries []pharmacy.ListPickupQueueReq
}

func (p *pharmacyDeskClient) ListPickupQueue(_ context.Context, req *pharmacy.ListPickupQueueReq, _ ...callopt.Option) (*pharmacy.ListPickupQueueResp, error) {
	p.queries = append(p.queries, *req)
	return &pharmacy.ListPickupQueueResp{Base: errno.OkBaseResp(), Total: 3, Items: []*pharmacy.PickupQueueEntry{
		{OrderNo: "ORD_1", Source: "ONLINE", PaidAtMs: 42, Items: []*pharmacy.DispenseOrderItem{{DrugId: 1, DrugName: "演示药品", Boxes: 2}}},
	}}, nil
}

func TestPharmacyDeskCredentialAndOrderBoundConfirmation(t *testing.T) {
	const path = "/v1/pharmacy"
	const body = `{"order_no":"ORD_1","pickup_code":"PICK-ABC123"}`
	cfg := config.GatewayConfig{JWTSecret: "jwt", AdminToken: "admin", DispenserToken: "dispenser", RateLimitBurst: 40}
	_, disabled, _ := setupWithConfig(t, cfg)
	if got := send(disabled, "GET", path+"/queue", "staff", ""); got.Code != 404 {
		t.Fatal(got.Code)
	}
	cfg.PharmacyToken = "staff"
	g, h, _ := setupWithConfig(t, cfg)
	orders := new(pharmacyDeskClient)
	billingSync := &billingPickupSyncClient{}
	g.clients.Pharmacy = orders
	g.clients.Billing = billingSync
	d, _ := g.sign(roleDoctor, "DOC_1")
	p, _ := g.sign(rolePatient, "P1")
	for _, token := range []string{"", "admin", "dispenser", p, d} {
		if got := send(h, "GET", path+"/queue", token, ""); got.Code != 401 {
			t.Fatal(got.Code)
		}
		if got := send(h, "POST", path+"/confirm", token, body); got.Code != 401 {
			t.Fatal(got.Code)
		}
	}
	for _, query := range []string{"limit=101", "limit=-1", "offset=-1", "offset=abc"} {
		if got := send(h, "GET", path+"/queue?"+query, "staff", ""); got.Code != 400 {
			t.Fatal(query, got.Code)
		}
	}
	for _, input := range []string{`{"pickup_code":"PICK-ABC123"}`, `{"order_no":"ORD_1"}`, `{"order_no":"ORD_1","pickup_code":"PICK-ABC123","confirm":"true"}`} {
		if got := send(h, "POST", path+"/confirm", "staff", input); got.Code != 400 {
			t.Fatal(got.Body)
		}
	}
	if len(orders.calls) != 0 || len(orders.queries) != 0 {
		t.Fatal("invalid input reached pharmacy")
	}
	q := send(h, "GET", path+"/queue?limit=1&offset=2", "staff", "")
	if q.Code != 200 || q.Header().Get("Cache-Control") != "no-store" || len(orders.queries) != 1 || orders.queries[0] != (pharmacy.ListPickupQueueReq{Limit: 1, Offset: 2}) || !strings.Contains(q.Body.String(), `"total":3`) || !strings.Contains(q.Body.String(), `"order_no":"ORD_1"`) {
		t.Fatal(q.Body)
	}
	for _, field := range []string{"patient_id", "pickup_code", "session_id", "prescription_id", "current_balance_cents"} {
		if strings.Contains(q.Body.String(), field) {
			t.Fatal(q.Body)
		}
	}
	orders.result = pharmacy.RedeemPickupResp{
		Base:         errno.OkBaseResp(),
		Status:       "PICKED_UP",
		OrderNo:      "ORD_1",
		NewlyPicked_: true,
		Items:        []*pharmacy.PickupItem{{DrugId: 1, Boxes: 2}},
	}
	got := send(h, "POST", path+"/confirm", "staff", body)
	if got.Code != 200 || len(orders.calls) != 1 || !orders.calls[0].Confirm || orders.calls[0].GetOrderNo() != "ORD_1" || orders.calls[0].PickupCode != "PICK-ABC123" || !strings.Contains(got.Body.String(), `"status":"PICKED_UP"`) || strings.Contains(got.Body.String(), "items") {
		t.Fatal(got.Body)
	}
	g.WaitAsync()
	if synced := billingSync.markedOrders(); len(synced) != 1 || synced[0] != "ORD_1" {
		t.Fatalf("expected async billing pickup sync for ORD_1, got %v", synced)
	}
	for code, status := range map[int]errno.Errno{404: errno.ErrNotFound, 409: errno.ErrSessionBusy} {
		orders.result.Base = errno.ToBaseResp(status.WithMsg("PICK-SECRET"))
		got = send(h, "POST", path+"/confirm", "staff", body)
		if got.Code != code || strings.Contains(got.Body.String(), "PICK-SECRET") {
			t.Fatal(got.Body)
		}
	}
	g.WaitAsync()
	if synced := billingSync.markedOrders(); len(synced) != 1 {
		t.Fatalf("failed confirms must not trigger billing pickup sync, got %v", synced)
	}
}

func TestPharmacyDeskThrottlesInvalidAttempts(t *testing.T) {
	_, h, _ := setupWithConfig(t, config.GatewayConfig{JWTSecret: "jwt", PharmacyToken: "staff", RateLimitRate: 1, RateLimitBurst: 1})
	send(h, "GET", "/v1/pharmacy/queue", "wrong", "")
	r := send(h, "GET", "/v1/pharmacy/queue", "staff", "")
	if r.Code != 429 || r.Header().Get("Retry-After") == "" {
		t.Fatal(r.Code)
	}
}
