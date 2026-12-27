package biz

import (
	"context"
	"testing"

	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/base"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing"
	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/contract"
	"github.com/neu-software-practice/unmanned-hospital/pkg/dualcontrol"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordassistant/inpatientbilling"
)

type inpatientBillingRecorder struct {
	priceReq      *mra.CreateInpatientPriceRuleReq
	price         *mra.InpatientPriceRuleDTO
	resolveReq    *inpatientbilling.ChargeInput
	resolve       *mra.ResolveInpatientPriceResp
	chargeReq     *inpatientbilling.ChargeInput
	charge        *mra.InpatientChargeDTO
	adjustReq     *inpatientbilling.AdjustmentInput
	adjust        *mra.InpatientChargeAdjustmentDTO
	settlementReq *inpatientbilling.SettlementInput
	settlement    *mra.InpatientSettlementDTO
	refundReq     *billing.RefundOrderReq
	refund        *billing.OrderResp
	refundCalls   int
	listReq       *mra.ListInpatientBillingReq
	list          *mra.ListInpatientBillingResp
}

func (f *inpatientBillingRecorder) CreatePriceRule(
	_ context.Context, req *mra.CreateInpatientPriceRuleReq,
) (*mra.InpatientPriceRuleDTO, error) {
	f.priceReq = req
	return f.price, nil
}

func (f *inpatientBillingRecorder) ResolvePrice(
	_ context.Context, req inpatientbilling.ChargeInput,
) (*mra.ResolveInpatientPriceResp, error) {
	f.resolveReq = &req
	return f.resolve, nil
}

func (f *inpatientBillingRecorder) CreateCharge(
	_ context.Context, req inpatientbilling.ChargeInput,
) (*mra.InpatientChargeDTO, error) {
	f.chargeReq = &req
	return f.charge, nil
}

func (f *inpatientBillingRecorder) CreateAdjustment(
	_ context.Context, req inpatientbilling.AdjustmentInput,
) (*mra.InpatientChargeAdjustmentDTO, error) {
	f.adjustReq = &req
	return f.adjust, nil
}

func (*inpatientBillingRecorder) CreateAutomaticCharges(
	context.Context, inpatientbilling.AutomaticInput,
) ([]*mra.InpatientChargeDTO, error) {
	panic("unexpected inpatient automatic charge")
}

func (f *inpatientBillingRecorder) CreateSettlement(
	_ context.Context, req inpatientbilling.SettlementInput,
) (*mra.InpatientSettlementDTO, error) {
	f.settlementReq = &req
	return f.settlement, nil
}

func (f *inpatientBillingRecorder) List(
	_ context.Context, patientID, encounterNo string, limit, offset int32,
) (*mra.ListInpatientBillingResp, error) {
	f.listReq = &mra.ListInpatientBillingReq{
		PatientId: patientID, EncounterNo: encounterNo,
		Limit: limit, Offset: offset,
	}
	if f.list != nil {
		return f.list, nil
	}
	return &mra.ListInpatientBillingResp{Base: &base.BaseResp{Code: 0}}, nil
}

func (f *inpatientBillingRecorder) RefundBillingOrder(
	_ context.Context, orderNo, patientID, encounterNo, reason string,
) (*billing.OrderResp, error) {
	f.refundReq = &billing.RefundOrderReq{
		OrderNo: orderNo, PatientId: patientID, Reason: reason,
		InpatientRefundAuthorized: true,
	}
	f.refundCalls++
	return f.refund, nil
}

type pricingOrganization struct {
	OrganizationStore
}

type pricingFacility struct {
	FacilityStore
	bed *mra.BedDTO
}

type historicalBillingDimensionsStub struct {
	InpatientStore
	dims      *contract.InpatientBillingDimensions
	requestAt int64
}

func (s *historicalBillingDimensionsStub) ResolveInpatientBillingDimensions(
	_ context.Context, _ string, atMS int64,
) (*contract.InpatientBillingDimensions, error) {
	s.requestAt = atMS
	item := *s.dims
	return &item, nil
}

type refundAuditOrganization struct {
	pricingOrganization
	calls            int
	actorID          string
	secondaryActorID string
	orderNo          string
	patientID        string
	encounterNo      string
	reason           string
	requestID        string
}

type approvedDualControlStore struct {
	approval *mra.DualControlApprovalDTO
	marked   int
}

func (s *approvedDualControlStore) CreateDualControlApproval(
	context.Context, *mra.DualControlApprovalDTO, string, string,
) (*mra.DualControlApprovalDTO, error) {
	return nil, errno.ErrInvalidParam
}

func (s *approvedDualControlStore) GetDualControlApproval(
	context.Context, string,
) (*mra.DualControlApprovalDTO, error) {
	item := *s.approval
	return &item, nil
}

func (s *approvedDualControlStore) DecideDualControlApproval(
	context.Context, string, int64, string, string, string, string, int64,
) (*mra.DualControlApprovalDTO, error) {
	return nil, errno.ErrInvalidParam
}

func (s *approvedDualControlStore) MarkDualControlApprovalApplied(
	_ context.Context, _, _, requestID string,
) (*mra.DualControlApprovalDTO, error) {
	s.marked++
	item := *s.approval
	item.Status = "APPLIED"
	item.ApplicationRequestId = requestID
	s.approval = &item
	return &item, nil
}

func approvedRefundControl(
	t *testing.T, resourceID, payload string,
) *approvedDualControlStore {
	t.Helper()
	hash, err := dualcontrol.Hash([]byte(payload))
	if err != nil {
		t.Fatal(err)
	}
	return &approvedDualControlStore{approval: &mra.DualControlApprovalDTO{
		ApprovalId: "APPROVAL_REFUND", Action: approvalInpatientRefund,
		ResourceType: "billing_order", ResourceId: resourceID, PayloadHash: hash,
		Status: "APPROVED", RequestedBy: "CASHIER_1", DecidedBy: "CASHIER_2",
		Version: 2, ExpiresAtMs: 9_999_999_999_999,
	}}
}

func approvedAdjustmentControl(
	t *testing.T, chargeID, payload string,
) *approvedDualControlStore {
	t.Helper()
	hash, err := dualcontrol.Hash([]byte(payload))
	if err != nil {
		t.Fatal(err)
	}
	return &approvedDualControlStore{approval: &mra.DualControlApprovalDTO{
		ApprovalId: "APPROVAL_ADJUST", Action: approvalPriceAdjust,
		ResourceType: "inpatient_charge", ResourceId: chargeID, PayloadHash: hash,
		Status: "APPROVED", RequestedBy: "CASHIER_1", DecidedBy: "SUPERVISOR_1",
		Version: 2, ExpiresAtMs: 9_999_999_999_999,
	}}
}

func (s *refundAuditOrganization) RecordInpatientRefundAudit(
	_ context.Context,
	actorID, secondaryActorID, orderNo, patientID, encounterNo, reason, requestID string,
) error {
	s.calls++
	s.actorID = actorID
	s.secondaryActorID = secondaryActorID
	s.orderNo = orderNo
	s.patientID = patientID
	s.encounterNo = encounterNo
	s.reason = reason
	s.requestID = requestID
	return nil
}

func (p pricingFacility) GetBed(context.Context, string) (*mra.BedDTO, error) {
	return p.bed, nil
}

func (pricingOrganization) GetStaffAuthorization(
	_ context.Context, staffID, _, _ string, _ string, _ int64,
) (bool, []string, *mra.StaffCredentialDTO, error) {
	credential := &mra.StaffCredentialDTO{StaffId: staffID}
	if staffID == "DOC_1" {
		credential.ProfessionalTitle = "主任医师"
	}
	return true, []string{"test"}, credential, nil
}

func TestResolveInpatientPriceDelegatesToBillingAuthority(t *testing.T) {
	billingClient := &inpatientBillingRecorder{
		resolve: &mra.ResolveInpatientPriceResp{
			Base: &base.BaseResp{Code: 0}, PriceRecordId: "PRICE_WARD",
			ItemCode: "NURSING", Category: "NURSING", BillingMode: "DAILY",
			UnitPriceCents: 1800, TotalPriceCents: 3600,
			ExplanationJson: `{"matched_price_record_id":"PRICE_WARD"}`,
		},
	}
	encounters := &patientEncounterStore{
		encounter: &mra.EncounterDTO{
			EncounterNo: "ENC_1", PatientId: "P1", Department: "内科",
			WardId: "WARD_1", BedId: "BED_1", NursingLevel: "LEVEL_1",
			AttendingDoctorId: "DOC_1",
		},
	}
	service := NewService(Dependencies{
		Encounters: encounters, Organization: pricingOrganization{},
		Facilities: pricingFacility{bed: &mra.BedDTO{
			BedId: "BED_1", IsolationKind: "CONTACT", BedClass: "VIP",
		}},
		InpatientBilling: billingClient,
	})
	response, err := service.ResolveInpatientPrice(t.Context(),
		&mra.ResolveInpatientPriceReq{
			EncounterNo: "ENC_1", ItemCode: "NURSING", ChargeTrigger: "DAILY",
			Quantity: 2, AtMs: 1000, OperatorId: "CASHIER_1",
		})
	if err != nil || response.PriceRecordId != "PRICE_WARD" ||
		response.UnitPriceCents != 1800 || response.TotalPriceCents != 3600 {
		t.Fatalf("resolution=%+v err=%v", response, err)
	}
	if billingClient.resolveReq == nil ||
		billingClient.resolveReq.PatientID != "P1" ||
		billingClient.resolveReq.EncounterNo != "ENC_1" ||
		billingClient.resolveReq.Department != "内科" ||
		billingClient.resolveReq.WardID != "WARD_1" ||
		billingClient.resolveReq.BedClass != "VIP" ||
		billingClient.resolveReq.NursingLevel != "LEVEL_1" ||
		billingClient.resolveReq.DoctorTitle != "主任医师" {
		t.Fatalf("billing request context=%+v", billingClient.resolveReq)
	}
}

func TestBedClassDoesNotReuseIsolationKind(t *testing.T) {
	if got := bedClass(&mra.BedDTO{
		IsolationKind: "CONTACT", BedClass: "VIP",
	}); got != "VIP" {
		t.Fatalf("bed class=%q, want explicit VIP class", got)
	}
}

func TestInpatientPriceResolutionUsesHistoricalBillingDimensions(t *testing.T) {
	billingClient := &inpatientBillingRecorder{
		resolve: &mra.ResolveInpatientPriceResp{
			Base: &base.BaseResp{Code: 0}, PriceRecordId: "PRICE_HISTORY",
			ItemCode: "BED_FEE", Category: "BED", BillingMode: "PER_DAY",
			UnitPriceCents: 5500, TotalPriceCents: 5500,
		},
	}
	dimensions := &historicalBillingDimensionsStub{
		dims: &contract.InpatientBillingDimensions{
			Department: "内科历史", WardID: "WARD_HISTORY",
			BedID: "BED_HISTORY", BedClass: "VIP_HISTORY",
			NursingLevel: "LEVEL_HISTORY", AttendingDoctorID: "DOC_HISTORY",
			DoctorTitle: "主治医师历史",
		},
	}
	service := NewService(Dependencies{
		Encounters: &patientEncounterStore{encounter: &mra.EncounterDTO{
			EncounterNo: "ENC_1", PatientId: "P1", Department: "内科当前",
			WardId: "WARD_CURRENT", BedId: "BED_CURRENT",
			NursingLevel: "LEVEL_CURRENT", AttendingDoctorId: "DOC_CURRENT",
		}},
		Facilities: pricingFacility{bed: &mra.BedDTO{
			BedId: "BED_CURRENT", BedClass: "STANDARD_CURRENT",
		}},
		Organization: pricingOrganization{}, InpatientBilling: billingClient,
		Inpatient: dimensions,
	})

	_, err := service.ResolveInpatientPrice(
		t.Context(), &mra.ResolveInpatientPriceReq{
			EncounterNo: "ENC_1", ItemCode: "BED_FEE",
			ChargeTrigger: "BED_OCCUPANCY", Quantity: 1, AtMs: 150,
			OperatorId: "CASHIER_1",
		},
	)
	if err != nil {
		t.Fatalf("resolve historical price: %v", err)
	}
	request := billingClient.resolveReq
	if request == nil || dimensions.requestAt != 150 ||
		request.Department != "内科历史" ||
		request.WardID != "WARD_HISTORY" ||
		request.BedClass != "VIP_HISTORY" ||
		request.NursingLevel != "LEVEL_HISTORY" ||
		request.DoctorTitle != "主治医师历史" {
		t.Fatalf("historical billing request=%+v resolved_at=%d",
			request, dimensions.requestAt)
	}
}

func TestAutomaticInpatientChargePersistsOnlyInBilling(t *testing.T) {
	billingClient := &inpatientBillingRecorder{
		charge: &mra.InpatientChargeDTO{
			ChargeId: "ICHG_1", EncounterNo: "ENC_1", PatientId: "P1",
			SourceType: "ADMISSION", SourceId: "ADM_1", ItemCode: "BED_FEE",
			Category: "BED", BillingMode: "PER_DAY", Quantity: 2,
			UnitPriceCents: 5000, AmountCents: 10_000,
			PriceRecordId: "PRICE_1", PriceVersion: 3, ChargeTrigger: "BED_OCCUPANCY",
			Status: "ACTIVE", EffectiveAtMs: 2000, CreatedBy: "CASHIER_1",
			CreatedAtMs: 2100,
		},
	}
	service := NewService(Dependencies{
		Encounters: &patientEncounterStore{encounter: &mra.EncounterDTO{
			EncounterNo: "ENC_1", PatientId: "P1", Department: "内科",
			WardId: "WARD_1", BedId: "BED_1", NursingLevel: "LEVEL_1",
			AttendingDoctorId: "DOC_1",
		}},
		Organization: pricingOrganization{}, InpatientBilling: billingClient,
	})
	response, err := service.CreateAutomaticInpatientCharge(t.Context(),
		&mra.CreateAutomaticInpatientChargeReq{
			EncounterNo: "ENC_1", SourceType: "ADMISSION", SourceId: "ADM_1",
			ItemCode: "BED_FEE", ChargeTrigger: "BED_OCCUPANCY", Quantity: 2,
			EffectiveAtMs: 2000, RequestId: "CHARGE_REQ_1", OperatorId: "CASHIER_1",
		})
	if err != nil || response.Charge.RecordId != "ICHG_1" ||
		response.Charge.AmountCents != 10_000 {
		t.Fatalf("charge response=%+v err=%v", response, err)
	}
	if billingClient.chargeReq == nil ||
		billingClient.chargeReq.PatientID != "P1" ||
		billingClient.chargeReq.DoctorTitle != "主任医师" ||
		billingClient.chargeReq.RequestID != "CHARGE_REQ_1" {
		t.Fatalf("billing charge request=%+v", billingClient.chargeReq)
	}
}

func TestInpatientSettlementDelegatesToBillingOrder(t *testing.T) {
	billingClient := &inpatientBillingRecorder{
		settlement: &mra.InpatientSettlementDTO{
			SettlementId: "ISET_1", EncounterNo: "ENC_1", PatientId: "P1",
			Version: 2, TotalChargeCents: 12_000, PaidCents: 11_000,
			NetDueCents: 1000, Status: "PRE_SETTLED",
			BillingOrderNo: "PAY_1", CreatedAtMs: 3000, UpdatedAtMs: 3000,
		},
	}
	service := NewService(Dependencies{
		Encounters: &patientEncounterStore{encounter: &mra.EncounterDTO{
			EncounterNo: "ENC_1", PatientId: "P1", WardId: "WARD_1",
		}},
		Organization: pricingOrganization{}, InpatientBilling: billingClient,
	})
	response, err := service.CreateInpatientSettlement(t.Context(),
		&mra.CreateInpatientSettlementReq{
			EncounterNo: "ENC_1", RequestId: "SETTLE_REQ_1", OperatorId: "CASHIER_1",
		})
	if err != nil || response.Settlement.RecordId != "ISET_1" ||
		response.Settlement.Status != "PRE_SETTLED" {
		t.Fatalf("settlement response=%+v err=%v", response, err)
	}
	if billingClient.settlementReq == nil ||
		billingClient.settlementReq.PatientID != "P1" ||
		billingClient.settlementReq.RequestID != "SETTLE_REQ_1" {
		t.Fatalf("billing settlement request=%+v", billingClient.settlementReq)
	}
}

func TestInpatientRefundRequiresTwoAuthorizedStaffAndDelegatesToBilling(t *testing.T) {
	billingClient := &inpatientBillingRecorder{
		refund: &billing.OrderResp{
			Base: &base.BaseResp{Code: 0}, OrderNo: "PAY_1", Status: "REFUNDED",
			BalancePaidCents: 10_000, CurrentBalanceCents: 10_000,
		},
		list: &mra.ListInpatientBillingResp{
			Base: &base.BaseResp{Code: 0},
			Orders: []*mra.InpatientBillingOrderDTO{{
				OrderNo: "PAY_1", SessionId: "ENC_1", OrderType: "INPATIENT",
				Status: "PAID",
			}},
		},
	}
	organization := &refundAuditOrganization{}
	dualControl := approvedRefundControl(t, "PAY_1",
		`{"billing_order_no":"PAY_1","encounter_no":"ENC_1","patient_id":"P1","reason":"出院结算更正"}`)
	service := NewService(Dependencies{
		Encounters: &patientEncounterStore{encounter: &mra.EncounterDTO{
			EncounterNo: "ENC_1", PatientId: "P1", WardId: "WARD_1",
		}},
		Organization: organization, InpatientBilling: billingClient,
		DualControl: dualControl,
	})
	response, err := service.RefundInpatientBillingOrder(t.Context(),
		&mra.RefundInpatientBillingOrderReq{
			BillingOrderNo: "PAY_1", PatientId: "P1", EncounterNo: "ENC_1",
			Reason: "出院结算更正", ApprovalId: "APPROVAL_REFUND",
			RequestId: "REFUND_REQ_1", OperatorId: "CASHIER_1",
		})
	if err != nil || response.Status != "REFUNDED" ||
		response.RefundedCents != 10_000 ||
		billingClient.refundReq == nil || !billingClient.refundReq.InpatientRefundAuthorized {
		t.Fatalf("refund response=%+v request=%+v err=%v",
			response, billingClient.refundReq, err)
	}
	if organization.calls != 1 ||
		organization.actorID != "CASHIER_1" ||
		organization.secondaryActorID != "CASHIER_2" ||
		organization.orderNo != "PAY_1" ||
		organization.patientID != "P1" ||
		organization.encounterNo != "ENC_1" ||
		organization.reason != "出院结算更正" ||
		organization.requestID != "REFUND_REQ_1" {
		t.Fatalf("refund audit authorization=%+v", organization)
	}
	if dualControl.marked != 1 || dualControl.approval.Status != "APPLIED" {
		t.Fatalf("refund approval was not consumed: %+v", dualControl)
	}
	reused, err := service.RefundInpatientBillingOrder(
		t.Context(), &mra.RefundInpatientBillingOrderReq{
			BillingOrderNo: "PAY_1", PatientId: "P1", EncounterNo: "ENC_1",
			Reason: "出院结算更正", ApprovalId: "APPROVAL_REFUND",
			RequestId: "REFUND_REQ_REUSED", OperatorId: "CASHIER_1",
		},
	)
	if errno.CodeOf(err) != errno.ErrInvalidParam.Code || reused != nil ||
		billingClient.refundCalls != 1 {
		t.Fatalf("reused approval response=%+v calls=%d err=%v",
			reused, billingClient.refundCalls, err)
	}
}

func TestInpatientRefundRejectsOrderFromAnotherEncounter(t *testing.T) {
	billingClient := &inpatientBillingRecorder{
		list: &mra.ListInpatientBillingResp{
			Base: &base.BaseResp{Code: 0},
			Orders: []*mra.InpatientBillingOrderDTO{{
				OrderNo: "PAY_OTHER", SessionId: "ENC_OTHER", OrderType: "INPATIENT",
				Status: "PAID",
			}},
		},
		refund: &billing.OrderResp{
			Base: &base.BaseResp{Code: 0}, OrderNo: "PAY_OTHER", Status: "REFUNDED",
			BalancePaidCents: 10_000,
		},
	}
	service := NewService(Dependencies{
		Encounters: &patientEncounterStore{encounter: &mra.EncounterDTO{
			EncounterNo: "ENC_1", PatientId: "P1", WardId: "WARD_1",
		}},
		Organization: pricingOrganization{}, InpatientBilling: billingClient,
	})

	_, err := service.RefundInpatientBillingOrder(
		t.Context(), &mra.RefundInpatientBillingOrderReq{
			BillingOrderNo: "PAY_OTHER", PatientId: "P1", EncounterNo: "ENC_1",
			Reason: "跨住院退款", ApprovalId: "APPROVAL_CROSS",
			RequestId: "REFUND_CROSS_ENC", OperatorId: "CASHIER_1",
		},
	)
	if errno.CodeOf(err) != errno.ErrNotFound.Code {
		t.Fatalf("error=%v, want order-not-in-encounter rejection", err)
	}
	if billingClient.refundReq != nil {
		t.Fatalf("cross-encounter refund reached billing: %+v", billingClient.refundReq)
	}
}

func TestInpatientRefundFailsClosedWithoutDurableAuditStore(t *testing.T) {
	billingClient := &inpatientBillingRecorder{
		list: &mra.ListInpatientBillingResp{
			Base: &base.BaseResp{Code: 0},
			Orders: []*mra.InpatientBillingOrderDTO{{
				OrderNo: "PAY_AUDIT_REQUIRED", SessionId: "ENC_1",
				OrderType: "INPATIENT", Status: "PAID",
			}},
		},
		refund: &billing.OrderResp{
			Base: &base.BaseResp{Code: 0}, OrderNo: "PAY_AUDIT_REQUIRED",
			Status: "REFUNDED",
		},
	}
	service := NewService(Dependencies{
		Encounters: &patientEncounterStore{encounter: &mra.EncounterDTO{
			EncounterNo: "ENC_1", PatientId: "P1", WardId: "WARD_1",
		}},
		Organization: pricingOrganization{}, InpatientBilling: billingClient,
		DualControl: approvedRefundControl(t, "PAY_AUDIT_REQUIRED",
			`{"billing_order_no":"PAY_AUDIT_REQUIRED","encounter_no":"ENC_1","patient_id":"P1","reason":"缺少审计存储"}`),
	})

	_, err := service.RefundInpatientBillingOrder(
		t.Context(), &mra.RefundInpatientBillingOrderReq{
			BillingOrderNo: "PAY_AUDIT_REQUIRED", PatientId: "P1",
			EncounterNo: "ENC_1", Reason: "缺少审计存储",
			ApprovalId: "APPROVAL_REFUND", RequestId: "REFUND_NO_AUDIT",
			OperatorId: "CASHIER_1",
		},
	)
	if errno.CodeOf(err) != errno.ErrInternal.Code || billingClient.refundReq != nil {
		t.Fatalf("error=%v refund_request=%+v", err, billingClient.refundReq)
	}
}

func TestInpatientRefundRejectsApprovalForDifferentPayload(t *testing.T) {
	billingClient := &inpatientBillingRecorder{
		list: &mra.ListInpatientBillingResp{
			Base: &base.BaseResp{Code: 0},
			Orders: []*mra.InpatientBillingOrderDTO{{
				OrderNo: "PAY_1", SessionId: "ENC_1", OrderType: "INPATIENT",
				Status: "PAID",
			}},
		},
	}
	dualControl := approvedRefundControl(t, "PAY_1",
		`{"billing_order_no":"PAY_1","encounter_no":"ENC_1","patient_id":"P1","reason":"批准的原因"}`)
	service := NewService(Dependencies{
		Encounters: &patientEncounterStore{encounter: &mra.EncounterDTO{
			EncounterNo: "ENC_1", PatientId: "P1", WardId: "WARD_1",
		}},
		Organization: &refundAuditOrganization{}, InpatientBilling: billingClient,
		DualControl: dualControl,
	})
	_, err := service.RefundInpatientBillingOrder(
		t.Context(), &mra.RefundInpatientBillingOrderReq{
			BillingOrderNo: "PAY_1", PatientId: "P1", EncounterNo: "ENC_1",
			Reason: "被篡改的原因", ApprovalId: "APPROVAL_REFUND",
			RequestId: "REFUND_MISMATCH", OperatorId: "CASHIER_1",
		},
	)
	if errno.CodeOf(err) != errno.ErrInvalidParam.Code ||
		billingClient.refundReq != nil || dualControl.marked != 0 {
		t.Fatalf("error=%v refund=%+v control=%+v", err, billingClient.refundReq, dualControl)
	}
}

func TestInpatientAdjustmentRequiresApprovedImmutablePayload(t *testing.T) {
	billingClient := &inpatientBillingRecorder{
		adjust: &mra.InpatientChargeAdjustmentDTO{
			AdjustmentId: "ADJ_1", EncounterNo: "ENC_1", PatientId: "P1",
			ChargeId: "CHARGE_1", AdjustmentType: "FINAL_AMOUNT",
			OriginalAmountCents: 10_000, AdjustmentCents: -2_000,
			FinalAmountCents: 8_000, Status: "APPLIED",
			ApprovalId: "APPROVAL_ADJUST", RequestedBy: "CASHIER_1",
			ApprovedBy: "SUPERVISOR_1",
		},
	}
	payload := `{"adjustment_type":"FINAL_AMOUNT","adjustment_value":8000,` +
		`"charge_id":"CHARGE_1","encounter_no":"ENC_1","evidence_json":"{}",` +
		`"patient_id":"P1","reason":"院领导审批减免"}`
	dualControl := approvedAdjustmentControl(t, "CHARGE_1", payload)
	service := NewService(Dependencies{
		Encounters: &patientEncounterStore{encounter: &mra.EncounterDTO{
			EncounterNo: "ENC_1", PatientId: "P1", WardId: "WARD_1",
		}},
		Organization: pricingOrganization{}, InpatientBilling: billingClient,
		DualControl: dualControl,
	})
	response, err := service.CreateInpatientChargeAdjustment(
		t.Context(), &mra.CreateInpatientChargeAdjustmentReq{
			EncounterNo: "ENC_1", ChargeId: "CHARGE_1",
			AdjustmentType: "FINAL_AMOUNT", AdjustmentValue: 8000,
			Reason: "院领导审批减免", EvidenceJson: `{}`,
			ApprovalId: "APPROVAL_ADJUST", RequestId: "ADJUST_REQ",
			OperatorId: "CASHIER_1",
		},
	)
	if err != nil || response.Adjustment == nil ||
		response.Adjustment.FinalAmountCents != 8000 ||
		billingClient.adjustReq == nil ||
		billingClient.adjustReq.ApprovedBy != "SUPERVISOR_1" ||
		dualControl.marked != 1 {
		t.Fatalf("adjustment response=%+v billing=%+v approval=%+v err=%v",
			response, billingClient.adjustReq, dualControl, err)
	}
}

func TestDischargeConfirmationRejectsUnsettledBillingCharges(t *testing.T) {
	clinical := &cpoeClinicalStore{
		record: &mra.InpatientRecordDTO{
			RecordId: "DISCHARGE_1", ResourceType: "DISCHARGE_APPLICATION",
			EncounterNo: "ENC_1", PatientId: "P1", WardId: "WARD_1",
			Status: "REQUESTED", Version: 1, DataJson: `{}`,
		},
	}
	billingClient := &inpatientBillingRecorder{
		list: &mra.ListInpatientBillingResp{
			Base: &base.BaseResp{Code: 0},
			Charges: []*mra.InpatientChargeDTO{{
				ChargeId: "CHARGE_1", EncounterNo: "ENC_1", PatientId: "P1",
				Status: "ACTIVE", AmountCents: 10_000,
			}},
			Settlements: []*mra.InpatientSettlementDTO{{
				SettlementId: "SET_1", Status: "PRE_SETTLED",
				TotalChargeCents: 10_000, NetDueCents: 10_000,
			}},
			Orders: []*mra.InpatientBillingOrderDTO{{
				OrderNo: "PAY_1", OrderType: "INPATIENT",
				Status: "UNPAID", TotalAmountCents: 10_000,
			}},
		},
	}
	service := NewService(Dependencies{
		Clinical: clinical, Access: encounterAccessAllowed{},
		Encounters: &patientEncounterStore{encounter: &mra.EncounterDTO{
			EncounterNo: "ENC_1", PatientId: "P1", WardId: "WARD_1",
		}},
		InpatientBilling: billingClient,
	})

	_, err := service.TransitionInpatientRecord(
		t.Context(), &mra.TransitionInpatientRecordReq{
			RecordId: "DISCHARGE_1", Action: "CONFIRM",
			ExpectedVersion: 1, Reason: "准予出院",
			SecondaryActorId: "DOC_2", RequestId: "REQ_DISCHARGE_1",
			DoctorId: "DOC_1",
		},
	)
	if errno.CodeOf(err) != errno.ErrInvalidParam.Code {
		t.Fatalf("error=%v, want unsettled billing rejection", err)
	}
	if clinical.transitions != 0 {
		t.Fatalf("unsettled discharge was transitioned %d times", clinical.transitions)
	}
	if billingClient.listReq == nil ||
		billingClient.listReq.PatientId != "P1" ||
		billingClient.listReq.EncounterNo != "ENC_1" {
		t.Fatalf("billing clearance request=%+v", billingClient.listReq)
	}
}

func TestDischargeConfirmationAllowsPaidBillingCharges(t *testing.T) {
	clinical := &cpoeClinicalStore{
		record: &mra.InpatientRecordDTO{
			RecordId: "DISCHARGE_2", ResourceType: "DISCHARGE_APPLICATION",
			EncounterNo: "ENC_2", PatientId: "P2", WardId: "WARD_2",
			Status: "REQUESTED", Version: 1, DataJson: `{}`,
		},
	}
	billingClient := &inpatientBillingRecorder{
		list: &mra.ListInpatientBillingResp{
			Base: &base.BaseResp{Code: 0},
			Charges: []*mra.InpatientChargeDTO{{
				ChargeId: "CHARGE_2", Status: "ACTIVE", AmountCents: 10_000,
			}},
			Settlements: []*mra.InpatientSettlementDTO{{
				SettlementId: "SET_2", Status: "SETTLED",
				TotalChargeCents: 10_000, PaidCents: 10_000,
			}},
			Orders: []*mra.InpatientBillingOrderDTO{{
				OrderNo: "PAY_2", OrderType: "INPATIENT", Status: "PAID",
				BalancePaidCents: 4000, ChannelPaidCents: 6000,
			}},
		},
	}
	service := NewService(Dependencies{
		Clinical: clinical, Access: encounterAccessAllowed{},
		Encounters: &patientEncounterStore{encounter: &mra.EncounterDTO{
			EncounterNo: "ENC_2", PatientId: "P2", WardId: "WARD_2",
		}},
		InpatientBilling: billingClient,
	})

	response, err := service.TransitionInpatientRecord(
		t.Context(), &mra.TransitionInpatientRecordReq{
			RecordId: "DISCHARGE_2", Action: "CONFIRM",
			ExpectedVersion: 1, Reason: "准予出院",
			SecondaryActorId: "DOC_2", RequestId: "REQ_DISCHARGE_2",
			DoctorId: "DOC_1",
		},
	)
	if err != nil || response.Record.Status != "CONFIRMED" {
		t.Fatalf("settled discharge response=%+v err=%v", response, err)
	}
}
