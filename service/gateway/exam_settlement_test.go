package gateway

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cloudwego/kitex/client/callopt"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing/billingservice"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func jsonHTTP(body string) *http.Response {
	return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}

type examBillingClient struct {
	billingservice.Client
	createReq, getReq, payReq, cancelReq, refundReq any
	createRes, getRes, payRes, cancelRes, refundRes *billing.OrderResp
	createErr, getErr, payErr, cancelErr, refundErr error
}

func (b *examBillingClient) CreateAndSettleOrder(_ context.Context, q *billing.CreateAndSettleOrderReq, _ ...callopt.Option) (*billing.OrderResp, error) {
	b.createReq = q
	return b.createRes, b.createErr
}

func (b *examBillingClient) GetOrder(_ context.Context, q *billing.GetOrderReq, _ ...callopt.Option) (*billing.OrderResp, error) {
	b.getReq = q
	return b.getRes, b.getErr
}

func (b *examBillingClient) PayOrder(_ context.Context, q *billing.PayOrderReq, _ ...callopt.Option) (*billing.OrderResp, error) {
	b.payReq = q
	return b.payRes, b.payErr
}

func (b *examBillingClient) CancelOrder(_ context.Context, q *billing.CancelOrderReq, _ ...callopt.Option) (*billing.OrderResp, error) {
	b.cancelReq = q
	return b.cancelRes, b.cancelErr
}

func (b *examBillingClient) RefundOrder(_ context.Context, q *billing.RefundOrderReq, _ ...callopt.Option) (*billing.OrderResp, error) {
	b.refundReq = q
	return b.refundRes, b.refundErr
}

func examOrderFixture(status string) *billing.OrderResp {
	return &billing.OrderResp{
		Base: errno.OkBaseResp(), OrderNo: "ORD_1", OrderType: "EXAMINATION", ExamId: "EXAM_1", ExamName: "胸部CT",
		SessionId: "ENC_1", TotalAmountCents: 12000, Status: status, Items: []*billing.OrderItem{},
	}
}

func examGateway(t *testing.T, transport http.RoundTripper) (*Gateway, *examBillingClient) {
	t.Helper()
	g, _, _ := setupWithConfig(t, config.GatewayConfig{JWTSecret: "test", TriageHTTPURL: "http://triage.internal", TriageInternalToken: "internal"})
	g.triage.http = &http.Client{Transport: transport}
	b := &examBillingClient{}
	g.clients.Billing, g.clients.BillingPay = b, b
	return g, b
}

func TestExamSettlementCreatesBillingOrderAndAcks(t *testing.T) {
	var ack examAck
	var claimBody map[string]any
	g, b := examGateway(t, roundTripFunc(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/internal/outpatient/exams/claim":
			if err := json.NewDecoder(r.Body).Decode(&claimBody); err != nil {
				t.Error(err)
			}
			return jsonHTTP(`{"code":0,"msg":"ok","data":{"task":{"exam_id":"EXAM_1","patient_id":"P1","encounter_id":"ENC_1","lease_id":"L1","order_no":"","name":"胸部CT","price_cents":12000,"action":"SYNC"}}}`), nil
		case "/internal/outpatient/exams/ack":
			if err := json.NewDecoder(r.Body).Decode(&ack); err != nil {
				t.Error(err)
			}
			return jsonHTTP(`{"code":0,"msg":"ok","data":{}}`), nil
		default:
			t.Errorf("unexpected upstream path %s", r.URL.Path)
			return nil, nil
		}
	}))
	b.createRes = examOrderFixture("UNPAID")
	claimed, status := g.deliverExam(t.Context())
	if !claimed || status.Code != 0 || len(claimBody) != 0 {
		t.Fatalf("claim: %v %v %v", claimed, status, claimBody)
	}
	req := b.createReq.(*billing.CreateAndSettleOrderReq)
	if req.PrescriptionId != "" || req.SessionId != "ENC_1" || req.PatientId != "P1" || req.ExamId != "EXAM_1" ||
		req.ExamName != "胸部CT" || req.TotalAmountCents != 12000 || req.OrderType != "EXAMINATION" || len(req.Items) != 0 || req.ItemDetails != nil {
		t.Fatalf("invalid exam create request: %+v", req)
	}
	if !req.DisableAutoDeduct {
		t.Fatal("backfilled historical exam must not auto-deduct")
	}
	if ack.ExamID != "EXAM_1" || ack.LeaseID != "L1" || ack.OrderNo != "ORD_1" || ack.Status != "UNPAID" || ack.PaidAtMs != 0 {
		t.Fatalf("invalid ack: %+v", ack)
	}
}

func TestExamSettlementDisablesAutoDeductForNewExam(t *testing.T) {
	g, b := examGateway(t, roundTripFunc(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/internal/outpatient/exams/claim":
			return jsonHTTP(`{"code":0,"msg":"ok","data":{"task":{"exam_id":"EXAM_1","patient_id":"P1","encounter_id":"ENC_1","lease_id":"L1","order_no":"","name":"胸部CT","price_cents":12000,"action":"SYNC","auto_pay_eligible":true}}}`), nil
		case "/internal/outpatient/exams/ack":
			return jsonHTTP(`{"code":0,"msg":"ok","data":{}}`), nil
		default:
			t.Errorf("unexpected upstream path %s", r.URL.Path)
			return nil, nil
		}
	}))
	b.createRes = examOrderFixture("PAID")
	if _, status := g.deliverExam(t.Context()); status.Code != 0 {
		t.Fatalf("deliver: %v", status)
	}
	if req := b.createReq.(*billing.CreateAndSettleOrderReq); !req.DisableAutoDeduct {
		t.Fatalf("new exam must require explicit patient payment: %+v", req)
	}
}

func TestExamSettlementRecoversPayingAndRefundsAndCancels(t *testing.T) {
	for _, tc := range []struct {
		name, action, status            string
		callPay, callRefund, callCancel bool
		want                            string
	}{
		{"paying recovers", examActionSync, "PAYING", true, false, false, "PAID"},
		{"refund continues", examActionRefund, "PAID", false, true, false, "REFUNDED"},
		{"cancel unpaid", examActionCancel, "UNPAID", false, false, true, "CANCELLED"},
		{"cancel paid lands paid", examActionCancel, "PAID", false, false, false, "PAID"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var ack examAck
			g, b := examGateway(t, roundTripFunc(func(r *http.Request) (*http.Response, error) {
				switch r.URL.Path {
				case "/internal/outpatient/exams/claim":
					return jsonHTTP(`{"code":0,"msg":"ok","data":{"task":{"exam_id":"EXAM_1","patient_id":"P1","encounter_id":"ENC_1","lease_id":"L1","order_no":"ORD_1","name":"胸部CT","price_cents":12000,"action":"` + tc.action + `"}}}`), nil
				case "/internal/outpatient/exams/ack":
					_ = json.NewDecoder(r.Body).Decode(&ack)
					return jsonHTTP(`{"code":0,"msg":"ok","data":{}}`), nil
				default:
					t.Errorf("unexpected upstream path %s", r.URL.Path)
					return nil, nil
				}
			}))
			b.getRes = examOrderFixture(tc.status)
			paid := examOrderFixture("PAID")
			paid.PaidAtMs = 123
			b.payRes = paid
			b.refundRes = examOrderFixture("REFUNDED")
			b.cancelRes = examOrderFixture("CANCELLED")
			if _, status := g.deliverExam(t.Context()); status.Code != 0 || ack.Status != tc.want {
				t.Fatalf("ack=%+v status=%v", ack, status)
			}
			if (b.payReq != nil) != tc.callPay || (b.refundReq != nil) != tc.callRefund || (b.cancelReq != nil) != tc.callCancel {
				t.Fatalf("pay=%v refund=%v cancel=%v", b.payReq, b.refundReq, b.cancelReq)
			}
			if tc.callRefund && !b.refundReq.(*billing.RefundOrderReq).ExamRefundAuthorized {
				t.Fatal("background refund must authorize examination refund")
			}
			if tc.callPay && b.payReq.(*billing.PayOrderReq).Channel != "mockpay" {
				t.Fatalf("unexpected recovery channel %+v", b.payReq)
			}
		})
	}
}

func TestPatientRefundStripsAuthorizationAndRequiresExamReservation(t *testing.T) {
	var mu sync.Mutex
	var reserved map[string]string
	var claimBody map[string]string
	var claims int
	g, h, _ := setupWithConfig(t, config.GatewayConfig{JWTSecret: "test", TriageHTTPURL: "http://triage.internal", TriageInternalToken: "internal"})
	g.triage.http = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/internal/outpatient/exams/refund":
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			reserved = body
			mu.Unlock()
			return jsonHTTP(`{"code":0,"msg":"ok","data":{}}`), nil
		case "/internal/outpatient/exams/claim":
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			claims++
			claimBody = body
			mu.Unlock()
			return jsonHTTP(`{"code":0,"msg":"ok","data":{"task":null}}`), nil
		default:
			t.Errorf("unexpected upstream path %s", r.URL.Path)
			return nil, nil
		}
	})}
	b := &examBillingClient{getRes: examOrderFixture("PAID"), refundRes: examOrderFixture("REFUNDED")}
	g.clients.Billing, g.clients.BillingPay = b, b
	patient, _ := g.sign(rolePatient, "P1")
	body := `{"reason":"不做检查了","exam_refund_authorized":true,"ExamRefundAuthorized":true,"examRefundAuthorized":true}`
	res := send(h, "POST", "/v1/billing/orders/ORD_1/refund", patient, body)
	if res.Code != 200 {
		t.Fatal(res.Code, res.Body.String())
	}
	g.WaitAsync()
	getReq := b.getReq.(*billing.GetOrderReq)
	refundReq := b.refundReq.(*billing.RefundOrderReq)
	if getReq.PatientId != "P1" || getReq.OrderNo != "ORD_1" || refundReq.PatientId != "P1" || refundReq.OrderNo != "ORD_1" ||
		refundReq.Reason != "不做检查了" || !refundReq.ExamRefundAuthorized {
		t.Fatalf("unexpected billing calls get=%+v refund=%+v", getReq, refundReq)
	}
	mu.Lock()
	defer mu.Unlock()
	if reserved["exam_id"] != "EXAM_1" || reserved["patient_id"] != "P1" || reserved["order_no"] != "ORD_1" {
		t.Fatalf("unexpected reservation %+v", reserved)
	}
	if claims != 1 || claimBody["exam_id"] != "EXAM_1" || claimBody["patient_id"] != "P1" {
		t.Fatalf("sync was not triggered: %d %+v", claims, claimBody)
	}
}

func TestPatientRefundMedicationDoesNotCallExamReservation(t *testing.T) {
	calls := 0
	g, h, _ := setupWithConfig(t, config.GatewayConfig{JWTSecret: "test", TriageHTTPURL: "http://triage.internal", TriageInternalToken: "internal"})
	g.triage.http = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		return nil, nil
	})}
	order := &billing.OrderResp{Base: errno.OkBaseResp(), OrderNo: "ORD_1", Status: "PAID"}
	b := &examBillingClient{getRes: order, refundRes: order}
	g.clients.Billing, g.clients.BillingPay = b, b
	patient, _ := g.sign(rolePatient, "P1")
	res := send(h, "POST", "/v1/billing/orders/ORD_1/refund", patient, `{"reason":"退药","exam_refund_authorized":true,"ExamRefundAuthorized":true,"examRefundAuthorized":true,"inpatient_refund_authorized":true}`)
	if res.Code != 200 || calls != 0 {
		t.Fatalf("code=%d calls=%d body=%s", res.Code, calls, res.Body.String())
	}
	refundReq := b.refundReq.(*billing.RefundOrderReq)
	if refundReq.ExamRefundAuthorized || refundReq.InpatientRefundAuthorized {
		t.Fatal("patient refund must not forward internal authorization")
	}
}

func TestPatientRefundExamReservationFailureBlocksBillingRefund(t *testing.T) {
	g, h, _ := setupWithConfig(t, config.GatewayConfig{JWTSecret: "test", TriageHTTPURL: "http://triage.internal", TriageInternalToken: "internal"})
	g.triage.http = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return jsonHTTP(`{"code":40901,"msg":"检查已受理","data":null}`), nil
	})}
	b := &examBillingClient{getRes: examOrderFixture("PAID"), refundRes: examOrderFixture("REFUNDED")}
	g.clients.Billing, g.clients.BillingPay = b, b
	patient, _ := g.sign(rolePatient, "P1")
	res := send(h, "POST", "/v1/billing/orders/ORD_1/refund", patient, `{"reason":"不做检查了"}`)
	if res.Code != 409 || b.refundReq != nil {
		t.Fatalf("code=%d refund=%v body=%s", res.Code, b.refundReq, res.Body.String())
	}
}

func TestPatientPayReturnsExamFieldsAndTriggersSync(t *testing.T) {
	var mu sync.Mutex
	var claimBody map[string]string
	g, h, _ := setupWithConfig(t, config.GatewayConfig{JWTSecret: "test", TriageHTTPURL: "http://triage.internal", TriageInternalToken: "internal"})
	g.triage.http = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/internal/outpatient/exams/claim" {
			t.Errorf("unexpected upstream path %s", r.URL.Path)
		}
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		claimBody = body
		mu.Unlock()
		return jsonHTTP(`{"code":0,"msg":"ok","data":{"task":null}}`), nil
	})}
	paid := examOrderFixture("PAID")
	paid.PaidAtMs = 77
	b := &examBillingClient{payRes: paid}
	g.clients.Billing, g.clients.BillingPay = b, b
	patient, _ := g.sign(rolePatient, "P1")
	res := send(h, "POST", "/v1/billing/orders/ORD_1/pay", patient, `{"channel":"mockpay","use_balance":true}`)
	if res.Code != 200 || !strings.Contains(res.Body.String(), `"order_type":"EXAMINATION"`) ||
		!strings.Contains(res.Body.String(), `"exam_id":"EXAM_1"`) || !strings.Contains(res.Body.String(), `"exam_name":"胸部CT"`) {
		t.Fatal(res.Code, res.Body.String())
	}
	g.WaitAsync()
	mu.Lock()
	defer mu.Unlock()
	if claimBody["exam_id"] != "EXAM_1" || claimBody["patient_id"] != "P1" {
		t.Fatalf("unexpected sync claim %+v", claimBody)
	}
}

func TestPatientPayDoesNotBlockOnSlowExamSync(t *testing.T) {
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	var completed atomic.Bool
	g, h, _ := setupWithConfig(t, config.GatewayConfig{JWTSecret: "test", TriageHTTPURL: "http://triage.internal", TriageInternalToken: "internal"})
	g.triage.http = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/internal/outpatient/exams/claim" {
			t.Errorf("unexpected upstream path %s", r.URL.Path)
		}
		select {
		case started <- struct{}{}:
		default:
		}
		select {
		case <-release:
		case <-r.Context().Done():
			return nil, r.Context().Err()
		}
		completed.Store(true)
		return jsonHTTP(`{"code":0,"msg":"ok","data":{"task":null}}`), nil
	})}
	b := &examBillingClient{payRes: examOrderFixture("PAID")}
	g.clients.Billing, g.clients.BillingPay = b, b
	patient, _ := g.sign(rolePatient, "P1")

	start := time.Now()
	res := send(h, "POST", "/v1/billing/orders/ORD_1/pay", patient, `{"channel":"mockpay","use_balance":true}`)
	elapsed := time.Since(start)
	if res.Code != 200 {
		t.Fatalf("pay failed: code=%d body=%s", res.Code, res.Body.String())
	}
	if completed.Load() {
		t.Fatal("exam sync should still be blocked when HTTP pay response returns")
	}
	if elapsed > time.Second {
		t.Fatalf("pay handler blocked on slow exam sync: %v", elapsed)
	}
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("async exam sync never started")
	}
	close(release)
	g.WaitAsync()
	if !completed.Load() {
		t.Fatal("async exam sync did not complete after release")
	}
}

func TestPatientCancelTriggersAsyncExamSync(t *testing.T) {
	var mu sync.Mutex
	var claimBody map[string]string
	g, h, _ := setupWithConfig(t, config.GatewayConfig{JWTSecret: "test", TriageHTTPURL: "http://triage.internal", TriageInternalToken: "internal"})
	g.triage.http = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/internal/outpatient/exams/claim" {
			t.Errorf("unexpected upstream path %s", r.URL.Path)
		}
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		claimBody = body
		mu.Unlock()
		return jsonHTTP(`{"code":0,"msg":"ok","data":{"task":null}}`), nil
	})}
	b := &examBillingClient{cancelRes: examOrderFixture("CANCELLED")}
	g.clients.Billing, g.clients.BillingPay = b, b
	patient, _ := g.sign(rolePatient, "P1")

	res := send(h, "POST", "/v1/billing/orders/ORD_1/cancel", patient, ``)
	if res.Code != 200 {
		t.Fatalf("cancel failed: code=%d body=%s", res.Code, res.Body.String())
	}
	g.WaitAsync()
	mu.Lock()
	defer mu.Unlock()
	if claimBody["exam_id"] != "EXAM_1" || claimBody["patient_id"] != "P1" {
		t.Fatalf("unexpected cancel sync claim %+v", claimBody)
	}
}

func TestAsyncRunnerDropsWhenSaturatedAndRecoversPanic(t *testing.T) {
	// Bare struct literal without New() must work safely.
	bare := &Gateway{}
	var ran atomic.Bool
	bare.enqueueAsync("bare_task", func(ctx context.Context) {
		if _, ok := ctx.Deadline(); !ok {
			t.Error("expected bounded deadline on async context")
		}
		ran.Store(true)
	})
	bare.WaitAsync()
	if !ran.Load() {
		t.Fatal("bare gateway async task did not run")
	}

	// Bounded capacity drops gracefully without blocking and recovers panics.
	g := &Gateway{asyncSem: make(chan struct{}, 1)}
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	var droppedRan atomic.Bool
	g.enqueueAsync("occupy", func(context.Context) {
		started <- struct{}{}
		<-release
	})
	<-started
	g.enqueueAsync("dropped", func(context.Context) {
		droppedRan.Store(true)
	})
	close(release)
	g.WaitAsync()
	if droppedRan.Load() {
		t.Fatal("task should have been dropped when async pool was saturated")
	}

	// Panic inside async task must be recovered and release slot.
	g.enqueueAsync("panicky", func(context.Context) {
		panic("boom")
	})
	g.WaitAsync()
	var afterPanic atomic.Bool
	g.enqueueAsync("after_panic", func(context.Context) {
		afterPanic.Store(true)
	})
	g.WaitAsync()
	if !afterPanic.Load() {
		t.Fatal("async slot was not released after panic")
	}
}

func TestLegacyExamPayUsesBillingAndReturnsExamOrder(t *testing.T) {
	var ack examAck
	var postedPay bool
	g, h, _ := setupWithConfig(t, config.GatewayConfig{JWTSecret: "test", TriageHTTPURL: "http://triage.internal", TriageInternalToken: "internal"})
	g.triage.http = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/internal/outpatient/exams/claim":
			return jsonHTTP(`{"code":0,"msg":"ok","data":{"task":{"exam_id":"EXAM_1","patient_id":"P1","encounter_id":"ENC_1","lease_id":"L1","order_no":"","name":"胸部CT","price_cents":12000,"action":"SYNC"}}}`), nil
		case "/internal/outpatient/exams/ack":
			_ = json.NewDecoder(r.Body).Decode(&ack)
			return jsonHTTP(`{"code":0,"msg":"ok","data":{}}`), nil
		case "/v1/ai-triage/exam-orders/EXAM_1":
			if r.Method != http.MethodGet {
				postedPay = true
			}
			return jsonHTTP(`{"code":0,"msg":"ok","data":{"exam_id":"EXAM_1","order_no":"ORD_1","billing_status":"PAID"}}`), nil
		default:
			t.Errorf("unexpected upstream path %s", r.URL.Path)
			return nil, nil
		}
	})}
	paid := examOrderFixture("PAID")
	b := &examBillingClient{createRes: examOrderFixture("UNPAID"), payRes: paid}
	g.clients.Billing, g.clients.BillingPay = b, b
	patient, _ := g.sign(rolePatient, "P1")
	res := send(h, "POST", "/v1/ai-triage/exam-orders/EXAM_1/pay", patient, `{"channel":"mockpay"}`)
	if res.Code != 200 || postedPay || !strings.Contains(res.Body.String(), `"billing_status":"PAID"`) {
		t.Fatal(res.Code, postedPay, res.Body.String())
	}
	if b.createReq == nil || b.payReq == nil || ack.Status != "PAID" {
		t.Fatalf("create=%v pay=%v ack=%+v", b.createReq, b.payReq, ack)
	}
}

func TestLegacyExamPayReturnsHistoricalPaidWithoutCharging(t *testing.T) {
	g, h, _ := setupWithConfig(t, config.GatewayConfig{JWTSecret: "test", TriageHTTPURL: "http://triage.internal", TriageInternalToken: "internal"})
	g.triage.http = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/internal/outpatient/exams/claim":
			return jsonHTTP(`{"code":0,"msg":"ok","data":{"task":null}}`), nil
		case "/v1/ai-triage/exam-orders/EXAM_1":
			return jsonHTTP(`{"code":0,"msg":"ok","data":{"exam_id":"EXAM_1","order_no":"SIM_1","billing_status":"PAID"}}`), nil
		default:
			t.Errorf("unexpected upstream path %s", r.URL.Path)
			return nil, nil
		}
	})}
	b := &examBillingClient{payRes: examOrderFixture("PAID")}
	g.clients.Billing, g.clients.BillingPay = b, b
	patient, _ := g.sign(rolePatient, "P1")
	res := send(h, "POST", "/v1/ai-triage/exam-orders/EXAM_1/pay", patient, `{}`)
	if res.Code != 200 || b.payReq != nil || b.createReq != nil || !strings.Contains(res.Body.String(), `"SIM_1"`) {
		t.Fatal(res.Code, b.payReq, b.createReq, res.Body.String())
	}
}

func TestDoctorExamCancelTriggersSync(t *testing.T) {
	var ack examAck
	var claimBody map[string]string
	g, h, _ := setupWithConfig(t, config.GatewayConfig{JWTSecret: "test", TriageHTTPURL: "http://triage.internal", TriageInternalToken: "internal"})
	g.triage.http = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/v1/ai-triage/doctor/exam-orders/EXAM_1/cancel":
			if r.Header.Get("X-Doctor-ID") != "DOC_1" {
				t.Errorf("missing doctor identity")
			}
			return jsonHTTP(`{"code":0,"msg":"ok","data":{"exam_id":"EXAM_1","patient_id":"P1","status":"UNPAID"}}`), nil
		case "/v1/ai-triage/exam-orders/EXAM_1":
			return jsonHTTP(`{"code":0,"msg":"ok","data":{"exam_id":"EXAM_1","status":"CANCELLED"}}`), nil
		case "/internal/outpatient/exams/claim":
			_ = json.NewDecoder(r.Body).Decode(&claimBody)
			return jsonHTTP(`{"code":0,"msg":"ok","data":{"task":{"exam_id":"EXAM_1","patient_id":"P1","encounter_id":"ENC_1","lease_id":"L1","order_no":"ORD_1","name":"胸部CT","price_cents":12000,"action":"CANCEL"}}}`), nil
		case "/internal/outpatient/exams/ack":
			_ = json.NewDecoder(r.Body).Decode(&ack)
			return jsonHTTP(`{"code":0,"msg":"ok","data":{}}`), nil
		default:
			t.Errorf("unexpected upstream path %s", r.URL.Path)
			return nil, nil
		}
	})}
	b := &examBillingClient{getRes: examOrderFixture("UNPAID"), cancelRes: examOrderFixture("CANCELLED")}
	g.clients.Billing, g.clients.BillingPay = b, b
	doctor, _ := g.sign(roleDoctor, "DOC_1")
	res := send(h, "POST", "/v1/ai-triage/doctor/exam-orders/EXAM_1/cancel", doctor, `{"reason":"不需要"}`)
	if res.Code != 200 || b.cancelReq == nil || ack.Status != "CANCELLED" || claimBody["doctor_id"] != "DOC_1" {
		t.Fatalf("code=%d cancel=%v ack=%+v claim=%+v body=%s", res.Code, b.cancelReq, ack, claimBody, res.Body.String())
	}
}
