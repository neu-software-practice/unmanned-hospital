//go:build integration

package handler

import (
	"context"
	"database/sql"
	"os"
	"sync"
	"testing"

	_ "github.com/go-sql-driver/mysql"
	b "github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
	"github.com/neu-software-practice/unmanned-hospital/pkg/contract"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/pkg/idgen"
	"github.com/neu-software-practice/unmanned-hospital/service/billing/payment"
)

type noopIntegrations struct {
	mu       sync.Mutex
	charges  int
	refunds  int
	dispense int
	cancels  int
	pickups  int
}

func (n *noopIntegrations) Charge(context.Context, payment.Request) (string, error) {
	n.mu.Lock()
	n.charges++
	n.mu.Unlock()
	return "TRADE_IT", nil
}
func (n *noopIntegrations) Refund(context.Context, payment.Request) error {
	n.mu.Lock()
	n.refunds++
	n.mu.Unlock()
	return nil
}
func (n *noopIntegrations) Dispense(context.Context, *pharmacy.DispenseDrugsReq) (string, error) {
	n.mu.Lock()
	n.dispense++
	n.mu.Unlock()
	return idgen.NewPickupCode(), nil
}
func (n *noopIntegrations) Cancel(context.Context, string) error {
	n.mu.Lock()
	n.cancels++
	n.mu.Unlock()
	return nil
}
func (n *noopIntegrations) Pickup(context.Context, string, string) error {
	n.mu.Lock()
	n.pickups++
	n.mu.Unlock()
	return nil
}
func (n *noopIntegrations) PublishConsultEvent(context.Context, contract.ConsultEventEnvelope) error {
	return nil
}

// Run with -tags=integration and MYSQL_DSN pointing at a migrated hospital_billing DB.
func TestMySQLBillingConcurrency(t *testing.T) {
	if os.Getenv("MYSQL_DSN") == "" {
		t.Skip("requires disposable MYSQL_DSN")
	}
	db, err := sql.Open("mysql", config.MySQLDSN("billing"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(32)

	ctx := t.Context()
	patientID := idgen.NewPatientID()
	defer func() {
		_, _ = db.Exec("DELETE FROM pay_orders WHERE patient_id=?", patientID)
		_, _ = db.Exec("DELETE FROM account_ledgers WHERE patient_id=?", patientID)
		_, _ = db.Exec("DELETE FROM patient_accounts WHERE patient_id=?", patientID)
	}()

	if _, err := db.ExecContext(ctx, "INSERT INTO patient_accounts(patient_id,balance_cents,auto_deduct,updated_at_ms) VALUES(?,3500,1,?)", patientID, now()); err != nil {
		t.Fatal(err)
	}
	stub := &noopIntegrations{}
	h := New(db, stub, stub, stub)

	// 1. Race auto-deduct order creation against full balance withdrawal under InnoDB FOR UPDATE.
	rxReq := &b.CreateAndSettleOrderReq{
		PatientId:        patientID,
		PrescriptionId:   idgen.NewPrescriptionID(),
		SessionId:        idgen.NewSessionID(),
		Items:            []*pharmacy.DispenseItem{{DrugId: 1, Boxes: 1}},
		TotalAmountCents: 3500,
	}
	var wg sync.WaitGroup
	var orderResp *b.OrderResp
	var withdrawResp *b.AccountResp
	start := make(chan struct{})
	wg.Go(func() {
		<-start
		orderResp, _ = h.CreateAndSettleOrder(ctx, rxReq)
	})
	wg.Go(func() {
		<-start
		withdrawResp, _ = h.WithdrawAccount(ctx, &b.WithdrawAccountReq{PatientId: patientID, RequestId: idgen.NewEventID()})
	})
	close(start)
	wg.Wait()

	acct, err := h.GetAccount(ctx, &b.GetAccountReq{PatientId: patientID})
	if err != nil || acct.Base.Code != 0 || acct.BalanceCents != 0 {
		t.Fatalf("unexpected account state: %+v err=%v", acct, err)
	}
	if orderResp.Base.Code != 0 || !((orderResp.Status == paid && withdrawResp.Base.Code == 40001) || (orderResp.Status == unpaid && withdrawResp.Base.Code == 0)) {
		t.Fatalf("broken race invariant: order=%+v withdraw=%+v", orderResp, withdrawResp)
	}

	// 2. If the order ended UNPAID, race 8 concurrent PayOrder requests to verify PAYING lease fencing.
	if orderResp.Status == unpaid {
		var pwg sync.WaitGroup
		goPay := make(chan struct{})
		for range 8 {
			pwg.Go(func() {
				<-goPay
				_, _ = h.PayOrder(ctx, &b.PayOrderReq{OrderNo: orderResp.OrderNo, PatientId: patientID, Channel: "mockpay", UseBalance: false})
			})
		}
		close(goPay)
		pwg.Wait()
		got, err := h.GetOrder(ctx, &b.GetOrderReq{OrderNo: orderResp.OrderNo, PatientId: patientID})
		if err != nil || got.Status != paid || stub.charges != 1 {
			t.Fatalf("concurrent PayOrder violated fencing: order=%+v charges=%d err=%v", got, stub.charges, err)
		}
	}

	// 3. Refund the paid order and verify idempotent replay under REFUNDING lease.
	for range 2 {
		ref, err := h.RefundOrder(ctx, &b.RefundOrderReq{OrderNo: orderResp.OrderNo, PatientId: patientID, Reason: "integration test"})
		if err != nil || ref.Base.Code != 0 || ref.Status != refunded {
			t.Fatalf("refund failed: %+v err=%v", ref, err)
		}
	}
	if stub.cancels != 1 {
		t.Fatalf("expected single pharmacy cancel, got %d", stub.cancels)
	}
}

// Outbox redelivery may race the first delivery while the pharmacy call is in flight.
func TestMySQLVisitOrderReplay(t *testing.T) {
	if os.Getenv("MYSQL_DSN") == "" {
		t.Skip("requires disposable MYSQL_DSN")
	}
	db, err := sql.Open("mysql", config.MySQLDSN("billing"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	req := visitRx()
	req.SessionId, req.PrescriptionId, req.PatientId = "ENC_"+idgen.NewEventID(), idgen.NewPrescriptionID(), idgen.NewPatientID()
	defer func() {
		cleanup := context.WithoutCancel(t.Context())
		_, _ = db.ExecContext(cleanup, "DELETE FROM pay_orders WHERE patient_id=?", req.PatientId)
		_, _ = db.ExecContext(cleanup, "DELETE FROM account_ledgers WHERE patient_id=?", req.PatientId)
		_, _ = db.ExecContext(cleanup, "DELETE FROM patient_accounts WHERE patient_id=?", req.PatientId)
	}()
	ctx := t.Context()
	if _, err = db.ExecContext(ctx, "INSERT INTO patient_accounts(patient_id,balance_cents,auto_deduct,updated_at_ms) VALUES(?,5000,1,?)", req.PatientId, now()); err != nil {
		t.Fatal(err)
	}
	stub := &noopIntegrations{}
	h := New(db, stub, stub, stub)
	var wg sync.WaitGroup
	results := make([]*b.OrderResp, 8)
	for i := range results {
		wg.Go(func() {
			got, err := h.CreateAndSettleOrder(ctx, req)
			if err != nil || got.Base.Code != 0 {
				t.Errorf("create: %v %v", got, err)
				return
			}
			results[i] = got
		})
	}
	wg.Wait()
	page, err := h.ListOrders(ctx, &b.ListOrdersReq{PatientId: req.PatientId, SessionId: req.SessionId})
	if err != nil || page.Base.Code != 0 || page.Total != 1 || len(page.Orders) != 1 || stub.dispense != 1 {
		t.Fatal(page, err, stub.dispense)
	}
	order := page.Orders[0]
	if order.Status != paid || order.CurrentBalanceCents != 1500 || order.Source != outpatient || len(order.Items) != 1 || *order.Items[0] != *req.ItemDetails[0] {
		t.Fatal(order)
	}
	for _, r := range results {
		if r == nil || r.OrderNo != order.OrderNo {
			t.Fatal(r)
		}
	}

	// Verify real MySQL lookup and that a second terminal does not dispense
	// after the first terminal confirms the pickup.
	for i, status := range []string{paid, picked, picked} {
		got, err := h.RedeemPickup(ctx, &b.RedeemPickupReq{PickupCode: order.PickupCode, Confirm: i > 0})
		if err != nil || got.Base.Code != 0 || got.Status != status || len(got.Items) != 1 ||
			got.Items[0].DrugName != req.ItemDetails[0].DrugName || stub.pickups != min(i, 1) {
			t.Fatalf("pickup %d: %v %v calls=%d", i, got, err, stub.pickups)
		}
	}
	if got, err := h.RedeemPickup(ctx, &b.RedeemPickupReq{
		PickupCode: order.PickupCode, OrderNo: &order.OrderNo, Confirm: true,
	}); err != nil || got.Base.Code != 40901 {
		t.Fatalf("pharmacy must refuse a previously collected order: %v %v", got, err)
	}

	// Two staff terminals can see the same PAID row. Only the request that
	// commits the transition may tell staff to release medication.
	req.SessionId, req.PrescriptionId = "ENC_"+idgen.NewEventID(), idgen.NewPrescriptionID()
	next, err := h.CreateAndSettleOrder(ctx, req)
	if err != nil || next.Status != unpaid {
		t.Fatal(next, err)
	}
	next, err = h.PayOrder(ctx, &b.PayOrderReq{PatientId: req.PatientId, OrderNo: next.OrderNo})
	if err != nil || next.Status != paid {
		t.Fatal(next, err)
	}
	codes := make([]int32, 8)
	for i := range codes {
		wg.Go(func() {
			got, err := h.RedeemPickup(ctx, &b.RedeemPickupReq{OrderNo: &next.OrderNo, PickupCode: next.PickupCode, Confirm: true})
			if err != nil {
				t.Error(err)
				return
			}
			codes[i] = got.Base.Code
		})
	}
	wg.Wait()
	var successes int
	for _, code := range codes {
		if code == 0 {
			successes++
		} else if code != 40901 {
			t.Fatal(codes)
		}
	}
	if successes != 1 {
		t.Fatalf("expected one authorized release, got %v", codes)
	}

}

func TestMySQLListOrders(t *testing.T) {
	if os.Getenv("MYSQL_DSN") == "" {
		t.Skip("requires disposable MYSQL_DSN")
	}
	db, err := sql.Open("mysql", config.MySQLDSN("billing"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := t.Context()
	patientID, otherID := idgen.NewPatientID(), idgen.NewPatientID()
	defer db.Exec("DELETE FROM pay_orders WHERE patient_id IN (?,?)", patientID, otherID)
	defer db.Exec("DELETE FROM patient_accounts WHERE patient_id=?", patientID)
	if _, err = db.ExecContext(ctx, "INSERT INTO patient_accounts(patient_id,balance_cents,updated_at_ms) VALUES(?,4321,?)", patientID, now()); err != nil {
		t.Fatal(err)
	}
	stamp := now()
	insert := func(patient, status string, createdAt int64) {
		t.Helper()
		var balance int64
		if status == paid {
			balance = 100
		}
		_, err := db.ExecContext(ctx, `INSERT INTO pay_orders
 (order_no,prescription_id,session_id,patient_id,items_json,total_amount_cents,balance_paid_cents,channel_paid_cents,
  status,channel,created_at_ms,updated_at_ms) VALUES (?,?,?,?,JSON_ARRAY(),100,?,0,?,'mockpay',?,?)`,
			idgen.NewOrderNo(), idgen.NewPrescriptionID(), idgen.NewSessionID(), patient, balance, status, createdAt, createdAt)
		if err != nil {
			t.Fatal(err)
		}
	}
	insert(patientID, paid, stamp+1)
	insert(patientID, unpaid, stamp+2)
	insert(patientID, paid, stamp+3)
	insert(otherID, paid, stamp+4)
	stub := &noopIntegrations{}
	h := New(db, stub, stub, stub)
	page, err := h.ListOrders(ctx, &b.ListOrdersReq{PatientId: patientID, Limit: 2})
	if err != nil || page.Base.Code != 0 || page.CurrentBalanceCents != 4321 || len(page.Orders) != 2 ||
		page.Orders[0].Status != paid || page.Orders[0].CreatedAtMs != stamp+3 || page.Orders[1].Status != unpaid || page.Orders[1].CreatedAtMs != stamp+2 {
		t.Fatalf("MySQL pagination/ownership mismatch: %+v err=%v", page, err)
	}
	filtered, err := h.ListOrders(ctx, &b.ListOrdersReq{PatientId: patientID, Limit: 10, Status: paid})
	if err != nil || filtered.Base.Code != 0 || len(filtered.Orders) != 2 || filtered.Orders[0].CreatedAtMs != stamp+3 || filtered.Orders[1].CreatedAtMs != stamp+1 {
		t.Fatalf("MySQL status filter mismatch: %+v err=%v", filtered, err)
	}
}

func TestMySQLExamOrder(t *testing.T) {
	if os.Getenv("MYSQL_DSN") == "" {
		t.Skip("requires disposable MYSQL_DSN")
	}
	db, err := sql.Open("mysql", config.MySQLDSN("billing"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	ctx := t.Context()
	patientID := idgen.NewPatientID()
	defer func() {
		cleanup := context.WithoutCancel(ctx)
		_, _ = db.ExecContext(cleanup, "DELETE FROM pay_orders WHERE patient_id=?", patientID)
		_, _ = db.ExecContext(cleanup, "DELETE FROM account_ledgers WHERE patient_id=?", patientID)
		_, _ = db.ExecContext(cleanup, "DELETE FROM patient_accounts WHERE patient_id=?", patientID)
	}()
	if _, err = db.ExecContext(ctx, "INSERT INTO patient_accounts(patient_id,balance_cents,auto_deduct,updated_at_ms) VALUES(?,10000,1,?)", patientID, now()); err != nil {
		t.Fatal(err)
	}

	stub := &noopIntegrations{}
	h := New(db, stub, stub, stub)
	req := &b.CreateAndSettleOrderReq{
		PatientId: patientID, SessionId: idgen.NewEncounterNo(), OrderType: examination,
		ExamId: "EXAM_" + idgen.NewPrescriptionID()[3:], ExamName: "胸部CT平扫", TotalAmountCents: 3500,
	}
	results := make([]*b.OrderResp, 8)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range results {
		wg.Go(func() {
			<-start
			results[i], _ = h.CreateAndSettleOrder(ctx, req)
		})
	}
	close(start)
	wg.Wait()
	first := results[0]
	if first == nil || first.Base.Code != 0 || first.Status != paid || first.OrderType != examination ||
		first.PrescriptionId != "" || len(first.Items) != 0 || first.PickupCode != "" {
		t.Fatalf("MySQL exam creation failed: %+v", first)
	}
	for _, result := range results {
		if result == nil || result.Base.Code != 0 || result.OrderNo != first.OrderNo {
			t.Fatalf("MySQL exam idempotency failed: %+v", result)
		}
	}
	var storedPrescription sql.NullString
	var storedExamID string
	if err = db.QueryRowContext(ctx, "SELECT prescription_id,exam_id FROM pay_orders WHERE order_no=?", first.OrderNo).Scan(&storedPrescription, &storedExamID); err != nil || storedPrescription.Valid || storedExamID != req.ExamId {
		t.Fatalf("MySQL exam columns wrong: prescription=%+v exam_id=%q err=%v", storedPrescription, storedExamID, err)
	}

	secondReq := *req
	secondReq.ExamId = "EXAM_" + idgen.NewPrescriptionID()[3:]
	second, _ := h.CreateAndSettleOrder(ctx, &secondReq)
	if second.Base.Code != 0 || second.OrderNo == first.OrderNo {
		t.Fatalf("same visit could not create a second exam: %+v", second)
	}
	if denied, _ := h.RefundOrder(ctx, &b.RefundOrderReq{OrderNo: first.OrderNo, PatientId: patientID}); denied.Base.Code != errno.ErrUnauthorized.Code {
		t.Fatalf("MySQL exam refund bypassed authorization: %+v", denied)
	}
	for range 2 {
		refund, _ := h.RefundOrder(ctx, &b.RefundOrderReq{
			OrderNo: first.OrderNo, PatientId: patientID, Reason: "检查取消", ExamRefundAuthorized: true,
		})
		if refund.Base.Code != 0 || refund.Status != refunded {
			t.Fatalf("MySQL exam refund failed: %+v", refund)
		}
	}
	if stub.charges != 0 || stub.refunds != 0 || stub.dispense != 0 || stub.cancels != 0 || stub.pickups != 0 {
		t.Fatalf("MySQL exam used pharmacy or channel: %+v", stub)
	}
}
