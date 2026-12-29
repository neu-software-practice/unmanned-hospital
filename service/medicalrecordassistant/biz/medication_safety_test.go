package biz

import (
	"context"
	"strings"
	"testing"

	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/base"
	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type medicationClinicalStore struct {
	patientClinicalStore
	active      []*mra.InpatientRecordDTO
	createCalls int
}

func (s *medicationClinicalStore) FindInpatientRecordByRequest(
	context.Context, string,
) (*mra.InpatientRecordDTO, error) {
	return nil, errno.ErrNotFound
}
func (s *medicationClinicalStore) ListInpatientRecords(
	context.Context, string, string, string, string, string, int32, int32,
) ([]*mra.InpatientRecordDTO, error) {
	return s.active, nil
}
func (s *medicationClinicalStore) CreateInpatientRecord(
	_ context.Context, item *mra.InpatientRecordDTO, status, _, _, _ string,
) (*mra.InpatientRecordDTO, error) {
	s.createCalls++
	out := *item
	out.Status = status
	out.Version = 1
	return &out, nil
}

type fakeDrugCatalog struct {
	drugs         []*pharmacy.DrugSpecInfo
	dispenseResp  *pharmacy.DispenseDrugsResp
	dispenseCalls int
	dispenseReq   *pharmacy.DispenseDrugsReq
	cancelCalls   int
	cancelOrderNo string
}

type dispenseAuthStore struct {
	OrganizationStore
	allowed bool
}

func (s *dispenseAuthStore) GetStaffAuthorization(
	context.Context, string, string, string, string, int64,
) (bool, []string, *mra.StaffCredentialDTO, error) {
	return s.allowed, []string{"test"}, &mra.StaffCredentialDTO{}, nil
}

func (c *fakeDrugCatalog) DispenseDrugs(
	_ context.Context, req *pharmacy.DispenseDrugsReq,
) (*pharmacy.DispenseDrugsResp, error) {
	c.dispenseCalls++
	c.dispenseReq = req
	return c.dispenseResp, nil
}

func (c *fakeDrugCatalog) CancelDispense(
	_ context.Context, req *pharmacy.CancelDispenseReq,
) (*pharmacy.CancelDispenseResp, error) {
	c.cancelCalls++
	c.cancelOrderNo = req.OrderNo
	return &pharmacy.CancelDispenseResp{Base: &base.BaseResp{Code: 0}}, nil
}

func (c *fakeDrugCatalog) QueryDrugSpecs(
	_ context.Context, _ *pharmacy.QueryDrugSpecsReq,
) (*pharmacy.QueryDrugSpecsResp, error) {
	return &pharmacy.QueryDrugSpecsResp{
		Base:  &base.BaseResp{Code: 0},
		Drugs: c.drugs,
	}, nil
}

func TestMedicationOrderBlocksAllergyAndDuplicateBeforeWrite(t *testing.T) {
	cases := newFakeCaseStore()
	cases.caseByNo["CASE_1"] = &mra.InpatientCaseDTO{
		CaseNo: "CASE_1", PatientId: "P1",
		Profile: &mra.CaseProfile{
			PatientId: "P1", Allergies: []string{"青霉素"},
		},
	}
	clinical := &medicationClinicalStore{
		active: []*mra.InpatientRecordDTO{
			{ResourceType: "MEDICATION_ORDER", Status: "SUBMITTED",
				DataJson: `{"drug_name":"阿莫西林胶囊"}`},
		},
	}
	encounters := &patientEncounterStore{
		encounter: &mra.EncounterDTO{
			EncounterNo: "ENC_1", CaseNo: "CASE_1", PatientId: "P1", WardId: "WARD_1",
		},
	}
	service := NewService(Dependencies{
		Cases: cases, Encounters: encounters, Clinical: clinical,
		DrugCatalog: &fakeDrugCatalog{drugs: []*pharmacy.DrugSpecInfo{
			{Name: "阿莫西林胶囊", Stock: 10, Status: 1},
		}},
	})
	_, err := service.CreateInpatientRecord(t.Context(), &mra.CreateInpatientRecordReq{
		ResourceType: "MEDICATION_ORDER", BusinessNo: "MO_1", EncounterNo: "ENC_1",
		Priority:  "NORMAL",
		DataJson:  `{"drug_name":"阿莫西林胶囊","dose":"0.5 g","route":"PO","frequency":"TID","boxes":1}`,
		RequestId: "REQ_MO_1", DoctorId: "DOC_1",
	})
	if errno.CodeOf(err) != errno.ErrInvalidParam.Code ||
		!strings.Contains(err.Error(), "allergy:青霉素") ||
		clinical.createCalls != 0 {
		t.Fatalf("error=%v createCalls=%d, want allergy block without write", err, clinical.createCalls)
	}
}

func TestMedicationOrderPersistsSuccessfulSafetyCheck(t *testing.T) {
	cases := newFakeCaseStore()
	cases.caseByNo["CASE_1"] = &mra.InpatientCaseDTO{
		CaseNo: "CASE_1", PatientId: "P1", Profile: &mra.CaseProfile{PatientId: "P1", Allergies: []string{}},
	}
	clinical := &medicationClinicalStore{}
	encounters := &patientEncounterStore{
		encounter: &mra.EncounterDTO{
			EncounterNo: "ENC_1", CaseNo: "CASE_1", PatientId: "P1", WardId: "WARD_1",
		},
	}
	service := NewService(Dependencies{
		Cases: cases, Encounters: encounters, Clinical: clinical,
		DrugCatalog: &fakeDrugCatalog{drugs: []*pharmacy.DrugSpecInfo{
			{Name: "头孢克肟片", Stock: 10, Status: 1},
		}},
	})
	response, err := service.CreateInpatientRecord(t.Context(), &mra.CreateInpatientRecordReq{
		ResourceType: "MEDICATION_ORDER", BusinessNo: "MO_2", EncounterNo: "ENC_1",
		Priority:  "NORMAL",
		DataJson:  `{"drug_name":"头孢克肟片","dose":"0.1 g","route":"PO","frequency":"QD","boxes":1}`,
		RequestId: "REQ_MO_2", DoctorId: "DOC_1",
	})
	if err != nil || response.Record.Status != "SUBMITTED" ||
		!strings.Contains(response.Record.DataJson, `"allergy_checked":true`) ||
		!strings.Contains(response.Record.DataJson, `"catalog_stock":10`) {
		t.Fatalf("response=%+v err=%v", response, err)
	}
}

func TestMedicationDispenseUsesPharmacyAndPersistsLocalFact(t *testing.T) {
	clinical := &medicationClinicalStore{}
	clinical.record = &mra.InpatientRecordDTO{
		RecordId: "ORDER_1", ResourceType: "MEDICATION_ORDER", BusinessNo: "MO_1",
		EncounterNo: "ENC_1", WardId: "WARD_1", Status: "SUBMITTED", Version: 1,
		DataJson: `{"drug_name":"头孢克肟片","boxes":1,"medication_safety":{"catalog_drug_id":7}}`,
	}
	clinical.active = []*mra.InpatientRecordDTO{{
		RecordId: "REVIEW_1", ResourceType: "PHARMACIST_REVIEW",
		Status: "APPROVED", SourceType: "MEDICATION_ORDER", SourceId: "ORDER_1",
		DataJson: `{"decision":"APPROVE","order_version":1}`,
	}}
	catalog := &fakeDrugCatalog{
		dispenseResp: &pharmacy.DispenseDrugsResp{
			Base: &base.BaseResp{Code: 0}, PickupCode: "PICK-TEST",
		},
	}
	encounters := &patientEncounterStore{
		encounter: &mra.EncounterDTO{
			EncounterNo: "ENC_1", PatientId: "P1", WardId: "WARD_1",
		},
	}
	service := NewService(Dependencies{
		Clinical: clinical, Encounters: encounters, DrugCatalog: catalog,
		Organization: &dispenseAuthStore{allowed: true},
	})
	response, err := service.DispenseInpatientMedication(t.Context(),
		&mra.DispenseInpatientMedicationReq{
			OrderRecordId: "ORDER_1", OperatorId: "PHARM_1", RequestId: "REQ_DISPENSE",
		})
	if err != nil || response.Dispense.Status != "COMPLETED" ||
		!strings.Contains(response.Dispense.DataJson, `"pickup_code":"PICK-TEST"`) ||
		catalog.dispenseCalls != 1 ||
		catalog.dispenseReq == nil || catalog.dispenseReq.Source == nil ||
		*catalog.dispenseReq.Source != "INPATIENT" {
		t.Fatalf("response=%+v err=%v calls=%d", response, err, catalog.dispenseCalls)
	}
}

func TestMedicationReturnCancelsPharmacyDispenseBeforeRecordingLocalFact(t *testing.T) {
	clinical := &medicationClinicalStore{}
	clinical.record = &mra.InpatientRecordDTO{
		RecordId: "DISPENSE_1", ResourceType: "MEDICATION_DISPENSE",
		EncounterNo: "ENC_1", PatientId: "P1", WardId: "WARD_1",
		Status: "COMPLETED", Version: 1,
		DataJson: `{"boxes":2,"pharmacy_dispense":{"order_no":"MO_1"}}`,
	}
	catalog := &fakeDrugCatalog{}
	service := NewService(Dependencies{
		Clinical: clinical, DrugCatalog: catalog,
		Organization: &dispenseAuthStore{allowed: true},
	})

	_, err := service.ReturnInpatientMedication(
		t.Context(), &mra.ReturnInpatientMedicationReq{
			DispenseRecordId: "DISPENSE_1", Quantity: 2,
			Reason: "未使用退药", DataJson: `{}`,
			RequestId: "REQ_RETURN_1", OperatorId: "PHARM_1",
		},
	)
	if err != nil {
		t.Fatalf("return medication: %v", err)
	}
	if catalog.cancelCalls != 1 || catalog.cancelOrderNo != "MO_1" {
		t.Fatalf("pharmacy cancel calls=%d order=%q, want one MO_1 cancel",
			catalog.cancelCalls, catalog.cancelOrderNo)
	}
	if clinical.createCalls != 1 {
		t.Fatalf("local return records=%d, want 1", clinical.createCalls)
	}
}

func TestPartialMedicationReturnFailsBeforeCreatingUnsyncedLocalFact(t *testing.T) {
	clinical := &medicationClinicalStore{}
	clinical.record = &mra.InpatientRecordDTO{
		RecordId: "DISPENSE_PARTIAL", ResourceType: "MEDICATION_DISPENSE",
		EncounterNo: "ENC_1", PatientId: "P1", WardId: "WARD_1",
		Status: "COMPLETED", Version: 1,
		DataJson: `{"boxes":2,"pharmacy_dispense":{"order_no":"MO_PARTIAL"}}`,
	}
	catalog := &fakeDrugCatalog{}
	service := NewService(Dependencies{
		Clinical: clinical, DrugCatalog: catalog,
		Organization: &dispenseAuthStore{allowed: true},
	})

	_, err := service.ReturnInpatientMedication(
		t.Context(), &mra.ReturnInpatientMedicationReq{
			DispenseRecordId: "DISPENSE_PARTIAL", Quantity: 1,
			Reason: "部分未使用", DataJson: `{}`,
			RequestId: "REQ_RETURN_PARTIAL", OperatorId: "PHARM_1",
		},
	)
	if errno.CodeOf(err) != errno.ErrInvalidParam.Code {
		t.Fatalf("partial return error=%v, want invalid parameter", err)
	}
	if catalog.cancelCalls != 0 || clinical.createCalls != 0 {
		t.Fatalf("partial return produced unsynced side effects: cancel=%d local=%d",
			catalog.cancelCalls, clinical.createCalls)
	}
}

func TestMedicationDispenseRequiresCurrentVersionPharmacistApproval(t *testing.T) {
	clinical := &medicationClinicalStore{}
	clinical.record = &mra.InpatientRecordDTO{
		RecordId: "ORDER_UNAPPROVED", ResourceType: "MEDICATION_ORDER",
		BusinessNo: "MO_UNAPPROVED", EncounterNo: "ENC_1", WardId: "WARD_1",
		Status: "SUBMITTED", Version: 1,
		DataJson: `{"drug_name":"头孢克肟片","boxes":1,"medication_safety":{"catalog_drug_id":7}}`,
	}
	catalog := &fakeDrugCatalog{
		dispenseResp: &pharmacy.DispenseDrugsResp{
			Base: &base.BaseResp{Code: 0}, PickupCode: "PICK-TEST",
		},
	}
	service := NewService(Dependencies{
		Clinical: clinical,
		Encounters: &patientEncounterStore{encounter: &mra.EncounterDTO{
			EncounterNo: "ENC_1", PatientId: "P1", WardId: "WARD_1",
		}},
		DrugCatalog:  catalog,
		Organization: &dispenseAuthStore{allowed: true},
	})

	_, err := service.DispenseInpatientMedication(
		t.Context(), &mra.DispenseInpatientMedicationReq{
			OrderRecordId: "ORDER_UNAPPROVED", OperatorId: "PHARM_1",
			RequestId: "REQ_DISPENSE_UNAPPROVED",
		},
	)
	if errno.CodeOf(err) != errno.ErrInvalidParam.Code {
		t.Fatalf("error=%v, want pharmacist approval precondition", err)
	}
	if catalog.dispenseCalls != 0 || clinical.createCalls != 0 {
		t.Fatalf("unapproved order reached pharmacy=%d create=%d",
			catalog.dispenseCalls, clinical.createCalls)
	}
}

func TestMedicationDispenseRejectsStalePharmacistApproval(t *testing.T) {
	clinical := &medicationClinicalStore{
		active: []*mra.InpatientRecordDTO{{
			ResourceType: "PHARMACIST_REVIEW", Status: "APPROVED",
			SourceType: "MEDICATION_ORDER", SourceId: "ORDER_CHANGED",
			DataJson: `{"decision":"APPROVE","order_version":1}`,
		}},
	}
	clinical.record = &mra.InpatientRecordDTO{
		RecordId: "ORDER_CHANGED", ResourceType: "MEDICATION_ORDER",
		BusinessNo: "MO_CHANGED", EncounterNo: "ENC_1", WardId: "WARD_1",
		Status: "SUBMITTED", Version: 2,
		DataJson: `{"drug_name":"头孢克肟片","boxes":1,"medication_safety":{"catalog_drug_id":7}}`,
	}
	catalog := &fakeDrugCatalog{dispenseResp: &pharmacy.DispenseDrugsResp{
		Base: &base.BaseResp{Code: 0}, PickupCode: "PICK-TEST",
	}}
	service := NewService(Dependencies{
		Clinical: clinical,
		Encounters: &patientEncounterStore{encounter: &mra.EncounterDTO{
			EncounterNo: "ENC_1", PatientId: "P1", WardId: "WARD_1",
		}},
		DrugCatalog:  catalog,
		Organization: &dispenseAuthStore{allowed: true},
	})

	_, err := service.DispenseInpatientMedication(
		t.Context(), &mra.DispenseInpatientMedicationReq{
			OrderRecordId: "ORDER_CHANGED", OperatorId: "PHARM_1",
			RequestId: "REQ_DISPENSE_STALE",
		},
	)
	if errno.CodeOf(err) != errno.ErrInvalidParam.Code ||
		catalog.dispenseCalls != 0 {
		t.Fatalf("stale approval error=%v pharmacy_calls=%d",
			err, catalog.dispenseCalls)
	}
}

func TestMedicationDispenseAcceptsApprovalAfterStartStatusTransition(t *testing.T) {
	clinical := &medicationClinicalStore{
		active: []*mra.InpatientRecordDTO{{
			ResourceType: "PHARMACIST_REVIEW", Status: "APPROVED",
			SourceType: "MEDICATION_ORDER", SourceId: "ORDER_STARTED",
			DataJson: `{"decision":"APPROVE","order_version":1}`,
		}},
	}
	clinical.record = &mra.InpatientRecordDTO{
		RecordId: "ORDER_STARTED", ResourceType: "MEDICATION_ORDER",
		BusinessNo: "MO_STARTED", EncounterNo: "ENC_1", WardId: "WARD_1",
		Status: "EXECUTING", Version: 2,
		DataJson: `{"drug_name":"头孢克肟片","boxes":1,"medication_safety":{"catalog_drug_id":7}}`,
	}
	catalog := &fakeDrugCatalog{dispenseResp: &pharmacy.DispenseDrugsResp{
		Base: &base.BaseResp{Code: 0}, PickupCode: "PICK-TEST",
	}}
	service := NewService(Dependencies{
		Clinical: clinical,
		Encounters: &patientEncounterStore{encounter: &mra.EncounterDTO{
			EncounterNo: "ENC_1", PatientId: "P1", WardId: "WARD_1",
		}},
		DrugCatalog:  catalog,
		Organization: &dispenseAuthStore{allowed: true},
	})

	response, err := service.DispenseInpatientMedication(
		t.Context(), &mra.DispenseInpatientMedicationReq{
			OrderRecordId: "ORDER_STARTED", OperatorId: "PHARM_1",
			RequestId: "REQ_DISPENSE_STARTED",
		},
	)
	if err != nil || response.Dispense == nil || catalog.dispenseCalls != 1 {
		t.Fatalf("dispense response=%+v calls=%d err=%v",
			response, catalog.dispenseCalls, err)
	}
}

func TestMedicationDispenseRequiresPharmacistCredential(t *testing.T) {
	clinical := &medicationClinicalStore{
		active: []*mra.InpatientRecordDTO{{
			ResourceType: "PHARMACIST_REVIEW", Status: "APPROVED",
			SourceType: "MEDICATION_ORDER", SourceId: "ORDER_AUTH",
			DataJson: `{"decision":"APPROVE","order_version":1}`,
		}},
	}
	clinical.record = &mra.InpatientRecordDTO{
		RecordId: "ORDER_AUTH", ResourceType: "MEDICATION_ORDER",
		BusinessNo: "MO_AUTH", EncounterNo: "ENC_1", WardId: "WARD_1",
		Status: "SUBMITTED", Version: 1,
		DataJson: `{"drug_name":"头孢克肟片","boxes":1,"medication_safety":{"catalog_drug_id":7}}`,
	}
	catalog := &fakeDrugCatalog{dispenseResp: &pharmacy.DispenseDrugsResp{
		Base: &base.BaseResp{Code: 0}, PickupCode: "PICK-TEST",
	}}
	service := NewService(Dependencies{
		Clinical: clinical,
		Encounters: &patientEncounterStore{encounter: &mra.EncounterDTO{
			EncounterNo: "ENC_1", PatientId: "P1", WardId: "WARD_1",
		}},
		DrugCatalog: catalog,
		Organization: cpoeAuthorizationStore{
			kind: "NURSE",
			allowedAction: map[string]bool{
				"MEDICATION_DISPENSE": true,
			},
		},
	})

	_, err := service.DispenseInpatientMedication(
		t.Context(), &mra.DispenseInpatientMedicationReq{
			OrderRecordId: "ORDER_AUTH", OperatorId: "NURSE_1",
			RequestId: "REQ_DISPENSE_AUTH",
		},
	)
	if errno.CodeOf(err) == 0 {
		t.Fatal("nurse credential was accepted for pharmacist dispensing")
	}
	if catalog.dispenseCalls != 0 {
		t.Fatalf("unauthorized dispensing reached pharmacy %d times",
			catalog.dispenseCalls)
	}
}

func TestReturnedMedicationOrderResubmitRevalidatesPatientSafety(t *testing.T) {
	cases := newFakeCaseStore()
	cases.caseByNo["CASE_1"] = &mra.InpatientCaseDTO{
		CaseNo: "CASE_1", PatientId: "P1",
		Profile: &mra.CaseProfile{PatientId: "P1", Allergies: []string{"青霉素"}},
	}
	clinical := &medicationClinicalStore{}
	clinical.record = &mra.InpatientRecordDTO{
		RecordId: "ORDER_RETURNED", ResourceType: "MEDICATION_ORDER",
		BusinessNo: "MO_RETURNED", EncounterNo: "ENC_1", WardId: "WARD_1",
		Status: "RETURNED", Version: 2,
		DataJson: `{"drug_name":"头孢克肟片","dose":"0.1 g","route":"PO","frequency":"QD","boxes":1}`,
	}
	service := NewService(Dependencies{
		Cases: cases,
		Encounters: &patientEncounterStore{encounter: &mra.EncounterDTO{
			EncounterNo: "ENC_1", CaseNo: "CASE_1",
			PatientId: "P1", WardId: "WARD_1",
		}},
		Clinical: clinical,
		Access:   encounterAccessAllowed{},
		DrugCatalog: &fakeDrugCatalog{drugs: []*pharmacy.DrugSpecInfo{{
			DrugId: 8, Name: "阿莫西林胶囊", Stock: 10, Status: 1,
		}}},
	})

	_, err := service.TransitionInpatientRecord(
		t.Context(), &mra.TransitionInpatientRecordReq{
			RecordId: "ORDER_RETURNED", Action: "RESUBMIT",
			ExpectedVersion: 2, Reason: "按药师建议调整",
			DataJson:  `{"drug_name":"阿莫西林胶囊"}`,
			RequestId: "REQ_RESUBMIT_BLOCKED", DoctorId: "DOC_1",
		},
	)
	if errno.CodeOf(err) != errno.ErrInvalidParam.Code ||
		!strings.Contains(err.Error(), "allergy:青霉素") ||
		clinical.transitioned != nil {
		t.Fatalf("error=%v transitioned=%+v", err, clinical.transitioned)
	}
}

func TestSurgeryAndTransfusionRequireBoundIndependentSafetyChecks(t *testing.T) {
	request := &mra.InpatientRecordDTO{
		RecordId: "REQ_1", ResourceType: "CLINICAL_REQUEST", EncounterNo: "ENC_1",
	}
	clinical := &medicationClinicalStore{
		active: []*mra.InpatientRecordDTO{
			{
				ResourceType: "SURGERY_SAFETY_CHECK", Status: "COMPLETED",
				SourceType: "CLINICAL_REQUEST", SourceId: "REQ_1",
				DataJson: `{"primary_actor_id":"DOC_A","secondary_actor_id":"DOC_B"}`,
			},
			{
				ResourceType: "BLOOD_PRODUCT_CHECK", Status: "COMPLETED",
				SourceType: "CLINICAL_REQUEST", SourceId: "REQ_1",
				DataJson: `{"primary_actor_id":"N_A","secondary_actor_id":"N_B","blood_bag_no":"BAG-1"}`,
			},
		},
	}
	service := NewService(Dependencies{Clinical: clinical})
	if !completedSafetyCheck(service, t.Context(), request, "SURGERY_SAFETY_CHECK", nil) {
		t.Fatal("completed independent surgery checklist was not accepted")
	}
	if !completedSafetyCheck(service, t.Context(), request, "BLOOD_PRODUCT_CHECK",
		map[string]any{"blood_bag_no": "BAG-1"}) {
		t.Fatal("matching blood bag check was not accepted")
	}
	if completedSafetyCheck(service, t.Context(), request, "BLOOD_PRODUCT_CHECK",
		map[string]any{"blood_bag_no": "BAG-OTHER"}) {
		t.Fatal("mismatched blood bag check was accepted")
	}
	clinical.active = nil
	if completedSafetyCheck(service, t.Context(), request, "SURGERY_SAFETY_CHECK",
		map[string]any{"safety_checklist_complete": true}) {
		t.Fatal("client-asserted checklist bypassed independent safety check")
	}
}
