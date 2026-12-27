package handler

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	_ "github.com/mattn/go-sqlite3"
	b "github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy"
	"github.com/neu-software-practice/unmanned-hospital/pkg/contract"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/service/billing/payment"
)

type mock struct {
	db                            *sql.DB
	t                             *testing.T
	charges, refunds              []int64
	chargeKeys                    []string
	dispenseReqs                  []*pharmacy.DispenseDrugsReq
	events                        []contract.ConsultEventEnvelope
	chargeErr, dispErr, cancelErr error
	calls, cancels, pickups       int
}

func (m *mock) assertNoOpenTx(op string) {
	if m.db == nil {
		return
	}
	// With SQLite MaxOpenConns(1), executing a query while a transaction is open blocks immediately.
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	var n int
	if err := m.db.QueryRowContext(ctx, "SELECT 1").Scan(&n); err != nil {
		m.t.Errorf("outbound network call %s executed while holding open DB transaction: %v", op, err)
	}
}

func (m *mock) Charge(_ context.Context, r payment.Request) (string, error) {
	m.assertNoOpenTx("payments.Charge")
	m.charges = append(m.charges, r.Amount)
	m.chargeKeys = append(m.chargeKeys, r.OrderNo)
	return "trade", m.chargeErr
}

func (m *mock) Refund(_ context.Context, r payment.Request) error {
	m.assertNoOpenTx("payments.Refund")
	m.refunds = append(m.refunds, r.Amount)
	return nil
}

func (m *mock) Dispense(_ context.Context, req *pharmacy.DispenseDrugsReq) (string, error) {
	m.assertNoOpenTx("pharmacy.Dispense")
	m.calls++
	m.dispenseReqs = append(m.dispenseReqs, req)
	return "PICK-123456", m.dispErr
}

func (m *mock) Pickup(context.Context, string, string) error {
	m.assertNoOpenTx("pharmacy.Pickup")
	m.pickups++
	return nil
}

func (m *mock) Cancel(context.Context, string) error {
	m.assertNoOpenTx("pharmacy.Cancel")
	m.cancels++
	return m.cancelErr
}

func (m *mock) PublishConsultEvent(_ context.Context, e contract.ConsultEventEnvelope) error {
	m.assertNoOpenTx("events.PublishConsultEvent")
	m.events = append(m.events, e)
	return nil
}

func setup(t *testing.T, balance int64) (*Handler, *mock) {
	t.Helper()
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	sqlBytes, err := os.ReadFile("../../../migrations/billing/000001_billing.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	// Git may check out the MySQL migration with Windows line endings.
	schema := strings.ReplaceAll(string(sqlBytes), "\r\n", "\n")
	schema = regexp.MustCompile(",\n INDEX [^\n,]+ \\([^)]+\\)").ReplaceAllString(schema, "")
	schema = strings.ReplaceAll(schema, " ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin", "")
	if _, err = db.Exec(schema); err != nil {
		t.Fatalf("apply 000001_billing.up.sql: %v", err)
	}
	sqliteFixture, err := os.ReadFile("../../../test/fixtures/sqlite/billing_exam_orders.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(string(sqliteFixture)); err != nil {
		t.Fatalf("apply billing SQLite fixture: %v", err)
	}
	if balance > 0 {
		if _, err = db.Exec("INSERT INTO patient_accounts(patient_id,balance_cents,updated_at_ms) VALUES('P',?,0)", balance); err != nil {
			t.Fatal(err)
		}
	}
	m := &mock{db: db, t: t}
	h := New(db, m, m, m)
	h.useSQLiteForTesting()
	return h, m
}

func rx() *b.CreateAndSettleOrderReq {
	return &b.CreateAndSettleOrderReq{PatientId: "P", PrescriptionId: "RX", SessionId: "SES", Items: []*pharmacy.DispenseItem{{DrugId: 1, Boxes: 1}}, TotalAmountCents: 3500}
}

func create(t *testing.T, h *Handler) *b.OrderResp {
	t.Helper()
	o, err := h.CreateAndSettleOrder(t.Context(), rx())
	if err != nil || o.Base.Code != 0 {
		t.Fatal(o, err)
	}
	return o
}

func pay(t *testing.T, h *Handler, o *b.OrderResp, use bool) *b.OrderResp {
	t.Helper()
	p, err := h.PayOrder(t.Context(), &b.PayOrderReq{OrderNo: o.OrderNo, PatientId: "P", UseBalance: use})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func account(t *testing.T, h *Handler) *b.AccountResp {
	t.Helper()
	a, err := h.GetAccount(t.Context(), &b.GetAccountReq{PatientId: "P"})
	if err != nil || a.Base.Code != 0 {
		t.Fatal(a, err)
	}
	return a
}

func TestAutoAndSessionReplay(t *testing.T) {
	h, m := setup(t, 5000)
	o := create(t, h)
	if o.Status != paid || o.PickupCode == "" || o.CurrentBalanceCents != 1500 || o.BalancePaidCents != 3500 {
		t.Fatal(o)
	}
	r := rx()
	r.PrescriptionId = "other"
	again, _ := h.CreateAndSettleOrder(t.Context(), r)
	if again.OrderNo != o.OrderNo || m.calls != 1 || len(account(t, h).RecentLedgers) != 1 {
		t.Fatal(again)
	}
	h, _ = setup(t, 5000)
	h.UpdateAccountSettings(t.Context(), &b.UpdateAccountSettingsReq{PatientId: "P"})
	if o = create(t, h); o.Status != unpaid || o.CurrentBalanceCents != 5000 {
		t.Fatal(o)
	}
	if o = pay(t, h, o, true); o.Status != paid || o.ChannelPaidCents != 0 {
		t.Fatal(o)
	}
}

func TestSplitRollbackRetryRefund(t *testing.T) {
	h, m := setup(t, 1000)
	o := create(t, h)
	m.chargeErr = errno.ErrUpstreamTimeout
	p := pay(t, h, o, true)
	if p.Base.Code != 50401 || p.Status != failed || p.CurrentBalanceCents != 1000 || len(account(t, h).RecentLedgers) != 2 {
		t.Fatal(p)
	}
	m.chargeErr = nil
	p = pay(t, h, o, true)
	if p.Status != paid || p.BalancePaidCents != 1000 || p.ChannelPaidCents != 2500 || p.CurrentBalanceCents != 0 || m.charges[1] != 2500 {
		t.Fatal(p)
	}
	for range 2 {
		r, _ := h.RefundOrder(t.Context(), &b.RefundOrderReq{OrderNo: o.OrderNo, PatientId: "P"})
		if r.Base.Code != 0 || r.Status != refunded || r.CurrentBalanceCents != 1000 {
			t.Fatal(r)
		}
	}
	if m.cancels != 1 || len(m.refunds) != 1 || m.refunds[0] != 2500 || len(m.events) != 2 || m.events[0].EventType != contract.EventSessionClosed || m.events[1].EventType != contract.EventOrderStatusChanged {
		t.Fatal(m)
	}
}

func TestDirectPickupAndOwnership(t *testing.T) {
	h, m := setup(t, 1000)
	o := create(t, h)
	other, _ := h.GetOrder(t.Context(), &b.GetOrderReq{PatientId: "wrong", OrderNo: o.OrderNo})
	if other.Base.Code != 40101 || other.OrderNo != "" {
		t.Fatal(other)
	}
	p := pay(t, h, o, false)
	if p.CurrentBalanceCents != 1000 || p.Status != paid || m.charges[0] != 3500 {
		t.Fatal(p)
	}
	for range 2 {
		r, _ := h.PickupOrder(t.Context(), &b.PickupOrderReq{OrderNo: o.OrderNo, PatientId: "P", PickupCode: p.PickupCode})
		if r.Status != picked || r.Base.Code != 0 {
			t.Fatal(r)
		}
	}
	r, _ := h.RefundOrder(t.Context(), &b.RefundOrderReq{OrderNo: o.OrderNo, PatientId: "P"})
	if r.Base.Code != 40001 || len(m.events) != 2 || m.cancels != 0 {
		t.Fatal(r)
	}
}

func TestDispenseRecovery(t *testing.T) {
	h, m := setup(t, 1000)
	m.dispErr = errno.ErrUpstreamTimeout
	p := pay(t, h, create(t, h), true)
	if p.Status != dispensePending || p.ChannelTradeNo == "" || p.PaidAtMs == 0 {
		t.Fatal(p)
	}
	m.dispErr = nil
	for range 2 {
		p = pay(t, h, p, false)
		if p.Status != paid || len(m.charges) != 1 || m.calls != 2 {
			t.Fatal(p)
		}
	}
	m.cancelErr = errno.ErrInvalidParam
	r, _ := h.RefundOrder(t.Context(), &b.RefundOrderReq{OrderNo: p.OrderNo, PatientId: "P"})
	if r.Base.Code != 40001 || r.Status != picked || len(m.refunds) != 0 {
		t.Fatal(r)
	}
}

func TestAutoDispenseRecovery(t *testing.T) {
	h, m := setup(t, 5000)
	m.dispErr = errno.ErrUpstreamTimeout
	o := create(t, h)
	if o.Status != dispensePending || o.CurrentBalanceCents != 1500 || len(m.events) != 0 {
		t.Fatal(o)
	}
	m.dispErr = nil
	p := pay(t, h, o, false)
	if p.Status != paid || p.CurrentBalanceCents != 1500 || len(m.charges) != 0 || len(m.events) != 1 {
		t.Fatal(p)
	}
}

func TestStockFailure(t *testing.T) {
	h, m := setup(t, 5000)
	m.dispErr = errno.ErrInsufficientStock
	o, _ := h.CreateAndSettleOrder(t.Context(), rx())
	if o.Base.Code != 40902 || account(t, h).BalanceCents != 5000 {
		t.Fatal(o)
	}
	m.dispErr = nil
	if create(t, h).Status != paid {
		t.Fatal("replacement blocked")
	}
	h, m = setup(t, 1000)
	m.dispErr = errno.ErrInsufficientStock
	p := pay(t, h, create(t, h), true)
	if p.Status != refunded || p.CurrentBalanceCents != 1000 || m.refunds[0] != 2500 || pay(t, h, p, true).Base.Code != 40902 {
		t.Fatal(p)
	}
}

func TestLeaseRecovery(t *testing.T) {
	h, m := setup(t, 1000)
	o := create(t, h)
	_, err := h.db.Exec("UPDATE patient_accounts SET balance_cents=0; UPDATE pay_orders SET status='PAYING',balance_paid_cents=1000,updated_at_ms=?", now())
	if err != nil {
		t.Fatal(err)
	}
	if pay(t, h, o, false).Base.Code != 40901 {
		t.Fatal("active lease stolen")
	}
	if _, err = h.db.Exec("UPDATE pay_orders SET updated_at_ms=0"); err != nil {
		t.Fatal(err)
	}
	p := pay(t, h, o, false)
	if p.Status != paid || p.BalancePaidCents != 1000 || m.charges[0] != 2500 {
		t.Fatal(p)
	}
}

func TestWallet(t *testing.T) {
	h, m := setup(t, 0)
	a := account(t, h)
	if !a.AutoDeduct || a.BalanceCents != 0 || len(a.RecentLedgers) != 0 {
		t.Fatal(a)
	}
	for range 2 {
		a, _ = h.RechargeAccount(t.Context(), &b.RechargeAccountReq{PatientId: "P", RequestId: "ORD_user1", AmountCents: 1000})
		if a.BalanceCents != 1000 || len(m.charges) != 1 || m.chargeKeys[0] != "RCH_ORD_user1" {
			t.Fatal(a, m.chargeKeys)
		}
	}
	for range 2 {
		a, _ = h.WithdrawAccount(t.Context(), &b.WithdrawAccountReq{PatientId: "P", RequestId: "w"})
		if a.Base.Code != 0 || a.BalanceCents != 0 || len(a.RecentLedgers) != 2 {
			t.Fatal(a)
		}
	}
	if len(m.refunds) != 1 || m.refunds[0] != 1000 {
		t.Fatalf("replayed withdrawal: %v", m.refunds)
	}
	a, _ = h.WithdrawAccount(t.Context(), &b.WithdrawAccountReq{PatientId: "P", RequestId: "w2"})
	if a.Base.Code != 40001 {
		t.Fatal(a)
	}
}

func TestWithdrawalRacesAutoPayment(t *testing.T) {
	for range 25 {
		h, _ := setup(t, 3500)
		var wg sync.WaitGroup
		var o *b.OrderResp
		var a *b.AccountResp
		wg.Go(func() { o, _ = h.CreateAndSettleOrder(t.Context(), rx()) })
		wg.Go(func() { a, _ = h.WithdrawAccount(t.Context(), &b.WithdrawAccountReq{PatientId: "P", RequestId: "w"}) })
		wg.Wait()
		end := account(t, h)
		if o.Base.Code != 0 || end.BalanceCents != 0 || len(end.RecentLedgers) != 1 || !((o.Status == paid && a.Base.Code == 40001) || (o.Status == unpaid && a.Base.Code == 0)) {
			t.Fatal(o, a, end)
		}
	}
}

func insertOrderForHistory(t *testing.T, h *Handler, no, patient, status string, created int64) {
	t.Helper()
	var balance int64
	switch status {
	case paid, picked, dispensePending, refunded:
		balance = 100
	}
	_, err := h.db.Exec(`INSERT INTO pay_orders
 (order_no,prescription_id,session_id,patient_id,items_json,total_amount_cents,balance_paid_cents,channel_paid_cents,
  status,channel,channel_trade_no,pickup_code,paid_at_ms,created_at_ms,updated_at_ms)
 VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, no, "RX_"+no, "SES_"+no, patient, "[]", 100, balance, 0, status,
		"mockpay", "TRADE_"+no, "PICK-"+no, created, created, created)
	if err != nil {
		t.Fatal(err)
	}
}

func listOrders(t *testing.T, h *Handler, req *b.ListOrdersReq) *b.ListOrdersResp {
	t.Helper()
	resp, err := h.ListOrders(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func TestOrderHistoryPaginationAndFilter(t *testing.T) {
	h, _ := setup(t, 1234)
	for _, row := range []struct {
		no, patient, status string
		created             int64
	}{
		{"ORD_A", "P", paid, 100},
		{"ORD_B", "P", unpaid, 300},
		{"ORD_C", "P", paid, 200},
		{"ORD_D", "P", paid, 100},
		{"ORD_X", "OTHER", paid, 400},
	} {
		insertOrderForHistory(t, h, row.no, row.patient, row.status, row.created)
	}
	page := listOrders(t, h, &b.ListOrdersReq{PatientId: "P", Limit: 2})
	if page.Base.Code != 0 || page.CurrentBalanceCents != 1234 || len(page.Orders) != 2 || page.Orders[0].OrderNo != "ORD_B" || page.Orders[1].OrderNo != "ORD_C" {
		t.Fatalf("newest page or ownership wrong: %+v", page)
	}
	first := page.Orders[0]
	if first.PrescriptionId != "RX_ORD_B" || first.SessionId != "SES_ORD_B" || first.TotalAmountCents != 100 || first.BalancePaidCents != 0 ||
		first.ChannelPaidCents != 0 || first.Status != unpaid || first.CreatedAtMs != 300 || first.PickupCode != "PICK-ORD_B" {
		t.Fatalf("order summary fields wrong: %+v", first)
	}
	page = listOrders(t, h, &b.ListOrdersReq{PatientId: "P", Limit: 2, Offset: 2})
	if len(page.Orders) != 2 || page.Orders[0].OrderNo != "ORD_D" || page.Orders[1].OrderNo != "ORD_A" {
		t.Fatalf("tie-break or offset wrong: %+v", page.Orders)
	}
	empty := listOrders(t, h, &b.ListOrdersReq{PatientId: "P", Limit: 2, Offset: 4})
	if empty.Base.Code != 0 || empty.Orders == nil || len(empty.Orders) != 0 {
		t.Fatalf("past-end page must be an empty array: %+v", empty)
	}
	filtered := listOrders(t, h, &b.ListOrdersReq{PatientId: "P", Status: paid, Limit: 10})
	if len(filtered.Orders) != 3 || filtered.Orders[0].OrderNo != "ORD_C" || filtered.Orders[1].OrderNo != "ORD_D" || filtered.Orders[2].OrderNo != "ORD_A" {
		t.Fatalf("status filter wrong: %+v", filtered.Orders)
	}
	for _, o := range filtered.Orders {
		if o.Status != paid {
			t.Fatalf("foreign status in filtered page: %+v", o)
		}
	}
}

func TestOrderHistoryValidationAndBounds(t *testing.T) {
	h, _ := setup(t, 0)
	for _, req := range []*b.ListOrdersReq{
		nil,
		{PatientId: " "},
		{PatientId: "P", Limit: -1},
		{PatientId: "P", Offset: -1},
		{PatientId: "P", Status: "paid"},
		{PatientId: "P", Status: "UNKNOWN"},
	} {
		resp, err := h.ListOrders(t.Context(), req)
		if err != nil || resp.Base.Code != 40001 || resp.Orders == nil || len(resp.Orders) != 0 {
			t.Fatalf("invalid request %+v accepted: %+v err=%v", req, resp, err)
		}
	}
	for i := range 105 {
		insertOrderForHistory(t, h, fmt.Sprintf("ORD_%03d", i), "P", paid, int64(i))
	}
	page := listOrders(t, h, &b.ListOrdersReq{PatientId: "P"})
	if len(page.Orders) != 20 || page.Orders[0].OrderNo != "ORD_104" || page.CurrentBalanceCents != 0 {
		t.Fatalf("default page wrong: len=%d first=%v balance=%d", len(page.Orders), page.Orders[0].OrderNo, page.CurrentBalanceCents)
	}
	page = listOrders(t, h, &b.ListOrdersReq{PatientId: "P", Limit: 1000})
	if len(page.Orders) != 100 {
		t.Fatalf("limit must be capped at 100, got %d", len(page.Orders))
	}
	page = listOrders(t, h, &b.ListOrdersReq{PatientId: "P", Limit: 100, Offset: 100})
	if len(page.Orders) != 5 || page.Orders[0].OrderNo != "ORD_004" || page.Orders[4].OrderNo != "ORD_000" {
		t.Fatalf("last page wrong: %+v", page.Orders)
	}
	_ = h.db.Close()
	failed := listOrders(t, h, &b.ListOrdersReq{PatientId: "P"})
	if failed.Base.Code != 50001 || failed.Orders == nil || len(failed.Orders) != 0 {
		t.Fatalf("database failure was not hidden: %+v", failed)
	}
}

func TestCancelAndReplaceOrder(t *testing.T) {
	for _, failedCharge := range []bool{false, true} {
		h, m := setup(t, 500)
		ctx := t.Context()
		first, _ := h.CreateAndSettleOrder(ctx, visitRx())
		if failedCharge {
			m.chargeErr = errno.ErrUpstreamTimeout
			if got := pay(t, h, first, true); got.Status != failed {
				t.Fatal(got)
			}
		}
		if other, _ := h.CancelOrder(ctx, &b.CancelOrderReq{OrderNo: first.OrderNo, PatientId: "P2"}); other.Base.Code != 40101 {
			t.Fatal(other)
		}
		for range 2 {
			got, err := h.CancelOrder(ctx, &b.CancelOrderReq{OrderNo: first.OrderNo, PatientId: "P"})
			if err != nil || got.Base.Code != 0 || got.Status != cancelled || got.CurrentBalanceCents != 500 {
				t.Fatal(got, err)
			}
		}
		if got := pay(t, h, first, true); got.Base.Code != 40901 || m.calls != 0 || len(m.refunds) != 0 || len(m.events) != 0 {
			t.Fatal(got, m)
		}
		second := visitRx()
		second.PrescriptionId = "RX_REPLACEMENT"
		replacement, _ := h.CreateAndSettleOrder(ctx, second)
		if replacement.Base.Code != 0 || replacement.OrderNo == first.OrderNo || replacement.Status != unpaid {
			t.Fatal(replacement)
		}
		second.PrescriptionId = "RX_CONFLICT"
		if other, _ := h.CreateAndSettleOrder(ctx, second); other.Base.Code != 40001 {
			t.Fatal(other)
		}
		replay, _ := h.CreateAndSettleOrder(ctx, visitRx())
		if replay.OrderNo != first.OrderNo || replay.Status != cancelled {
			t.Fatal(replay)
		}
		page := listOrders(t, h, &b.ListOrdersReq{PatientId: "P", Status: cancelled, SessionId: "ENC_1", PrescriptionId: first.PrescriptionId})
		if !page.PrescriptionFilterApplied || page.Total != 1 || len(page.Orders) != 1 || page.Orders[0].OrderNo != first.OrderNo {
			t.Fatal(page)
		}
		page = listOrders(t, h, &b.ListOrdersReq{PatientId: "P", Status: unpaid, PrescriptionId: first.PrescriptionId})
		if page.Total != 0 || len(page.Orders) != 0 {
			t.Fatal(page)
		}
	}
}

func TestCancelOrderOnlyBeforePayment(t *testing.T) {
	h, m := setup(t, 100)
	ctx := t.Context()
	o := create(t, h)
	for range 2 {
		got, _ := h.CancelOrder(ctx, &b.CancelOrderReq{OrderNo: o.OrderNo, PatientId: "P"})
		if got.Status != cancelled || got.Base.Code != 0 {
			t.Fatal(got)
		}
	}
	if len(m.events) != 1 {
		t.Fatalf("online cancellation events=%d", len(m.events))
	}
	for i, status := range []string{paying, paid, dispensePending, picked, refunding, refunded} {
		insertOrderForHistory(t, h, status, "P", status, int64(i+1))
		got, _ := h.CancelOrder(ctx, &b.CancelOrderReq{OrderNo: status, PatientId: "P"})
		if got.Base.Code != 40901 {
			t.Fatal(status, got)
		}
	}
}
