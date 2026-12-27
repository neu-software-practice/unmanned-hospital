package gateway

import (
	"context"
	"strings"
	"testing"

	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/cloudwego/kitex/client/callopt"
	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant/medicalrecordassistantservice"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type inpatientSelfcheckCalls struct {
	medicalrecordassistantservice.Client
	audit      *mra.ListInpatientAuditReq
	impact     *mra.PreviewWardStandardImpactReq
	migration  *mra.MigrateInpatientWardStandardReq
	fluid      *mra.GetInpatientFluidBalanceReq
	earlyScore *mra.CalculateInpatientEarlyWarningScoreReq
}

type inpatientPriceBillingCalls struct {
	medicalrecordassistantservice.Client
	request   *mra.CreateInpatientPriceRuleReq
	verifyReq *mra.VerifyDualControlApprovalReq
	markReq   *mra.MarkDualControlApprovalAppliedReq
}

func (c *inpatientPriceBillingCalls) CreateInpatientPriceRule(
	_ context.Context, req *mra.CreateInpatientPriceRuleReq, _ ...callopt.Option,
) (*mra.CreateInpatientPriceRuleResp, error) {
	c.request = req
	return &mra.CreateInpatientPriceRuleResp{
		Base: errno.OkBaseResp(),
		Rule: &mra.InpatientPriceRuleDTO{
			PriceRecordId: "PRICE_1", ItemCode: req.ItemCode,
			Version: 1, CreatedBy: req.OperatorId, ApprovedBy: req.ApprovedBy,
		},
	}, nil
}

func (c *inpatientPriceBillingCalls) VerifyDualControlApproval(
	_ context.Context, req *mra.VerifyDualControlApprovalReq, _ ...callopt.Option,
) (*mra.VerifyDualControlApprovalResp, error) {
	c.verifyReq = req
	return &mra.VerifyDualControlApprovalResp{
		Base: errno.OkBaseResp(), Approval: &mra.DualControlApprovalDTO{
			ApprovalId: req.ApprovalId, Status: "APPROVED",
			DecidedBy: "PRICE_APPROVER",
		},
	}, nil
}

func (c *inpatientPriceBillingCalls) MarkDualControlApprovalApplied(
	_ context.Context, req *mra.MarkDualControlApprovalAppliedReq, _ ...callopt.Option,
) (*mra.MarkDualControlApprovalAppliedResp, error) {
	c.markReq = req
	return &mra.MarkDualControlApprovalAppliedResp{
		Base: errno.OkBaseResp(), Approval: &mra.DualControlApprovalDTO{
			ApprovalId: req.ApprovalId, Status: "APPLIED",
		},
	}, nil
}

func (c *inpatientSelfcheckCalls) ListInpatientAudit(
	_ context.Context, req *mra.ListInpatientAuditReq, _ ...callopt.Option,
) (*mra.ListInpatientAuditResp, error) {
	c.audit = req
	return &mra.ListInpatientAuditResp{
		Base: errno.OkBaseResp(), Events: []*mra.InpatientAuditEventDTO{{
			AuditId: "AUD_1", ActorId: "TECH_ADMIN", Action: req.Action,
			ResourceType: req.ResourceType, ResourceId: req.ResourceId,
		}},
	}, nil
}

func (c *inpatientSelfcheckCalls) PreviewWardStandardImpact(
	_ context.Context, req *mra.PreviewWardStandardImpactReq, _ ...callopt.Option,
) (*mra.PreviewWardStandardImpactResp, error) {
	c.impact = req
	return &mra.PreviewWardStandardImpactResp{
		Base: errno.OkBaseResp(), Impact: &mra.WardStandardImpactDTO{
			StandardId: req.StandardId, WardId: "WARD_1", ActiveEncounters: 3,
			ActiveNursingTasks: 2, ActiveCharges: 4,
			EstimatedImpactAmountCents: 12000, ImpactJson: `{"scope":"ward"}`,
		},
	}, nil
}

func (c *inpatientSelfcheckCalls) MigrateInpatientWardStandard(
	_ context.Context, req *mra.MigrateInpatientWardStandardReq, _ ...callopt.Option,
) (*mra.MigrateInpatientWardStandardResp, error) {
	c.migration = req
	return &mra.MigrateInpatientWardStandardResp{
		Base: errno.OkBaseResp(), Encounter: &mra.EncounterDTO{
			EncounterNo: req.EncounterNo, WardId: "WARD_1", Version: 4,
		},
	}, nil
}

func (c *inpatientSelfcheckCalls) GetInpatientFluidBalance(
	_ context.Context, req *mra.GetInpatientFluidBalanceReq, _ ...callopt.Option,
) (*mra.GetInpatientFluidBalanceResp, error) {
	c.fluid = req
	return &mra.GetInpatientFluidBalanceResp{
		Base: errno.OkBaseResp(), IntakeMl: 2100, OutputMl: 1700, BalanceMl: 400,
		EntryCount: 6, DailyJson: `[{"date":"2026-12-25","balance_ml":400}]`,
	}, nil
}

func (c *inpatientSelfcheckCalls) CalculateInpatientEarlyWarningScore(
	_ context.Context, req *mra.CalculateInpatientEarlyWarningScoreReq, _ ...callopt.Option,
) (*mra.CalculateInpatientEarlyWarningScoreResp, error) {
	c.earlyScore = req
	return &mra.CalculateInpatientEarlyWarningScoreResp{
		Base: errno.OkBaseResp(), TotalScore: 8, RiskLevel: "HIGH",
		ComponentsJson: `{"heart_rate":3}`, TaskId: "TASK_1",
	}, nil
}

func TestInpatientStandardMigrationAuditAndObservationHTTPRoutes(t *testing.T) {
	calls := &inpatientSelfcheckCalls{}
	gateway := New(config.GatewayConfig{
		JWTSecret: "test-inpatient-secret", AdminToken: "admin-secret",
		MediaDir: t.TempDir(),
	}, Clients{
		Consult: consultations{t: t}, ConsultSlow: consultations{t: t},
		Billing: &bills{}, BillingPay: &bills{}, Record: records{},
		Pharmacy: &drugs{}, PharmacyAdmin: &drugs{}, MedicalRecordAssistant: calls,
	})
	router := gateway.Public(":8080")
	admin := gateway.Admin(":8090")

	if leaked := send(router, "GET",
		"/v1/inpatient/admin/audit?from_ms=100&to_ms=200&action=CHARGE_REVERSE&resource_type=charge&resource_id=CHG_1&limit=10&offset=2",
		"admin-secret", ""); leaked.Code != 404 {
		t.Fatalf("inpatient admin route leaked onto public listener: %d %s", leaked.Code, leaked.Body)
	}
	audit := send(admin, "GET",
		"/v1/inpatient/admin/audit?from_ms=100&to_ms=200&action=CHARGE_REVERSE&resource_type=charge&resource_id=CHG_1&limit=10&offset=2",
		"admin-secret", "")
	if audit.Code != 200 || calls.audit == nil ||
		calls.audit.OperatorId != "TECH_ADMIN" || calls.audit.FromMs != 100 ||
		calls.audit.ToMs != 200 || calls.audit.Action != "CHARGE_REVERSE" ||
		calls.audit.ResourceType != "charge" || calls.audit.ResourceId != "CHG_1" ||
		calls.audit.Limit != 10 || calls.audit.Offset != 2 {
		t.Fatalf("audit response=%s request=%+v", audit.Body.String(), calls.audit)
	}

	impact := send(admin, "GET",
		"/v1/inpatient/admin/ward-standards/STD_1/impact", "admin-secret", "")
	if impact.Code != 200 || calls.impact == nil ||
		calls.impact.StandardId != "STD_1" || calls.impact.OperatorId != "TECH_ADMIN" {
		t.Fatalf("impact response=%s request=%+v", impact.Body.String(), calls.impact)
	}

	migration := send(admin, "POST",
		"/v1/inpatient/admin/encounters/ENC_1/ward-standard-migration",
		"admin-secret",
		`{"standard_id":"STD_2","expected_version":3,"reason":"启用新版标准"}`)
	if migration.Code != 200 || calls.migration == nil ||
		calls.migration.EncounterNo != "ENC_1" || calls.migration.StandardId != "STD_2" ||
		calls.migration.ExpectedVersion != 3 || calls.migration.OperatorId != "TECH_ADMIN" {
		t.Fatalf("migration response=%s request=%+v",
			migration.Body.String(), calls.migration)
	}

	doctorToken, err := gateway.sign(roleDoctor, "DOC_1")
	if err != nil {
		t.Fatal(err)
	}
	early := send(router, "POST",
		"/v1/inpatient/doctor/observations/early-warning-score",
		doctorToken, `{"encounter_no":"ENC_1","at_ms":1234}`)
	if early.Code != 200 || calls.earlyScore == nil ||
		calls.earlyScore.EncounterNo != "ENC_1" || calls.earlyScore.AtMs != 1234 ||
		calls.earlyScore.DoctorId != "DOC_1" {
		t.Fatalf("early warning response=%s request=%+v",
			early.Body.String(), calls.earlyScore)
	}

	staffToken, err := gateway.sign(roleStaff, "NURSE_1")
	if err != nil {
		t.Fatal(err)
	}
	fluid := send(router, "GET",
		"/v1/inpatient/staff/observations/fluid-balance?encounter_no=ENC_1&from_ms=1000&to_ms=2000",
		staffToken, "")
	if fluid.Code != 200 || calls.fluid == nil ||
		calls.fluid.EncounterNo != "ENC_1" || calls.fluid.FromMs != 1000 ||
		calls.fluid.ToMs != 2000 || calls.fluid.DoctorId != "NURSE_1" {
		t.Fatalf("fluid balance response=%s request=%+v", fluid.Body.String(), calls.fluid)
	}
	doctorAsStaff, err := gateway.sign(roleDoctor, "NURSE_DOC_1")
	if err != nil {
		t.Fatal(err)
	}
	adopted := send(router, "GET",
		"/v1/inpatient/staff/observations/fluid-balance?encounter_no=ENC_1&from_ms=1000&to_ms=2000",
		doctorAsStaff, "")
	if adopted.Code != 200 || calls.fluid == nil ||
		calls.fluid.DoctorId != "NURSE_DOC_1" {
		t.Fatalf("doctor JWT was not accepted by staff routes: %s request=%+v",
			adopted.Body.String(), calls.fluid)
	}
}

func TestInpatientPriceHTTPRequiresDistinctApprover(t *testing.T) {
	priceCalls := &inpatientPriceBillingCalls{}
	gateway := New(config.GatewayConfig{
		JWTSecret: "test-price-secret", AdminToken: "admin-secret",
		MediaDir: t.TempDir(),
	}, Clients{
		Consult: consultations{t: t}, ConsultSlow: consultations{t: t},
		Billing: &bills{}, BillingPay: &bills{}, Record: records{},
		Pharmacy: &drugs{}, PharmacyAdmin: &drugs{}, MedicalRecordAssistant: priceCalls,
	})
	router := gateway.Admin(":8090")
	base := `{"item_code":"BED_FEE","category":"BED","billing_mode":"PER_DAY",` +
		`"unit_price_cents":5000,"charge_trigger":"BED_OCCUPANCY","effective_from_ms":1000,` +
		`"admission_day_charge":true,"discharge_day_charge":true,` +
		`"transfer_day_charge":true,"partial_day_mode":"FULL_DAY","auto_bill":true`

	missing := send(router, "POST", "/v1/inpatient/admin/prices", "admin-secret",
		base+`}`)
	if missing.Code == 200 || priceCalls.request != nil {
		t.Fatalf("missing approver response=%s request=%+v",
			missing.Body.String(), priceCalls.request)
	}
	valid := send(router, "POST", "/v1/inpatient/admin/prices", "admin-secret",
		base+`,"approved_by":"PRICE_APPROVER","approval_id":"APPROVAL_PRICE"}`)
	if valid.Code != 200 || priceCalls.request == nil ||
		priceCalls.request.OperatorId != "TECH_ADMIN" ||
		priceCalls.request.ApprovedBy != "PRICE_APPROVER" {
		t.Fatalf("valid price response=%s request=%+v",
			valid.Body.String(), priceCalls.request)
	}
}

func TestInpatientWriteRejectsMalformedBodyRequestID(t *testing.T) {
	priceCalls := &inpatientPriceBillingCalls{}
	gateway := New(config.GatewayConfig{
		JWTSecret: "test-request-secret", AdminToken: "admin-secret",
		MediaDir: t.TempDir(),
	}, Clients{
		Consult: consultations{t: t}, ConsultSlow: consultations{t: t},
		Billing: &bills{}, BillingPay: &bills{}, Record: records{},
		Pharmacy: &drugs{}, PharmacyAdmin: &drugs{}, MedicalRecordAssistant: priceCalls,
	})
	router := gateway.Admin(":8090")
	body := `{"item_code":"BED_FEE","category":"BED","billing_mode":"PER_DAY",` +
		`"unit_price_cents":5000,"charge_trigger":"BED_OCCUPANCY",` +
		`"effective_from_ms":1000,"approved_by":"PRICE_APPROVER",` +
		`"approval_id":"APPROVAL_PRICE","admission_day_charge":true,` +
		`"discharge_day_charge":true,"transfer_day_charge":true,` +
		`"partial_day_mode":"FULL_DAY","auto_bill":true,` +
		`"request_id":"not a valid request id"}`
	response := send(router, "POST", "/v1/inpatient/admin/prices", "admin-secret", body)
	if response.Code == 200 || priceCalls.request != nil {
		t.Fatalf("malformed request_id response=%s request=%+v",
			response.Body.String(), priceCalls.request)
	}

	priceCalls.request = nil
	body = strings.Replace(body, `"request_id":"not a valid request id"`,
		`"request_id":"req_from_body"`, 1)
	response = ut.PerformRequest(router.Engine, "POST",
		"/v1/inpatient/admin/prices",
		&ut.Body{Body: strings.NewReader(body), Len: len(body)},
		ut.Header{Key: "Authorization", Value: "Bearer admin-secret"})
	if response.Code == 200 || priceCalls.request != nil {
		t.Fatalf("missing X-Request-ID response=%s request=%+v",
			response.Body.String(), priceCalls.request)
	}
}
