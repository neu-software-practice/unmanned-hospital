package gateway

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/cloudwego/kitex/client/callopt"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type settlementBilling struct {
	orderListClient
	creates int
}

func (b *settlementBilling) CreateAndSettleOrder(_ context.Context, req *billing.CreateAndSettleOrderReq, _ ...callopt.Option) (*billing.OrderResp, error) {
	b.creates++
	if req.PatientId != "P1" || len(req.Items) != 1 || req.Items[0].DrugId != 1 || req.Items[0].Boxes != 2 {
		return nil, errno.ErrInvalidParam
	}
	o := &billing.OrderResp{Base: errno.OkBaseResp(), OrderNo: "ORD_TEST", Status: "PAID", SessionId: req.SessionId,
		PrescriptionId: req.PrescriptionId, Items: req.ItemDetails, TotalAmountCents: req.TotalAmountCents}
	b.result = &billing.ListOrdersResp{Base: errno.OkBaseResp(), Total: 1, PrescriptionFilterApplied: true, Orders: []*billing.OrderSummary{{
		OrderNo: o.OrderNo, SessionId: o.SessionId, PrescriptionId: o.PrescriptionId,
		Items: o.Items, TotalAmountCents: o.TotalAmountCents, Status: o.Status,
	}}}
	return o, nil
}

func TestRecoverLostSettlementAck(t *testing.T) {
	acks := make(chan receipt, 2)
	var lease int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.Header.Get("X-Triage-Token") != "test" || r.Header.Get("X-Request-ID") == "" {
			t.Error("missing internal credentials")
		}
		switch r.URL.Path {
		case "/internal/outpatient/claim":
			lease++
			key := []string{"first", "second"}[lease-1]
			_, _ = io.WriteString(w, `{"code":0,"msg":"ok","data":{"task":{"encounter_id":"ENC_1","patient_id":"P1","prescription_id":"RX_1","lease_id":"`+key+`","total_amount_cents":3600,"items":[{"drug_id":1,"drug_name":"阿莫西林胶囊","spec":"药房规格","boxes":2,"unit_price_cents":1800,"dosage":"测试用量","frequency":"测试频次","duration":"测试疗程"}]}}}`)
		case "/internal/outpatient/ack":
			var a receipt
			if err := json.NewDecoder(r.Body).Decode(&a); err != nil {
				t.Error(err)
			}
			acks <- a
			if a.LeaseID == "first" {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			_, _ = io.WriteString(w, `{"code":0,"msg":"ok","data":{}}`)
		default:
			t.Errorf("unexpected %s", r.URL.Path)
		}
	}))
	defer srv.Close()
	g, _, _ := setupWithConfig(t, config.GatewayConfig{JWTSecret: "test", TriageHTTPURL: srv.URL, TriageInternalToken: "test"})
	pay := &settlementBilling{}
	pay.result = &billing.ListOrdersResp{Base: errno.OkBaseResp(), PrescriptionFilterApplied: true}
	stock := &signingPharmacy{stock: 2}
	g.clients.Record = &signingProfile{patientID: "P1"}
	g.clients.Pharmacy = stock
	g.clients.Billing, g.clients.BillingPay = pay, pay
	if ok, s := g.deliverPrescription(t.Context()); !ok || s.Code == 0 || pay.creates != 1 {
		t.Fatalf("expected lost ack after charge: %v %v", ok, s)
	}
	stock.stock = 0
	pay.result.Orders[0].Status = "REFUNDED"
	if ok, s := g.deliverPrescription(t.Context()); !ok || s.Code != 0 || pay.creates != 1 || stock.reads != 1 {
		t.Fatalf("delivery replay: %v %v", ok, s)
	}
	for _, query := range pay.calls {
		if query.PrescriptionId != "RX_1" || query.SessionId != "ENC_1" || query.PatientId != "P1" {
			t.Fatalf("a reissued prescription must not match an older order: %v", query)
		}
	}
	for _, key := range []string{"first", "second"} {
		if got := <-acks; got != (receipt{ID: "RX_1", LeaseID: key, Status: "ORDERED", OrderNo: "ORD_TEST"}) {
			t.Fatal(got)
		}
	}
}

func TestSettlementDoesNotChargeOnFailedRevalidation(t *testing.T) {
	task := &settlementTask{EncounterID: "ENC_1", PatientID: "P1", signedPrescription: signedPrescription{
		ID: "RX_1", Total: 1800, Items: []*billing.OrderItem{{DrugId: 1, DrugName: "阿莫西林胶囊", Spec: "药房规格", Boxes: 1, UnitPriceCents: 1800, Dosage: "测试", Frequency: "测试", Duration: "测试"}},
	}}
	pay := &settlementBilling{}
	pay.result = &billing.ListOrdersResp{Base: errno.OkBaseResp(), PrescriptionFilterApplied: true}
	g := &Gateway{clients: Clients{Billing: pay, BillingPay: pay, Record: &signingProfile{patientID: "P1", allergies: []string{"青霉素"}}, Pharmacy: &signingPharmacy{stock: 10}}}
	if got := g.settle(t.Context(), task); got.Status != "FAILED" || got.Message == "" || pay.creates != 0 {
		t.Fatal(got)
	}
	pay.err = context.DeadlineExceeded
	if got := g.settle(t.Context(), task); got.Status != "RETRY" || pay.creates != 0 {
		t.Fatal(got)
	}
}

func TestSettlementRequiresPrescriptionAwareBilling(t *testing.T) {
	pay := &settlementBilling{}
	pay.result = &billing.ListOrdersResp{Base: errno.OkBaseResp()}
	g := &Gateway{clients: Clients{Billing: pay, BillingPay: pay}}
	for _, rows := range [][]*billing.OrderSummary{nil, {{OrderNo: "ORD_OTHER"}}} {
		pay.result.Orders = rows
		got := g.settle(t.Context(), &settlementTask{EncounterID: "ENC_1", PatientID: "P1", signedPrescription: signedPrescription{ID: "RX_1"}})
		if got.Status != "RETRY" || pay.creates != 0 {
			t.Fatal(got)
		}
	}
}
