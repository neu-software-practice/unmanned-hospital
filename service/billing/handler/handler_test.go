package handler

import (
	"context"
	"database/sql"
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
	events                        []contract.ConsultEventEnvelope
	chargeErr, dispErr, cancelErr error
	calls, cancels                int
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

func (m *mock) Dispense(context.Context, *pharmacy.DispenseDrugsReq) (string, error) {
	m.assertNoOpenTx("pharmacy.Dispense")
	m.calls++
	return "PICK-123456", m.dispErr
}

func (m *mock) Pickup(context.Context, string, string) error {
	m.assertNoOpenTx("pharmacy.Pickup")
	return nil
}

func (m *mock) Cancel(context.Context, string) error {
	m.assertNoOpenTx("pharmacy.Cancel")
	m.cancels++
	return m.cancelErr
}

func (m *mock) PublishConsultEvent(_ context.Context, e contract.ConsultEventEnvelope) error {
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
	schema := regexp.MustCompile(",\n INDEX [^\n,]+ \\([^)]+\\)").ReplaceAllString(string(sqlBytes), "")
	schema = strings.ReplaceAll(schema, " ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin", "")
	if _, err = db.Exec(schema); err != nil {
		t.Fatal(err)
	}
	if balance > 0 {
		if _, err = db.Exec("INSERT INTO patient_accounts(patient_id,balance_cents,updated_at_ms) VALUES('P',?,0)", balance); err != nil {
			t.Fatal(err)
		}
	}
	m := &mock{db: db, t: t}
	h := New(db, m, m, m)
	h.upsert = " ON CONFLICT(patient_id) DO NOTHING"
	h.lock = ""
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
	if p.Status != pending || p.ChannelTradeNo == "" || p.PaidAtMs == 0 {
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
	if o.Status != pending || o.CurrentBalanceCents != 1500 || len(m.events) != 0 {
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
