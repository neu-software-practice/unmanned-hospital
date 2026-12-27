package inpatientbilling

import (
	"context"
	"database/sql"
	"testing"
	"time"

	_ "github.com/mattn/go-sqlite3"
	b "github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing"
	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type ledgerStub struct {
	db           *sql.DB
	createCalls  int
	createReq    *b.CreateAndSettleOrderReq
	createStatus string
	cancelCalls  int
	cancelOrder  []string
	refundReq    *b.RefundOrderReq
}

func (l *ledgerStub) assertNoOpenTx(name string) {
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	var one int
	if err := l.db.QueryRowContext(ctx, "SELECT 1").Scan(&one); err != nil {
		panic(name + " called inside an open database transaction")
	}
}

func (l *ledgerStub) CreateAndSettleOrder(
	_ context.Context, req *b.CreateAndSettleOrderReq,
) (*b.OrderResp, error) {
	l.assertNoOpenTx("CreateAndSettleOrder")
	l.createCalls++
	l.createReq = req
	status := "PAID"
	paid := req.TotalAmountCents
	if l.createStatus != "" {
		status = l.createStatus
	}
	if status != "PAID" {
		paid = 0
	}
	return &b.OrderResp{
		Base:             errno.OkBaseResp(),
		OrderNo:          "ORD_INPATIENT",
		SessionId:        req.SessionId,
		TotalAmountCents: req.TotalAmountCents,
		BalancePaidCents: paid,
		Status:           status,
		OrderType:        "INPATIENT",
		ExternalRef:      req.ExternalRef,
	}, nil
}

func (l *ledgerStub) RefundOrder(
	_ context.Context, req *b.RefundOrderReq,
) (*b.OrderResp, error) {
	l.assertNoOpenTx("RefundOrder")
	l.refundReq = req
	return &b.OrderResp{
		Base:             errno.OkBaseResp(),
		OrderNo:          req.OrderNo,
		Status:           "REFUNDED",
		OrderType:        "INPATIENT",
		ExternalRef:      "STL_TEST",
		BalancePaidCents: 5000,
	}, nil
}

func (l *ledgerStub) CancelOrder(
	_ context.Context, req *b.CancelOrderReq,
) (*b.OrderResp, error) {
	l.assertNoOpenTx("CancelOrder")
	l.cancelCalls++
	l.cancelOrder = append(l.cancelOrder, req.OrderNo)
	return &b.OrderResp{Base: errno.OkBaseResp(), OrderNo: req.OrderNo, Status: "CANCELLED"}, nil
}

func (l *ledgerStub) ListOrders(
	_ context.Context, req *b.ListOrdersReq,
) (*b.ListOrdersResp, error) {
	l.assertNoOpenTx("ListOrders")
	return &b.ListOrdersResp{
		Base: errno.OkBaseResp(),
		Orders: []*b.OrderSummary{{
			OrderNo: "ORD_INPATIENT", SessionId: "ENC_1",
			TotalAmountCents: 5000, BalancePaidCents: 5000, Status: "PAID",
			OrderType: "INPATIENT", ExternalRef: "STL_TEST",
		}},
	}, nil
}

func newTestService(t *testing.T) (*Service, *ledgerStub) {
	t.Helper()
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	_, err = db.Exec(`
CREATE TABLE inpatient_price_rules (
 price_record_id TEXT PRIMARY KEY, item_code TEXT, category TEXT, billing_mode TEXT,
 unit_price_cents INTEGER, charge_trigger TEXT, department TEXT, ward_id TEXT,
 bed_class TEXT, nursing_level TEXT, doctor_title TEXT, effective_from_ms INTEGER,
 effective_until_ms INTEGER, status TEXT, version INTEGER, created_by TEXT,
 approved_by TEXT, included_item_codes_json TEXT, admission_day_charge INTEGER,
 discharge_day_charge INTEGER, transfer_day_charge INTEGER, partial_day_mode TEXT,
 auto_bill INTEGER, created_at_ms INTEGER, request_id TEXT UNIQUE
);
CREATE TABLE inpatient_charges (
 charge_id TEXT PRIMARY KEY, encounter_no TEXT, patient_id TEXT, source_type TEXT,
 source_id TEXT, item_code TEXT, category TEXT, billing_mode TEXT, quantity INTEGER,
 unit_price_cents INTEGER, amount_cents INTEGER, price_record_id TEXT,
 price_version INTEGER, charge_trigger TEXT, status TEXT, effective_at_ms INTEGER,
 created_by TEXT, created_at_ms INTEGER, request_id TEXT UNIQUE, dedupe_key TEXT UNIQUE
);
CREATE TABLE inpatient_settlements (
 settlement_id TEXT PRIMARY KEY, encounter_no TEXT, patient_id TEXT, version INTEGER,
 total_charge_cents INTEGER, paid_cents INTEGER, refunded_cents INTEGER,
 net_due_cents INTEGER, status TEXT, billing_order_no TEXT UNIQUE, snapshot_json TEXT,
 request_id TEXT UNIQUE, created_by TEXT, created_at_ms INTEGER, updated_at_ms INTEGER
);
CREATE TABLE inpatient_charge_adjustments (
 adjustment_id TEXT PRIMARY KEY, encounter_no TEXT, patient_id TEXT, charge_id TEXT,
 adjustment_type TEXT, adjustment_value INTEGER, original_amount_cents INTEGER,
 adjustment_cents INTEGER, final_amount_cents INTEGER, status TEXT, reason TEXT,
 evidence_json TEXT, approval_id TEXT, request_id TEXT UNIQUE, requested_by TEXT,
 approved_by TEXT, created_at_ms INTEGER
);`)
	if err != nil {
		t.Fatal(err)
	}
	ledger := &ledgerStub{db: db}
	service := New(db, ledger)
	service.now = func() time.Time { return time.UnixMilli(1_700_000_000_000) }
	service.id = func(prefix string) string { return prefix + "TEST" }
	return service, ledger
}

func TestPriceChargeAndSettlementStayInMedicalRecordAssistant(t *testing.T) {
	service, ledger := newTestService(t)
	rule, err := service.CreatePriceRule(t.Context(), &mra.CreateInpatientPriceRuleReq{
		ItemCode: "BED_FEE", Category: "BED", BillingMode: "PER_DAY",
		UnitPriceCents: 5000, ChargeTrigger: "BED_OCCUPANCY",
		EffectiveFromMs: 1_600_000_000_000, RequestId: "REQ_PRICE",
		OperatorId: "TECH_ADMIN", ApprovedBy: "PRICE_APPROVER",
		ApprovalId: "APPROVAL_PRICE", AdmissionDayCharge: true,
		DischargeDayCharge: true, TransferDayCharge: true,
		PartialDayMode: "FULL_DAY", AutoBill: true,
	})
	if err != nil || rule.PriceRecordId == "" || rule.UnitPriceCents != 5000 {
		t.Fatalf("create price rule = %+v, %v", rule, err)
	}

	charge, err := service.CreateCharge(t.Context(), ChargeInput{
		PatientID: "P", EncounterNo: "ENC_1", SourceType: "BED_OCCUPANCY",
		SourceID: "BED_1", Department: "内科", WardID: "WARD_1",
		BedClass: "STANDARD", NursingLevel: "LEVEL_2", DoctorTitle: "ATTENDING",
		ItemCode: "BED_FEE", ChargeTrigger: "BED_OCCUPANCY", Quantity: 1,
		EffectiveAtMs: 1_700_000_000_000, RequestID: "REQ_CHARGE", OperatorID: "NURSE_1",
	})
	if err != nil || charge.ChargeId != "CHG_TEST" || charge.AmountCents != 5000 {
		t.Fatalf("create charge = %+v, %v", charge, err)
	}

	settlement, err := service.CreateSettlement(t.Context(), SettlementInput{
		PatientID: "P", EncounterNo: "ENC_1", RequestID: "REQ_SETTLE", OperatorID: "NURSE_1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if settlement.SettlementId != "STL_TEST" ||
		settlement.BillingOrderNo != "ORD_INPATIENT" ||
		settlement.Status != "SETTLED" || settlement.NetDueCents != 0 ||
		settlement.PaidCents != 5000 {
		t.Fatalf("settlement = %+v", settlement)
	}
	if ledger.createCalls != 1 || ledger.createReq == nil ||
		ledger.createReq.OrderType != "INPATIENT" ||
		ledger.createReq.ExternalRef != settlement.SettlementId ||
		ledger.createReq.SessionId != "ENC_1" || ledger.createReq.TotalAmountCents != 5000 {
		t.Fatalf("ledger create request calls=%d req=%+v", ledger.createCalls, ledger.createReq)
	}
	var localSettlements int
	if err := service.db.QueryRow(
		"SELECT COUNT(*) FROM inpatient_settlements WHERE settlement_id=? AND billing_order_no=?",
		settlement.SettlementId, "ORD_INPATIENT",
	).Scan(&localSettlements); err != nil || localSettlements != 1 {
		t.Fatalf("local settlement count=%d err=%v", localSettlements, err)
	}
}

func TestAdjustmentStaysLocalAndCancelsInvalidatedLedgerOrder(t *testing.T) {
	service, ledger := newTestService(t)
	ledger.createStatus = "UNPAID"
	if _, err := service.CreatePriceRule(t.Context(), &mra.CreateInpatientPriceRuleReq{
		ItemCode: "BED_FEE", Category: "BED", BillingMode: "PER_DAY",
		UnitPriceCents: 5000, ChargeTrigger: "BED_OCCUPANCY",
		EffectiveFromMs: 1_600_000_000_000, RequestId: "REQ_PRICE",
		OperatorId: "TECH_ADMIN", ApprovedBy: "PRICE_APPROVER",
		ApprovalId: "APPROVAL_PRICE", AdmissionDayCharge: true,
		DischargeDayCharge: true, TransferDayCharge: true,
		PartialDayMode: "FULL_DAY", AutoBill: true,
	}); err != nil {
		t.Fatal(err)
	}
	charge, err := service.CreateCharge(t.Context(), ChargeInput{
		PatientID: "P", EncounterNo: "ENC_1", SourceType: "BED_OCCUPANCY",
		SourceID: "BED_1", Department: "内科", WardID: "WARD_1",
		BedClass: "STANDARD", NursingLevel: "LEVEL_2", DoctorTitle: "ATTENDING",
		ItemCode: "BED_FEE", ChargeTrigger: "BED_OCCUPANCY", Quantity: 1,
		EffectiveAtMs: 1_700_000_000_000, RequestID: "REQ_CHARGE", OperatorID: "NURSE_1",
	})
	if err != nil {
		t.Fatal(err)
	}
	settlement, err := service.CreateSettlement(t.Context(), SettlementInput{
		PatientID: "P", EncounterNo: "ENC_1", RequestID: "REQ_SETTLE", OperatorID: "NURSE_1",
	})
	if err != nil || settlement.BillingOrderNo != "ORD_INPATIENT" ||
		settlement.Status != "PRE_SETTLED" {
		t.Fatalf("settlement=%+v err=%v", settlement, err)
	}
	adjustment, err := service.CreateAdjustment(t.Context(), AdjustmentInput{
		PatientID: "P", EncounterNo: "ENC_1", ChargeID: charge.ChargeId,
		AdjustmentType: "FINAL_AMOUNT", AdjustmentValue: 4000,
		Reason: "审批减免", EvidenceJSON: `{"case":"CASE-1"}`,
		ApprovalID: "APPROVAL_ADJ", RequestID: "REQ_ADJ",
		RequestedBy: "CASHIER_1", ApprovedBy: "SUPERVISOR_1",
	})
	if err != nil || adjustment.FinalAmountCents != 4000 ||
		adjustment.AdjustmentCents != -1000 {
		t.Fatalf("adjustment=%+v err=%v", adjustment, err)
	}
	if ledger.cancelCalls != 1 || len(ledger.cancelOrder) != 1 ||
		ledger.cancelOrder[0] != "ORD_INPATIENT" {
		t.Fatalf("invalidated order cancellation calls=%d orders=%v",
			ledger.cancelCalls, ledger.cancelOrder)
	}
	var settlementStatus string
	if err = service.db.QueryRow(
		"SELECT status FROM inpatient_settlements WHERE settlement_id=?",
		settlement.SettlementId,
	).Scan(&settlementStatus); err != nil || settlementStatus != "INVALIDATED" {
		t.Fatalf("settlement status=%q err=%v", settlementStatus, err)
	}
	var localAdjustments int
	if err = service.db.QueryRow(
		"SELECT COUNT(*) FROM inpatient_charge_adjustments WHERE adjustment_id=?",
		adjustment.AdjustmentId,
	).Scan(&localAdjustments); err != nil || localAdjustments != 1 {
		t.Fatalf("local adjustment count=%d err=%v", localAdjustments, err)
	}
}
