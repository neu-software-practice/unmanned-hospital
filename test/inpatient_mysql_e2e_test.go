//go:build integration

package test

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"sync"
	"testing"
	"time"

	hertzserver "github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/network/standard"
	"github.com/cloudwego/kitex/client"
	kitexserver "github.com/cloudwego/kitex/server"
	"github.com/golang-jwt/jwt/v5"
	"github.com/jmoiron/sqlx"
	"github.com/neu-software-practice/unmanned-hospital/internal/bootstrap"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing/billingservice"
	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant/medicalrecordassistantservice"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
	"github.com/neu-software-practice/unmanned-hospital/pkg/contract"
	"github.com/neu-software-practice/unmanned-hospital/pkg/dbx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/idgen"
	billinghandler "github.com/neu-software-practice/unmanned-hospital/service/billing/handler"
	"github.com/neu-software-practice/unmanned-hospital/service/billing/payment"
	"github.com/neu-software-practice/unmanned-hospital/service/gateway"
	casebiz "github.com/neu-software-practice/unmanned-hospital/service/medicalrecordassistant/biz"
	casedal "github.com/neu-software-practice/unmanned-hospital/service/medicalrecordassistant/dal"
	casehandler "github.com/neu-software-practice/unmanned-hospital/service/medicalrecordassistant/handler"
	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordassistant/inpatientbilling"
)

type inpatientE2EPharmacy struct{}

func (inpatientE2EPharmacy) Dispense(context.Context, *pharmacy.DispenseDrugsReq) (string, error) {
	return "", nil
}
func (inpatientE2EPharmacy) Cancel(context.Context, string) error         { return nil }
func (inpatientE2EPharmacy) Pickup(context.Context, string, string) error { return nil }

type inpatientE2EEvents struct{}

func (inpatientE2EEvents) PublishConsultEvent(context.Context, contract.ConsultEventEnvelope) error {
	return nil
}

func TestInpatientGatewayBillingMySQL(t *testing.T) {
	caseDSN := os.Getenv("MEDICALRECORDASSISTANT_TEST_DSN")
	billingDSN := os.Getenv("BILLING_TEST_DSN")
	if caseDSN == "" || billingDSN == "" {
		t.Skip("requires MEDICALRECORDASSISTANT_TEST_DSN and BILLING_TEST_DSN")
	}
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	caseSQL, err := dbx.OpenSQL(ctx, caseDSN, dbx.PoolConfig{MaxOpen: 8})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = caseSQL.Close() })
	billingSQL, err := dbx.OpenSQL(ctx, billingDSN, dbx.PoolConfig{MaxOpen: 8})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = billingSQL.Close() })
	caseStore := casedal.New(sqlx.NewDb(caseSQL, "mysql"))

	suffix := idgen.NewEventID()
	patientID := "P_INP_E2E_" + suffix
	staffID := "CASHIER_" + suffix
	priceStaffOne := "PRICE_STAFF_1_" + suffix
	priceStaffTwo := "PRICE_STAFF_2_" + suffix
	caseNo := "CASE_INP_E2E_" + suffix
	wardID := "WARD_INP_E2E_" + suffix
	bedID := "BED_INP_E2E_" + suffix
	encounterNo := "ENC_INP_E2E_" + suffix
	now := time.Now().UnixMilli()
	approvalIDs := []string{}
	t.Cleanup(func() {
		cleanup := context.Background()
		_, _ = billingSQL.ExecContext(cleanup, `DELETE FROM pay_orders WHERE patient_id=?`, patientID)
		_, _ = billingSQL.ExecContext(cleanup, `DELETE FROM account_ledgers WHERE patient_id=?`, patientID)
		_, _ = billingSQL.ExecContext(cleanup, `DELETE FROM patient_accounts WHERE patient_id=?`, patientID)
		_, _ = caseSQL.ExecContext(cleanup, `DELETE FROM inpatient_settlements WHERE patient_id=?`, patientID)
		_, _ = caseSQL.ExecContext(cleanup, `DELETE FROM inpatient_charge_adjustments WHERE patient_id=?`, patientID)
		_, _ = caseSQL.ExecContext(cleanup, `DELETE FROM inpatient_charges WHERE patient_id=?`, patientID)
		_, _ = caseSQL.ExecContext(cleanup, `DELETE FROM inpatient_price_rules WHERE request_id LIKE ?`, "%"+suffix+"%")
		_, _ = caseSQL.ExecContext(cleanup, `DELETE FROM inpatient_records WHERE encounter_no=?`, encounterNo)
		_, _ = caseSQL.ExecContext(cleanup, `DELETE FROM encounter_events WHERE encounter_no=?`, encounterNo)
		_, _ = caseSQL.ExecContext(cleanup, `DELETE FROM bed_occupancy_history WHERE encounter_no=?`, encounterNo)
		_, _ = caseSQL.ExecContext(cleanup, `DELETE FROM inpatient_encounters WHERE encounter_no=?`, encounterNo)
		_, _ = caseSQL.ExecContext(cleanup, `DELETE FROM bed_reservations WHERE pre_admission_no=?`, "PRE_"+suffix)
		_, _ = caseSQL.ExecContext(cleanup, `DELETE FROM nurse_stations WHERE ward_id=?`, wardID)
		_, _ = caseSQL.ExecContext(cleanup, `DELETE FROM ward_standards WHERE ward_id=?`, wardID)
		_, _ = caseSQL.ExecContext(cleanup, `DELETE FROM beds WHERE bed_id=?`, bedID)
		_, _ = caseSQL.ExecContext(cleanup, `DELETE FROM wards WHERE ward_id=?`, wardID)
		_, _ = caseSQL.ExecContext(cleanup, `DELETE FROM inpatient_staff_ward_assignments WHERE source_kind='DOCTOR_WARD' AND ward_id=?`, wardID)
		_, _ = caseSQL.ExecContext(cleanup, `DELETE FROM inpatient_cases WHERE case_no=?`, caseNo)
		_, _ = caseSQL.ExecContext(cleanup, `DELETE FROM inpatient_staff_ward_assignments WHERE source_kind='TEMPORARY_COVERAGE'
			AND staff_id IN (?,?,?)`, staffID, priceStaffOne, priceStaffTwo)
		_, _ = caseSQL.ExecContext(cleanup, `DELETE FROM inpatient_staff
			WHERE staff_id IN (?,?,?)`, staffID, priceStaffOne, priceStaffTwo)
		_, _ = caseSQL.ExecContext(cleanup, `DELETE FROM dual_control_approvals
			WHERE resource_id LIKE ?`, "%"+suffix+"%")
		for _, approvalID := range approvalIDs {
			_, _ = caseSQL.ExecContext(cleanup,
				`DELETE FROM dual_control_approvals WHERE approval_id=?`, approvalID)
		}
		_, _ = caseSQL.ExecContext(cleanup, `DELETE FROM audit_events
			WHERE request_id LIKE ? OR resource_id LIKE ?`, "%"+suffix+"%", "%"+suffix+"%")
	})

	if _, err = caseStore.CreateCase(ctx, &mra.InpatientCaseDTO{
		CaseNo: caseNo, PatientId: patientID,
		Profile: &mra.CaseProfile{
			PatientId: patientID, DisplayName: "住院闭环患者", Gender: "MALE", Age: 52,
		},
		FieldStates: map[string]string{
			"display_name": "AVAILABLE", "gender": "AVAILABLE", "age": "AVAILABLE",
		},
		Version: 1, CreatedAtMs: now, UpdatedAtMs: now,
	}, "DOC_INP_E2E", "创建住院收费闭环病案", "E2E_CASE_"+suffix); err != nil {
		t.Fatal(err)
	}
	if _, err = caseStore.CreateWard(ctx, &mra.WardDTO{
		WardId: wardID, Name: "收费闭环病区", Department: "内科",
		Enabled: true, CreatedAtMs: now,
	}, "TECH_ADMIN", "E2E_WARD_"+suffix); err != nil {
		t.Fatal(err)
	}
	wardStandard, err := caseStore.CreateWardStandard(ctx, &mra.WardStandardDTO{
		StandardId: "STD_" + suffix, WardId: wardID, WardType: "GENERAL",
		SupportedCareLevels: []string{"LEVEL_2"}, ConfigJson: "{}",
		EffectiveFromMs: now, Reason: "收费闭环标准",
	}, "TECH_ADMIN", "E2E_STANDARD_"+suffix)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = caseStore.PublishWardStandard(
		ctx, wardStandard.StandardId, wardStandard.Version,
		"发布收费闭环标准", "TECH_ADMIN", "E2E_STANDARD_PUBLISH_"+suffix,
	); err != nil {
		t.Fatal(err)
	}
	if _, err = caseStore.CreateBed(ctx, &mra.BedDTO{
		BedId: bedID, WardId: wardID, RoomNo: "1", BedNo: "1",
		Status: "AVAILABLE", AllowedGender: "ANY", Version: 1, UpdatedAtMs: now,
	}, "TECH_ADMIN", "E2E_BED_"+suffix); err != nil {
		t.Fatal(err)
	}
	station, err := caseStore.CreateNurseStation(ctx, &mra.NurseStationDTO{
		NurseStationId: "NS_" + suffix, WardId: wardID, Name: "收费闭环护士站",
		Enabled: true, CreatedAtMs: now, UpdatedAtMs: now,
	}, "TECH_ADMIN", "E2E_NURSE_STATION_"+suffix)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = caseStore.AssignBedNurseStation(
		ctx, bedID, station.NurseStationId, 1,
		"绑定床位", "TECH_ADMIN", "E2E_BED_STATION_"+suffix,
	); err != nil {
		t.Fatal(err)
	}
	if _, err = caseStore.UpsertStaffCredential(ctx, &mra.StaffCredentialDTO{
		CredentialId: "CRED_" + suffix, StaffId: staffID, StaffKind: "CASHIER",
		JobRole: "CASHIER", Status: "ACTIVE", Permissions: []string{"BILLING_MANAGE"},
		ValidFromMs: now - 1000, ValidUntilMs: now + 3_600_000, Reason: "收费闭环授权",
	}, "TECH_ADMIN", "E2E_CRED_"+suffix); err != nil {
		t.Fatal(err)
	}
	if _, err = caseStore.CreateCoverageAssignment(ctx, &mra.CoverageAssignmentDTO{
		CoverageId: "COVER_" + suffix, StaffId: staffID, StaffKind: "OTHER",
		WardId: wardID, CoverageRole: "BILLING", Scopes: []string{"BILLING_MANAGE"},
		ValidFromMs: now - 1000, ValidUntilMs: now + 3_600_000,
		Reason: "收费闭环当班覆盖",
	}, "TECH_ADMIN", "E2E_COVER_"+suffix); err != nil {
		t.Fatal(err)
	}
	for _, priceStaffID := range []string{priceStaffOne, priceStaffTwo} {
		if _, err = caseStore.UpsertStaffCredential(ctx, &mra.StaffCredentialDTO{
			CredentialId: "PRICE_CRED_" + priceStaffID, StaffId: priceStaffID,
			StaffKind: "CASHIER", JobRole: "CASHIER", Status: "ACTIVE",
			Permissions: []string{"PRICE_MANAGE"},
			ValidFromMs: now - 1000, ValidUntilMs: now + 3_600_000,
			Reason: "价格双人审批",
		}, "TECH_ADMIN", "E2E_PRICE_CRED_"+priceStaffID); err != nil {
			t.Fatal(err)
		}
		if _, err = caseStore.CreateCoverageAssignment(ctx, &mra.CoverageAssignmentDTO{
			CoverageId: "PRICE_COVER_" + priceStaffID, StaffId: priceStaffID,
			StaffKind: "OTHER", WardId: wardID, CoverageRole: "PRICE",
			Scopes: []string{"PRICE_MANAGE"}, ValidFromMs: now - 1000,
			ValidUntilMs: now + 3_600_000, Reason: "价格审批病区范围",
		}, "TECH_ADMIN", "E2E_PRICE_COVER_"+priceStaffID); err != nil {
			t.Fatal(err)
		}
	}
	preAdmission, err := caseStore.CreatePreAdmission(ctx, &mra.PreAdmissionDTO{
		PreAdmissionNo: "PRE_" + suffix, CaseNo: caseNo, Source: "DIRECT",
		Department: "内科", PreferredWardId: wardID, PreferredBedId: bedID,
		AdmissionReason: "收费闭环", PreliminaryDiagnosis: "待查",
		ExpectedAdmittedAtMs: now, Priority: "NORMAL", Attention: "演示",
		Version: 1, CreatedAtMs: now, UpdatedAtMs: now,
	}, bedID, now+3_600_000, "DOC_INP_E2E", "预入院", "E2E_PRE_"+suffix)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = caseStore.AdmitPreAdmission(ctx, &mra.EncounterDTO{
		EncounterNo: encounterNo, CaseNo: caseNo, WardId: wardID, BedId: bedID,
		AttendingDoctorId: "DOC_INP_E2E", NursingLevel: "LEVEL_2", ConditionLevel: "STABLE",
		ChiefComplaint: "收费闭环", AdmissionDiagnosis: "待查", Status: "IN_HOSPITAL",
		AdmittedAtMs: now - 24*int64(time.Hour/time.Millisecond), RecordedAtMs: now,
		Version: 1, UpdatedAtMs: now,
	}, preAdmission.PreAdmissionNo, preAdmission.Version,
		"入院", "DOC_INP_E2E", "E2E_ADMIT_"+suffix); err != nil {
		t.Fatal(err)
	}
	if _, err = billingSQL.ExecContext(ctx, `INSERT INTO patient_accounts
 (patient_id,balance_cents,auto_deduct,updated_at_ms) VALUES(?,0,0,?)`,
		patientID, now); err != nil {
		t.Fatal(err)
	}

	pay := newE2EMockPay(t)
	t.Cleanup(pay.srv.Close)
	billingH := billinghandler.New(
		billingSQL,
		payment.Client{BaseURL: pay.srv.URL, HTTPClient: pay.srv.Client()},
		inpatientE2EPharmacy{},
		inpatientE2EEvents{},
	)
	var rpcWG sync.WaitGroup
	startRPC := func(name string, makeServer func(net.Listener) kitexserver.Server) string {
		ln, listenErr := net.Listen("tcp", "127.0.0.1:0")
		if listenErr != nil {
			t.Fatal(listenErr)
		}
		address := ln.Addr().String()
		rpcWG.Add(1)
		go func() {
			defer rpcWG.Done()
			if runErr := bootstrap.RunRPCServer(ctx,
				makeServer(ln)); runErr != nil && ctx.Err() == nil {
				t.Errorf("%s RPC: %v", name, runErr)
			}
		}()
		return address
	}
	billingAddr := startRPC("billing", func(ln net.Listener) kitexserver.Server {
		return billingservice.NewServer(billingH,
			bootstrap.RPCServerOptionsWithService("billing", ln)...)
	})
	billingClient := billingservice.MustNewClient("billing",
		bootstrap.RPCClientOptions(billingAddr,
			client.WithRPCTimeout(3*time.Second))...)
	service := casebiz.NewService(casebiz.Dependencies{
		Cases: caseStore, Facilities: caseStore, Encounters: caseStore,
		Inpatient: caseStore, Organization: caseStore, Clinical: caseStore,
		ObservationBatches: caseStore, ScaleRules: caseStore, MDTs: caseStore,
		TransfusionProcess: caseStore, DemoAdapter: caseStore, Results: caseStore,
		PatientMerges: caseStore, ComplianceQueries: caseStore,
		RecordBatches: caseStore, OrderTaskPlanner: caseStore,
		InpatientBilling: inpatientbilling.New(
			caseSQL, casehandler.NewBillingLedgerClient(billingClient),
		),
		DualControl: caseStore,
	})
	caseH := casehandler.New(service)
	caseAddr := startRPC("medicalrecordassistant", func(ln net.Listener) kitexserver.Server {
		return medicalrecordassistantservice.NewServer(caseH,
			bootstrap.RPCServerOptionsWithService("medicalrecordassistant", ln)...)
	})

	secret := "inpatient-e2e-jwt-secret"
	adminToken := "inpatient-e2e-admin"
	gwCfg := config.GatewayConfig{
		HTTPAddr: "127.0.0.1:0", AdminAddr: "127.0.0.1:0",
		JWTSecret: secret, AdminToken: adminToken,
		MedicalRecordAssistantAddr: caseAddr, BillingAddr: billingAddr,
		ConsultAddr: "127.0.0.1:1", PharmacyAddr: "127.0.0.1:1",
		RecordAddr: "127.0.0.1:1", TriageHTTPURL: "http://127.0.0.1:1",
		TriageInternalToken: "inpatient-e2e-triage-token",
		RateLimitRate:       1000, RateLimitBurst: 1000, ConsultMaxInFlight: 16,
	}
	gw := gateway.New(gwCfg, gateway.NewClients(gwCfg))
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	publicAddr := ln.Addr().String()
	publicServer := gw.Public(publicAddr,
		hertzserver.WithListener(ln),
		hertzserver.WithTransport(standard.NewTransporter),
		hertzserver.WithExitWaitTime(200*time.Millisecond))
	adminLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	adminAddr := adminLn.Addr().String()
	adminServer := gw.Admin(adminAddr,
		hertzserver.WithListener(adminLn),
		hertzserver.WithTransport(standard.NewTransporter),
		hertzserver.WithExitWaitTime(200*time.Millisecond))
	go func() { _ = publicServer.Run() }()
	go func() { _ = adminServer.Run() }()
	t.Cleanup(func() {
		shutdown, stop := context.WithTimeout(context.Background(), 3*time.Second)
		defer stop()
		_ = adminServer.Shutdown(shutdown)
		_ = publicServer.Shutdown(shutdown)
		cancel()
		rpcWG.Wait()
	})

	staffToken := inpatientE2EJWT(t, secret, "STAFF", staffID)
	priceStaffOneToken := inpatientE2EJWT(t, secret, "STAFF", priceStaffOne)
	priceStaffTwoToken := inpatientE2EJWT(t, secret, "STAFF", priceStaffTwo)
	patientToken := inpatientE2EJWT(t, secret, "PATIENT", patientID)
	hc := &http.Client{Timeout: 5 * time.Second}
	base := "http://" + publicAddr
	adminBase := "http://" + adminAddr
	itemCode := "BED_FEE_" + suffix
	effectiveFrom := now - 25*int64(time.Hour/time.Millisecond)
	pricePayload := map[string]any{
		"item_code": itemCode, "category": "BED", "billing_mode": "PER_DAY",
		"unit_price_cents": 5500, "charge_trigger": "BED_OCCUPANCY",
		"department": "", "ward_id": wardID, "bed_class": "",
		"nursing_level": "", "doctor_title": "", "effective_from_ms": effectiveFrom,
		"effective_until_ms": 0, "included_item_codes": []string{},
		"admission_day_charge": true, "discharge_day_charge": true,
		"transfer_day_charge": true, "partial_day_mode": "FULL_DAY",
		"auto_bill": true, "approved_by": priceStaffTwo,
	}
	pricePayloadRaw, err := json.Marshal(pricePayload)
	if err != nil {
		t.Fatal(err)
	}
	approvalRaw := e2eJSONCall(t, hc, http.MethodPost,
		base+"/v1/inpatient/staff/approval-requests", priceStaffOneToken, map[string]any{
			"action": "INPATIENT_PRICE_PUBLISH", "resource_type": "inpatient_price_rule",
			"resource_id": itemCode, "payload_json": string(pricePayloadRaw),
			"reason": "新病区价格发布", "ward_id": wardID,
		})
	var approvalHTTP struct {
		Approval struct {
			ApprovalID string `json:"approval_id"`
			Version    int64  `json:"version"`
		} `json:"approval"`
	}
	if err = json.Unmarshal(approvalRaw, &approvalHTTP); err != nil ||
		approvalHTTP.Approval.ApprovalID == "" || approvalHTTP.Approval.Version != 1 {
		t.Fatalf("price approval data=%s err=%v", approvalRaw, err)
	}
	approvalIDs = append(approvalIDs, approvalHTTP.Approval.ApprovalID)
	e2eJSONCall(t, hc, http.MethodPost,
		base+"/v1/inpatient/staff/approval-requests/"+
			approvalHTTP.Approval.ApprovalID+"/decide",
		priceStaffTwoToken, map[string]any{
			"expected_version": approvalHTTP.Approval.Version,
			"decision":         "APPROVE", "reason": "复核价格与适用范围一致",
		})
	pricePayload["approval_id"] = approvalHTTP.Approval.ApprovalID
	e2eJSONCall(t, hc, http.MethodPost, adminBase+"/v1/inpatient/admin/prices", adminToken, map[string]any{
		"item_code": itemCode, "category": "BED", "billing_mode": "PER_DAY",
		"unit_price_cents": 5500, "charge_trigger": "BED_OCCUPANCY",
		"ward_id": wardID, "effective_from_ms": effectiveFrom,
		"approved_by": priceStaffTwo, "approval_id": approvalHTTP.Approval.ApprovalID,
		"included_item_codes": []string{}, "admission_day_charge": true,
		"discharge_day_charge": true, "transfer_day_charge": true,
		"partial_day_mode": "FULL_DAY", "auto_bill": true,
	})
	e2eJSONCall(t, hc, http.MethodPost, base+"/v1/inpatient/staff/prices/resolve", staffToken, map[string]any{
		"encounter_no": encounterNo, "item_code": itemCode,
		"charge_trigger": "BED_OCCUPANCY", "quantity": 2,
	})
	chargeRaw := e2eJSONCall(t, hc, http.MethodPost, base+"/v1/inpatient/staff/charges", staffToken, map[string]any{
		"encounter_no": encounterNo, "source_type": "BED_OCCUPANCY",
		"source_id": "BED_ASSIGN_" + suffix, "item_code": itemCode,
		"charge_trigger": "BED_OCCUPANCY", "quantity": 2,
	})
	var chargeHTTP struct {
		Charge struct {
			ChargeID string `json:"charge_id"`
		} `json:"charge"`
	}
	if err = json.Unmarshal(chargeRaw, &chargeHTTP); err != nil ||
		chargeHTTP.Charge.ChargeID == "" {
		t.Fatalf("manual charge data=%s err=%v", chargeRaw, err)
	}
	adjustmentPayload := map[string]any{
		"patient_id": patientID, "encounter_no": encounterNo,
		"charge_id":       chargeHTTP.Charge.ChargeID,
		"adjustment_type": "FINAL_AMOUNT", "adjustment_value": 10000,
		"reason": "院领导审批减免", "evidence_json": `{"approval_case":"CASE-1"}`,
	}
	adjustmentPayloadRaw, err := json.Marshal(adjustmentPayload)
	if err != nil {
		t.Fatal(err)
	}
	adjustmentApprovalRaw := e2eJSONCall(t, hc, http.MethodPost,
		base+"/v1/inpatient/staff/approval-requests", priceStaffOneToken, map[string]any{
			"action": "INPATIENT_PRICE_ADJUSTMENT", "resource_type": "inpatient_charge",
			"resource_id":  chargeHTTP.Charge.ChargeID,
			"payload_json": string(adjustmentPayloadRaw), "reason": "费用减免申请",
			"ward_id": wardID,
		})
	var adjustmentApprovalHTTP struct {
		Approval struct {
			ApprovalID string `json:"approval_id"`
			Version    int64  `json:"version"`
		} `json:"approval"`
	}
	if err = json.Unmarshal(adjustmentApprovalRaw, &adjustmentApprovalHTTP); err != nil ||
		adjustmentApprovalHTTP.Approval.ApprovalID == "" {
		t.Fatalf("adjustment approval=%s err=%v", adjustmentApprovalRaw, err)
	}
	approvalIDs = append(approvalIDs, adjustmentApprovalHTTP.Approval.ApprovalID)
	e2eJSONCall(t, hc, http.MethodPost,
		base+"/v1/inpatient/staff/approval-requests/"+
			adjustmentApprovalHTTP.Approval.ApprovalID+"/decide",
		priceStaffTwoToken, map[string]any{
			"expected_version": adjustmentApprovalHTTP.Approval.Version,
			"decision":         "APPROVE", "reason": "复核费用与审批依据",
		})
	e2eJSONCall(t, hc, http.MethodPost,
		base+"/v1/inpatient/staff/charges/"+chargeHTTP.Charge.ChargeID+"/adjustments",
		staffToken, map[string]any{
			"encounter_no": encounterNo, "adjustment_type": "FINAL_AMOUNT",
			"adjustment_value": 10000, "reason": "院领导审批减免",
			"evidence_json": `{"approval_case":"CASE-1"}`,
			"approval_id":   adjustmentApprovalHTTP.Approval.ApprovalID,
		})
	settlementRaw := e2eJSONCall(t, hc, http.MethodPost,
		base+"/v1/inpatient/staff/encounters/"+encounterNo+"/settlements",
		staffToken, map[string]any{})
	var settlementHTTP struct {
		Detail struct {
			BillingOrderNo string `json:"billing_order_no"`
		} `json:"detail"`
	}
	if err = json.Unmarshal(settlementRaw, &settlementHTTP); err != nil {
		t.Fatal(err)
	}
	if settlementHTTP.Detail.BillingOrderNo == "" {
		t.Fatalf("settlement detail=%+v", settlementHTTP.Detail)
	}
	var settlementTotal int64
	if err = caseSQL.QueryRowContext(ctx, `SELECT total_charge_cents
 FROM inpatient_settlements WHERE billing_order_no=?`,
		settlementHTTP.Detail.BillingOrderNo).Scan(&settlementTotal); err != nil || settlementTotal != 10_000 {
		t.Fatalf("adjusted settlement total=%d err=%v", settlementTotal, err)
	}
	e2eJSONCall(t, hc, http.MethodPost,
		base+"/v1/billing/orders/"+settlementHTTP.Detail.BillingOrderNo+"/pay",
		patientToken, map[string]any{"channel": "mockpay", "use_balance": false})
	if _, ok := pay.ChargeAmount(settlementHTTP.Detail.BillingOrderNo); !ok {
		t.Fatal("mockpay did not receive the inpatient settlement charge")
	}
	summaryRaw := e2eJSONCall(t, hc, http.MethodGet,
		base+"/v1/patient/inpatient/billing?encounter_no="+encounterNo,
		patientToken, nil)
	var summary struct {
		Settlements []struct {
			Status      string `json:"status"`
			NetDueCents int64  `json:"net_due_cents"`
		} `json:"settlements"`
		Orders []struct {
			Status    string `json:"status"`
			OrderType string `json:"order_type"`
		} `json:"orders"`
	}
	if err = json.Unmarshal(summaryRaw, &summary); err != nil {
		t.Fatal(err)
	}
	if len(summary.Settlements) != 1 || summary.Settlements[0].Status != "SETTLED" ||
		summary.Settlements[0].NetDueCents != 0 || len(summary.Orders) != 1 ||
		summary.Orders[0].Status != "PAID" || summary.Orders[0].OrderType != "INPATIENT" {
		t.Fatalf("unexpected patient billing summary: %s", string(summaryRaw))
	}
}

type inpatientE2EClaims struct {
	Role string `json:"role"`
	jwt.RegisteredClaims
}

func inpatientE2EJWT(t *testing.T, secret, role, subject string) string {
	t.Helper()
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, inpatientE2EClaims{
		Role: role,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   subject,
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(10 * time.Minute)),
		},
	}).SignedString([]byte(secret))
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func e2eJSONCall(
	t *testing.T, hc *http.Client, method, url, token string, body any,
) json.RawMessage {
	t.Helper()
	var payload []byte
	if body != nil {
		var err error
		payload, err = json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
	}
	req, err := http.NewRequest(method, url, bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-Request-ID", idgen.NewEventID())
	resp, err := hc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var envelope e2eAPIResp
	if err := json.NewDecoder(resp.Body).Decode(&envelope); err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK || envelope.Code != 0 {
		t.Fatalf("%s %s: status=%d code=%d msg=%s data=%s",
			method, url, resp.StatusCode, envelope.Code, envelope.Msg,
			string(envelope.Data))
	}
	return envelope.Data
}
