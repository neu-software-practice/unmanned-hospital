package gateway

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/kitex/client/callopt"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing/billingservice"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type examCompatBilling struct {
	billingservice.Client
	order                    *billing.OrderResp
	getCalls, payCalls       int
	cancelCalls, refundCalls int
}

func (b *examCompatBilling) GetOrder(context.Context, *billing.GetOrderReq, ...callopt.Option) (*billing.OrderResp, error) {
	b.getCalls++
	if b.order != nil {
		return b.order, nil
	}
	return &billing.OrderResp{Base: errno.OkBaseResp()}, nil
}

func (b *examCompatBilling) PayOrder(context.Context, *billing.PayOrderReq, ...callopt.Option) (*billing.OrderResp, error) {
	b.payCalls++
	return &billing.OrderResp{Base: errno.OkBaseResp(), Status: "PAID"}, nil
}

func (b *examCompatBilling) CancelOrder(_ context.Context, req *billing.CancelOrderReq, _ ...callopt.Option) (*billing.OrderResp, error) {
	b.cancelCalls++
	return &billing.OrderResp{Base: errno.OkBaseResp(), OrderNo: req.OrderNo, Status: "CANCELLED"}, nil
}

func (b *examCompatBilling) RefundOrder(_ context.Context, req *billing.RefundOrderReq, _ ...callopt.Option) (*billing.OrderResp, error) {
	b.refundCalls++
	return &billing.OrderResp{Base: errno.OkBaseResp(), OrderNo: req.OrderNo, Status: "REFUNDING"}, nil
}

func setupExamCompat(t *testing.T, upstream string, billingClient *examCompatBilling) (*Gateway, *server.Hertz) {
	t.Helper()
	g, h, _ := setupWithConfig(t, config.GatewayConfig{
		JWTSecret: "test-only", TriageHTTPURL: upstream, TriageInternalToken: "exam-only",
	})
	if billingClient != nil {
		g.clients.Billing, g.clients.BillingPay = billingClient, billingClient
	}
	return g, h
}

func writeExamUpstream(w http.ResponseWriter, data string) {
	_, _ = io.WriteString(w, `{"code":0,"msg":"ok","data":`+data+`}`)
}

func TestLegacySimPaidUsesReceiptAndClinicalStatus(t *testing.T) {
	for _, tc := range []struct {
		name, receipt, status string
		want                  bool
	}{
		{name: "paid", receipt: "SIM_LEGACY", status: "PAID", want: true},
		{name: "accepted", receipt: "SIM_LEGACY", status: "ACCEPTED", want: true},
		{name: "unpaid", receipt: "SIM_LEGACY", status: "UNPAID", want: false},
		{name: "real order", receipt: "ORD_LEGACY", status: "PAID", want: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := isLegacySimPaid(tc.receipt, tc.status); got != tc.want {
				t.Fatalf("isLegacySimPaid(%q, %q) = %v, want %v", tc.receipt, tc.status, got, tc.want)
			}
		})
	}
}

func TestLegacySimPaymentIsIdempotentWithoutBilling(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/internal/outpatient/exams/claim":
			writeExamUpstream(w, `{"task":null}`)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/ai-triage/exam-orders/EXAM_SIM":
			if r.Header.Get("X-Patient-ID") != "P1" {
				t.Errorf("unexpected patient header %q", r.Header.Get("X-Patient-ID"))
			}
			writeExamUpstream(w, `{"exam_id":"EXAM_SIM","receipt_no":"SIM_LEGACY","status":"PAID"}`)
		default:
			t.Errorf("unexpected upstream request %s %s", r.Method, r.URL.Path)
			http.Error(w, "unexpected", http.StatusNotFound)
		}
	}))
	defer upstream.Close()
	billingClient := &examCompatBilling{}
	g, h := setupExamCompat(t, upstream.URL, billingClient)
	patient, err := g.sign(rolePatient, "P1")
	if err != nil {
		t.Fatal(err)
	}

	response := send(h, http.MethodPost, "/v1/ai-triage/exam-orders/EXAM_SIM/pay", patient, `{}`)
	if response.Code != http.StatusOK || billingClient.payCalls != 0 {
		t.Fatalf("legacy SIM payment returned %d: %s", response.Code, response.Body.String())
	}
}

func TestRefundRejectsInvalidReasonBeforeExamIntent(t *testing.T) {
	var upstreamCalls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		upstreamCalls.Add(1)
		http.Error(w, "unexpected", http.StatusInternalServerError)
	}))
	defer upstream.Close()
	billingClient := &examCompatBilling{}
	g, h := setupExamCompat(t, upstream.URL, billingClient)
	patient, err := g.sign(rolePatient, "P1")
	if err != nil {
		t.Fatal(err)
	}

	response := send(h, http.MethodPost, "/v1/billing/orders/ORD_1/refund", patient, `{"reason":"`+strings.Repeat("退", 256)+`"}`)
	if response.Code != http.StatusBadRequest || billingClient.getCalls != 0 || upstreamCalls.Load() != 0 {
		t.Fatalf("invalid refund returned %d with billing=%d upstream=%d: %s",
			response.Code, billingClient.getCalls, upstreamCalls.Load(), response.Body.String())
	}
}

func TestExamPaymentHandlesRefundAndCancelTasksWithoutRepaying(t *testing.T) {
	for _, tc := range []struct {
		name, action, orderStatus string
	}{
		{name: "refund", action: examActionRefund, orderStatus: "PAID"},
		{name: "cancel", action: examActionCancel, orderStatus: "UNPAID"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var ackCalls atomic.Int32
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/internal/outpatient/exams/claim":
					writeExamUpstream(w, `{"task":{"exam_id":"EXAM_1","patient_id":"P1","encounter_id":"ENC_1",`+
						`"lease_id":"lease-1","order_no":"ORD_1","name":"CT","price_cents":15000,"action":"`+tc.action+`"}}`)
				case "/internal/outpatient/exams/ack":
					ackCalls.Add(1)
					writeExamUpstream(w, `{}`)
				default:
					t.Errorf("unexpected upstream request %s %s", r.Method, r.URL.Path)
					http.Error(w, "unexpected", http.StatusNotFound)
				}
			}))
			defer upstream.Close()
			billingClient := &examCompatBilling{order: &billing.OrderResp{
				Base: errno.OkBaseResp(), OrderNo: "ORD_1", OrderType: examOrderType,
				SessionId: "ENC_1", ExamId: "EXAM_1", ExamName: "CT", TotalAmountCents: 15000,
				Status: tc.orderStatus,
			}}
			g, h := setupExamCompat(t, upstream.URL, billingClient)
			patient, err := g.sign(rolePatient, "P1")
			if err != nil {
				t.Fatal(err)
			}

			response := send(h, http.MethodPost, "/v1/ai-triage/exam-orders/EXAM_1/pay", patient, `{}`)
			if response.Code != http.StatusConflict || billingClient.payCalls != 0 || ackCalls.Load() != 1 {
				t.Fatalf("task payment returned %d with pay=%d ack=%d: %s",
					response.Code, billingClient.payCalls, ackCalls.Load(), response.Body.String())
			}
			if tc.action == examActionRefund && billingClient.refundCalls != 1 ||
				tc.action == examActionCancel && billingClient.cancelCalls != 1 {
				t.Fatalf("task was not handled: cancel=%d refund=%d", billingClient.cancelCalls, billingClient.refundCalls)
			}
		})
	}
}

func TestDoctorExamCancelUsesDoctorPathAndFreshState(t *testing.T) {
	for _, tc := range []struct {
		name     string
		ackOK    bool
		wantCode int
	}{
		{name: "completed", ackOK: true, wantCode: http.StatusOK},
		{name: "still unpaid", ackOK: false, wantCode: http.StatusConflict},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var cancelled atomic.Bool
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.Method == http.MethodPost && r.URL.Path == "/v1/ai-triage/doctor/exam-orders/EXAM_1/cancel":
					if r.Header.Get("X-Doctor-ID") != "D1" {
						t.Errorf("unexpected doctor header %q", r.Header.Get("X-Doctor-ID"))
					}
					writeExamUpstream(w, `{"exam_id":"EXAM_1","patient_id":"P1","status":"UNPAID"}`)
				case r.Method == http.MethodPost && r.URL.Path == "/internal/outpatient/exams/claim":
					writeExamUpstream(w, `{"task":{"exam_id":"EXAM_1","patient_id":"P1","encounter_id":"ENC_1",`+
						`"lease_id":"lease-1","order_no":"ORD_1","name":"CT","price_cents":15000,"action":"CANCEL"}}`)
				case r.Method == http.MethodPost && r.URL.Path == "/internal/outpatient/exams/ack":
					if !tc.ackOK {
						_, _ = io.WriteString(w, `{"code":40901,"msg":"lease stale","data":{}}`)
						return
					}
					cancelled.Store(true)
					writeExamUpstream(w, `{}`)
				case r.Method == http.MethodGet && r.URL.Path == "/v1/ai-triage/exam-orders/EXAM_1":
					status := "UNPAID"
					if cancelled.Load() {
						status = "CANCELLED"
					}
					writeExamUpstream(w, `{"exam_id":"EXAM_1","status":"`+status+`"}`)
				default:
					t.Errorf("unexpected upstream request %s %s", r.Method, r.URL.Path)
					http.Error(w, "unexpected", http.StatusNotFound)
				}
			}))
			defer upstream.Close()
			billingClient := &examCompatBilling{order: &billing.OrderResp{
				Base: errno.OkBaseResp(), OrderNo: "ORD_1", OrderType: examOrderType,
				SessionId: "ENC_1", ExamId: "EXAM_1", ExamName: "CT", TotalAmountCents: 15000,
				Status: "UNPAID",
			}}
			g, h := setupExamCompat(t, upstream.URL, billingClient)
			doctor, err := g.sign(roleDoctor, "D1")
			if err != nil {
				t.Fatal(err)
			}

			response := send(h, http.MethodPost, "/v1/ai-triage/doctor/exam-orders/EXAM_1/cancel", doctor, "")
			if response.Code != tc.wantCode || billingClient.cancelCalls != 1 {
				t.Fatalf("doctor cancel returned %d with cancel=%d: %s",
					response.Code, billingClient.cancelCalls, response.Body.String())
			}
			if tc.ackOK && !strings.Contains(response.Body.String(), `"status":"CANCELLED"`) {
				t.Fatalf("completed cancellation returned stale data: %s", response.Body.String())
			}
		})
	}
}

func TestDoctorExamCancelRejectsPaidRace(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/ai-triage/doctor/exam-orders/EXAM_1/cancel" {
			t.Errorf("unexpected upstream request %s %s", r.Method, r.URL.Path)
			http.Error(w, "unexpected", http.StatusNotFound)
			return
		}
		writeExamUpstream(w, `{"exam_id":"EXAM_1","status":"PAID"}`)
	}))
	defer upstream.Close()
	g, h := setupExamCompat(t, upstream.URL, &examCompatBilling{})
	doctor, err := g.sign(roleDoctor, "D1")
	if err != nil {
		t.Fatal(err)
	}

	response := send(h, http.MethodPost, "/v1/ai-triage/doctor/exam-orders/EXAM_1/cancel", doctor, "")
	if response.Code != http.StatusConflict {
		t.Fatalf("paid cancellation race returned %d: %s", response.Code, response.Body.String())
	}
}
