package gateway

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/cloudwego/kitex/client/callopt"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type rxBilling struct {
	bills
	order                   billing.OrderResp
	reads, cancels, refunds int
}

func (b *rxBilling) GetOrder(_ context.Context, q *billing.GetOrderReq, _ ...callopt.Option) (*billing.OrderResp, error) {
	b.reads++
	if q.PatientId != "P1" || q.OrderNo != "ORD_1" {
		return nil, errno.ErrUnauthorized
	}
	return &b.order, nil
}
func (b *rxBilling) CancelOrder(_ context.Context, q *billing.CancelOrderReq, _ ...callopt.Option) (*billing.OrderResp, error) {
	b.cancels++
	if q.PatientId != "P1" || q.OrderNo != "ORD_1" {
		return nil, errno.ErrUnauthorized
	}
	b.order.Status = "CANCELLED"
	return &b.order, nil
}
func (b *rxBilling) RefundOrder(_ context.Context, q *billing.RefundOrderReq, _ ...callopt.Option) (*billing.OrderResp, error) {
	b.refunds++
	if q.PatientId != "P1" || q.OrderNo != "ORD_1" || q.Reason != "换药" {
		return nil, errno.ErrInvalidParam
	}
	b.order.Status = "REFUNDED"
	return &b.order, nil
}

const (
	visitPath       = doctorOutpatient + "/encounters/ENC_A"
	visitHeader     = `"doctor_id":"DOC_A","patient_id":"P1","encounter_id":"ENC_A","status":"COMPLETED"`
	rxLine          = `"drug_id":1,"boxes":2,"dosage":"用量","frequency":"频次","duration":"疗程","unit_price_cents":1800`
	linkedRx        = `{"prescription_id":"RX_1","status":"ORDERED","order_no":"ORD_1","total_amount_cents":3600,"items":[{` + rxLine + `,"drug_name":"阿莫西林胶囊","spec":"药房规格"}]}`
	activeVisit     = `{` + visitHeader + `,"version":1,"prescription":` + linkedRx + `}`
	afterWithdrawal = `{` + visitHeader + `,"version":2,"prescription_history":[{"prescription":` + linkedRx + `,"reason":"换药"}]}`
	withdrawBody    = `{"version":1,"prescription_id":"RX_1","reason":"换药"}`
)

// A real terminal order must be observed before a withdrawal is posted to Java.
func TestWithdrawPrescription(t *testing.T) {
	for _, tc := range []struct {
		state, visit, body      string
		httpCode                int
		closeStatus             string
		reads, cancels, refunds int
	}{
		{"UNPAID", activeVisit, withdrawBody, 200, "CANCELLED", 1, 1, 0},
		{"FAILED", activeVisit, withdrawBody, 200, "CANCELLED", 1, 1, 0},
		{"PAID", activeVisit, withdrawBody, 200, "REFUNDED", 1, 0, 1},
		{"REFUNDED", activeVisit, withdrawBody, 200, "REFUNDED", 1, 0, 0},
		{"CANCELLED", activeVisit, withdrawBody, 200, "CANCELLED", 1, 0, 0},
		{"PICKED_UP", activeVisit, withdrawBody, 400, "", 1, 0, 0},
		{"PAYING", activeVisit, withdrawBody, 409, "", 1, 0, 0},
		{"PENDING", strings.Replace(activeVisit, `"ORDERED","order_no":"ORD_1"`, `"PENDING","order_no":null`, 1), withdrawBody, 409, "", 0, 0, 0},
		{"failed without order", strings.Replace(activeVisit, `"ORDERED","order_no":"ORD_1"`, `"FAILED","order_no":null`, 1), withdrawBody, 200, "FAILED", 0, 0, 0},
		{"replay", afterWithdrawal, withdrawBody, 200, "", 0, 0, 0},
		{"wrong doctor", strings.Replace(activeVisit, "DOC_A", "DOC_B", 1), withdrawBody, 401, "", 0, 0, 0},
		{"stale", activeVisit, strings.Replace(withdrawBody, `"version":1`, `"version":0`, 1), 409, "", 0, 0, 0},
		{"changed ID", activeVisit, strings.Replace(withdrawBody, "RX_1", "RX_2", 1), 409, "", 0, 0, 0},
		{"forged state", activeVisit, strings.Replace(withdrawBody, "}", `,"order_status":"CANCELLED"}`, 1), 400, "", 0, 0, 0},
		{"mismatch", activeVisit, withdrawBody, 500, "", 1, 0, 0},
	} {
		t.Run(tc.state, func(t *testing.T) {
			var writes atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == "GET" && r.URL.Path == visitPath {
					_, _ = io.WriteString(w, `{"code":0,"msg":"ok","data":`+tc.visit+`}`)
					return
				}
				writes.Add(1)
				var input withdrawal
				if r.URL.Path != visitPath+"/withdraw" || json.NewDecoder(r.Body).Decode(&input) != nil || input.ID != "RX_1" || input.Version != 1 || input.Reason != "换药" || input.OrderStatus != tc.closeStatus || tc.reads == 1 && input.OrderNo != "ORD_1" {
					t.Errorf("invalid withdrawal %v", input)
				}
				_, _ = io.WriteString(w, `{"code":0,"msg":"ok","data":`+afterWithdrawal+`}`)
			}))
			defer srv.Close()
			g, h, _ := setupWithConfig(t, config.GatewayConfig{JWTSecret: "test", TriageHTTPURL: srv.URL, TriageInternalToken: "internal"})
			b := rxBillingFixture(t, tc.state)
			if tc.state == "mismatch" {
				b.order.PrescriptionId = "RX_2"
			}
			g.clients.Billing, g.clients.BillingPay = b, b
			doctor, _ := g.sign(roleDoctor, "DOC_A")
			res := send(h, "POST", visitPath+"/withdraw", doctor, tc.body)
			if res.Code != tc.httpCode || b.reads != tc.reads || b.cancels != tc.cancels || b.refunds != tc.refunds || (writes.Load() == 1) != (tc.httpCode == 200) {
				t.Fatalf("got %d %s reads=%d cancellations=%d refunds=%d writes=%d", res.Code, res.Body.String(), b.reads, b.cancels, b.refunds, writes.Load())
			}
		})
	}
}

func rxBillingFixture(t *testing.T, state string) *rxBilling {
	t.Helper()
	b := &rxBilling{}
	if err := json.Unmarshal([]byte(linkedRx), &b.order); err != nil {
		t.Fatal(err)
	}
	b.order.SessionId, b.order.Status, b.order.PickupCode = "ENC_A", state, "SECRET"
	b.order.Base = errno.OkBaseResp()
	return b
}

func TestDoctorOrderStatusIsScopedAndMinimal(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RequestURI() != visitPath {
			t.Errorf("unexpected request %s", r.URL)
		}
		_, _ = io.WriteString(w, `{"code":0,"msg":"ok","data":`+activeVisit+`}`)
	}))
	defer srv.Close()
	g, h, _ := setupWithConfig(t, config.GatewayConfig{JWTSecret: "test", TriageHTTPURL: srv.URL, TriageInternalToken: "internal"})
	g.clients.Billing = rxBillingFixture(t, "PAID")
	doctor, _ := g.sign(roleDoctor, "DOC_A")
	res := send(h, "GET", visitPath+"/order-status?order_no=ORD_FORGED&patient_id=P2", doctor, "")
	var result struct{ Data map[string]any }
	if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &result) != nil || len(result.Data) != 4 || result.Data["order_status"] != "PAID" || result.Data["order_no"] != "ORD_1" || strings.Contains(res.Body.String(), "SECRET") {
		t.Fatal(res.Code, res.Body.String())
	}
}

func TestReissuePrescription(t *testing.T) {
	const request = `{"version":2,"rx_items":[{` + rxLine + `}]}`
	replay := strings.Replace(afterWithdrawal, `"version":2`, `"version":3,"prescription":`+strings.Replace(linkedRx, "RX_1", "RX_2", 1), 1)
	for _, tc := range []struct {
		name, visit, body string
		code, reads       int
	}{
		{"new", afterWithdrawal, request, 200, 1},
		{"replay", replay, request, 200, 0},
		{"changed replay", replay, strings.Replace(request, "疗程", "不同疗程", 1), 409, 0},
		{"stale", afterWithdrawal, strings.Replace(request, `"version":2`, `"version":1`, 1), 409, 0},
		{"still active", activeVisit, request, 409, 0},
		{"wrong doctor", strings.Replace(afterWithdrawal, "DOC_A", "DOC_B", 1), request, 401, 0},
		{"price change", afterWithdrawal, strings.Replace(request, "1800", "1700", 1), 400, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var writes atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == "GET" && r.URL.Path == visitPath {
					_, _ = io.WriteString(w, `{"code":0,"msg":"ok","data":`+tc.visit+`}`)
					return
				}
				writes.Add(1)
				var input struct {
					Version      int64              `json:"version"`
					Prescription signedPrescription `json:"prescription"`
				}
				if r.URL.Path != visitPath+"/reissue" || json.NewDecoder(r.Body).Decode(&input) != nil || input.Version != 2 || input.Prescription.ID == "RX_1" || !strings.HasPrefix(input.Prescription.ID, "RX_") || input.Prescription.Total != 3600 || len(input.Prescription.Items) != 1 || input.Prescription.Items[0].DrugName != "阿莫西林胶囊" {
					t.Errorf("invalid reissue %v", input)
				}
				_, _ = io.WriteString(w, `{"code":0,"msg":"ok","data":`+replay+`}`)
			}))
			defer srv.Close()
			g, h, _ := setupWithConfig(t, config.GatewayConfig{JWTSecret: "test", TriageHTTPURL: srv.URL, TriageInternalToken: "internal"})
			pharm := &signingPharmacy{stock: 2}
			g.clients.Record, g.clients.Pharmacy = &signingProfile{patientID: "P1"}, pharm
			doctor, _ := g.sign(roleDoctor, "DOC_A")
			res := send(h, "POST", visitPath+"/reissue", doctor, tc.body)
			if res.Code != tc.code || pharm.reads != tc.reads || (writes.Load() == 1) != (tc.code == 200) {
				t.Fatalf("got %d %s reads=%d writes=%d", res.Code, res.Body.String(), pharm.reads, writes.Load())
			}
		})
	}
}
