package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/cloudwego/kitex/client/callopt"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing/billingservice"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type orderListClient struct {
	billingservice.Client
	calls  []*billing.ListOrdersReq
	result *billing.ListOrdersResp
	err    error
}

func (b *orderListClient) ListOrders(_ context.Context, q *billing.ListOrdersReq, _ ...callopt.Option) (*billing.ListOrdersResp, error) {
	b.calls = append(b.calls, q)
	return b.result, b.err
}

func TestListOrdersPatientScopeAndPublicResponse(t *testing.T) {
	g, h, _ := setup(t)
	patient, _ := g.sign(rolePatient, "P1")
	client := &orderListClient{result: &billing.ListOrdersResp{
		Base: errno.OkBaseResp(), Total: 12,
		Orders: []*billing.OrderSummary{{
			OrderNo: "ORD_1", SessionId: "ENC_1", Source: "OUTPATIENT",
			TotalAmountCents: 9007199254740993, Items: []*billing.OrderItem{{DrugId: 7, Boxes: 2, DrugName: "测试药品"}},
		}},
	}}
	g.clients.Billing = client
	r := send(h, "GET", "/v1/billing/orders?patient_id=P2&session_id=ENC_1&limit=1&offset=11&category=pickup", patient, "")
	expected := billing.ListOrdersReq{PatientId: "P1", SessionId: "ENC_1", Limit: 1, Offset: 11, Category: "pickup"}
	if len(client.calls) != 1 || *client.calls[0] != expected {
		t.Fatalf("unexpected request %v", client.calls)
	}
	var response struct{ Data billing.ListOrdersResp }
	if r.Code != 200 || bytes.Contains(r.Body.Bytes(), []byte(`"base"`)) || json.Unmarshal(r.Body.Bytes(), &response) != nil || response.Data.Total != 12 || len(response.Data.Orders) != 1 {
		t.Fatal(r.Body)
	}
	got := response.Data.Orders[0]
	if got.OrderNo != "ORD_1" || got.Source != "OUTPATIENT" || got.TotalAmountCents != 9007199254740993 || len(got.Items) != 1 || got.Items[0].DrugName != "测试药品" {
		t.Fatal(got)
	}
	client.result = &billing.ListOrdersResp{Base: errno.OkBaseResp()}
	r = send(h, "GET", "/v1/billing/orders?session_id=SES_online", patient, "")
	if r.Code != 200 || len(client.calls) != 2 || client.calls[1].SessionId != "SES_online" || !bytes.Contains(r.Body.Bytes(), []byte(`"orders":[]`)) {
		t.Fatal(r.Body)
	}
}

func TestListOrdersForwardsCategoryWhitelist(t *testing.T) {
	g, h, _ := setup(t)
	patient, _ := g.sign(rolePatient, "P1")
	client := &orderListClient{result: &billing.ListOrdersResp{Base: errno.OkBaseResp()}}
	g.clients.Billing = client
	for _, category := range []string{"", "unpaid", "paid", "pickup", "refunded"} {
		path := "/v1/billing/orders"
		if category != "" {
			path += "?category=" + category
		}
		if r := send(h, "GET", path, patient, ""); r.Code != 200 {
			t.Fatal(category, r.Body)
		}
		if got := client.calls[len(client.calls)-1].Category; got != category {
			t.Fatalf("category %q forwarded as %q", category, got)
		}
	}
}

func TestListOrdersRejectsInvalidQueriesAndRoles(t *testing.T) {
	g, h, _ := setup(t)
	patient, _ := g.sign(rolePatient, "P1")
	doctor, _ := g.sign(roleDoctor, "D1")
	client := new(orderListClient)
	g.clients.Billing = client
	const path = "/v1/billing/orders"
	if r := send(h, "GET", path, doctor, ""); r.Code != 401 {
		t.Fatal(r.Body)
	}
	for _, query := range []string{"limit=-1", "limit=101", "offset=x", "offset=2147483648", "session_id=APPT_1", "session_id=SES_/1", "session_id=ENC_" + strings.Repeat("a", 61), "category=all", "category=PAID", "category=pickup%20"} {
		if r := send(h, "GET", path+"?"+query, patient, ""); r.Code != 400 {
			t.Fatal(query, r.Body)
		}
	}
	if len(client.calls) > 0 {
		t.Fatal("rejected requests reached billing")
	}
}

func TestListOrdersHandlesBillingErrors(t *testing.T) {
	g, h, _ := setup(t)
	patient, _ := g.sign(rolePatient, "P1")
	client := &orderListClient{result: &billing.ListOrdersResp{Base: errno.ToBaseResp(errno.ErrInvalidParam), Total: 10}}
	g.clients.Billing = client
	const path = "/v1/billing/orders"
	if r := send(h, "GET", path, patient, ""); r.Code != 400 || !bytes.Contains(r.Body.Bytes(), []byte(`"data":null`)) || len(client.calls) != 1 {
		t.Fatal(r.Body)
	}
	client.result = nil
	client.err = context.DeadlineExceeded
	if r := send(h, "GET", path, patient, ""); r.Code != 504 || len(client.calls) != 3 {
		t.Fatal(r.Body)
	}
}
