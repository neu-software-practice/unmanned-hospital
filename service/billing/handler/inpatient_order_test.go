package handler

import (
	"testing"

	b "github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

func inpatientLedgerReq(ref string) *b.CreateAndSettleOrderReq {
	return &b.CreateAndSettleOrderReq{
		PatientId:        "P",
		SessionId:        "ENC_HOSPITAL_1",
		OrderType:        "INPATIENT",
		ExternalRef:      ref,
		TotalAmountCents: 3500,
	}
}

func TestInpatientLedgerOrderIsIdempotentAndDoesNotCallPharmacy(t *testing.T) {
	h, pharmacy := setup(t, 10000)
	req := inpatientLedgerReq("STL_ONE")

	created, err := h.CreateAndSettleOrder(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	if created.Base.Code != 0 || created.OrderType != "INPATIENT" ||
		created.ExternalRef != "STL_ONE" || created.Status != paid ||
		created.PrescriptionId != "" || created.ExamId != "" ||
		created.PickupCode != "" || created.Items == nil || len(created.Items) != 0 {
		t.Fatalf("invalid inpatient ledger order: %+v", created)
	}

	replayed, err := h.CreateAndSettleOrder(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	if replayed.Base.Code != 0 || replayed.OrderNo != created.OrderNo {
		t.Fatalf("inline external reference was not idempotent: %+v", replayed)
	}

	mismatch := inpatientLedgerReq("STL_ONE")
	mismatch.TotalAmountCents++
	if rejected, _ := h.CreateAndSettleOrder(t.Context(), mismatch); rejected.Base.Code != errno.ErrInvalidParam.Code {
		t.Fatalf("changed inpatient ledger payload was accepted: %+v", rejected)
	}

	denied, _ := h.RefundOrder(t.Context(), &b.RefundOrderReq{
		OrderNo: created.OrderNo, PatientId: "P", Reason: "撤销结算",
	})
	if denied.Base.Code != errno.ErrUnauthorized.Code {
		t.Fatalf("inpatient refund bypassed approval gateway: %+v", denied)
	}
	refunded, _ := h.RefundOrder(t.Context(), &b.RefundOrderReq{
		OrderNo: created.OrderNo, PatientId: "P", Reason: "撤销结算",
		InpatientRefundAuthorized: true,
	})
	if refunded.Base.Code != 0 || refunded.Status != refundedStatus {
		t.Fatalf("authorized inpatient refund failed: %+v", refunded)
	}
	if pharmacy.calls != 0 || len(pharmacy.charges) != 0 {
		t.Fatalf("inpatient ledger touched pharmacy: calls=%d charges=%v", pharmacy.calls, pharmacy.charges)
	}
	if len(pharmacy.events) != 0 {
		t.Fatalf("inpatient refund leaked consult.events: %+v", pharmacy.events)
	}
}

const refundedStatus = "REFUNDED"
