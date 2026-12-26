package biz

import (
	"context"
	"testing"
	"time"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type cpoeClinicalStore struct {
	ClinicalWorkflowStore
	record      *mra.InpatientRecordDTO
	byRequest   *mra.InpatientRecordDTO
	listed      []*mra.InpatientRecordDTO
	created     []*mra.InpatientRecordDTO
	transitions int
}

func (s *cpoeClinicalStore) GetInpatientRecord(
	context.Context, string,
) (*mra.InpatientRecordDTO, error) {
	item := *s.record
	return &item, nil
}

func (s *cpoeClinicalStore) FindInpatientRecordByRequest(
	context.Context, string,
) (*mra.InpatientRecordDTO, error) {
	if s.byRequest != nil {
		item := *s.byRequest
		return &item, nil
	}
	return nil, errno.ErrNotFound
}

func (s *cpoeClinicalStore) TransitionInpatientRecord(
	_ context.Context, recordID, _, nextStatus, _, dataJSON, _ string,
	_ int64, _ int64, _, _ string,
) (*mra.InpatientRecordDTO, error) {
	s.transitions++
	updated := *s.record
	updated.RecordId = recordID
	updated.Status = nextStatus
	updated.DataJson = dataJSON
	updated.Version++
	s.record = &updated
	item := updated
	return &item, nil
}

func (s *cpoeClinicalStore) CreateInpatientRecord(
	_ context.Context, item *mra.InpatientRecordDTO, status, _, _, _ string,
) (*mra.InpatientRecordDTO, error) {
	created := *item
	created.Status = status
	created.Version = 1
	s.created = append(s.created, &created)
	result := created
	return &result, nil
}

func (s *cpoeClinicalStore) ListInpatientRecords(
	context.Context, string, string, string, string, string, int32, int32,
) ([]*mra.InpatientRecordDTO, error) {
	if s.listed == nil {
		return []*mra.InpatientRecordDTO{}, nil
	}
	return s.listed, nil
}

type cpoeAuthorizationStore struct {
	OrganizationStore
	kind          string
	allowedAction map[string]bool
}

func (s cpoeAuthorizationStore) GetStaffAuthorization(
	_ context.Context, _ string, requestedKind, _, action string, _ int64,
) (bool, []string, *mra.StaffCredentialDTO, error) {
	if requestedKind != "" && requestedKind != s.kind {
		return false, []string{"staff_kind_mismatch"}, &mra.StaffCredentialDTO{
			StaffKind: s.kind,
		}, nil
	}
	allowed := s.allowedAction[action]
	return allowed, []string{"test"}, &mra.StaffCredentialDTO{
		StaffKind: s.kind, Permissions: []string{action},
	}, nil
}

func TestConfirmMedicationReconciliationRejectsNonReconciliationRecordBeforeMutation(
	t *testing.T,
) {
	clinical := &cpoeClinicalStore{
		record: &mra.InpatientRecordDTO{
			RecordId: "CONFIRM_1", ResourceType: "PATIENT_CONFIRMATION",
			EncounterNo: "ENC_1", WardId: "WARD_1", Status: "PUBLISHED", Version: 1,
		},
	}
	service := NewService(Dependencies{
		Clinical: clinical,
		Organization: cpoeAuthorizationStore{
			kind: "PHARMACIST",
			allowedAction: map[string]bool{
				"INPATIENT_RECORD_TRANSITION": true,
			},
		},
	})

	_, err := service.ConfirmInpatientMedicationReconciliation(
		t.Context(), &mra.ConfirmInpatientMedicationReconciliationReq{
			RecordId: "CONFIRM_1", ExpectedVersion: 1, Reason: "确认重整",
			RequestId: "REQ_CONFIRM_1", DoctorId: "DOC_1",
		},
	)
	if errno.CodeOf(err) != errno.ErrInvalidParam.Code {
		t.Fatalf("error=%v, want invalid medication reconciliation", err)
	}
	if clinical.transitions != 0 {
		t.Fatalf("non-reconciliation record was mutated %d times", clinical.transitions)
	}
}

func TestVerbalOrderConfirmationRequiresOrderedDoctor(t *testing.T) {
	clinical := &cpoeClinicalStore{
		record: &mra.InpatientRecordDTO{
			RecordId: "VERBAL_1", ResourceType: "MEDICATION_ORDER",
			EncounterNo: "ENC_1", WardId: "WARD_1",
			Status: "PENDING_CONFIRMATION", Version: 1,
			DataJson: `{"ordered_by_doctor_id":"DOC_ORDERED"}`,
		},
	}
	service := NewService(Dependencies{Clinical: clinical})

	_, err := service.ConfirmInpatientVerbalOrder(
		t.Context(), &mra.ConfirmInpatientVerbalOrderReq{
			RecordId: "VERBAL_1", ExpectedVersion: 1, Reason: "代确认",
			RequestId: "REQ_VERBAL_1", DoctorId: "DOC_OTHER",
		},
	)
	if errno.CodeOf(err) != errno.ErrNotFound.Code {
		t.Fatalf("error=%v, want not found for non-ordering doctor", err)
	}
	if clinical.transitions != 0 {
		t.Fatalf("verbal order was confirmed by another doctor")
	}
}

func TestVerbalOrderStaysPendingUntilOrderingDoctorConfirms(t *testing.T) {
	cases := newFakeCaseStore()
	cases.caseByNo["CASE_1"] = &mra.InpatientCaseDTO{
		CaseNo: "CASE_1", PatientId: "P1",
		Profile: &mra.CaseProfile{PatientId: "P1", Allergies: []string{}},
	}
	clinical := &cpoeClinicalStore{}
	service := NewService(Dependencies{
		Cases: cases,
		Encounters: &patientEncounterStore{encounter: &mra.EncounterDTO{
			EncounterNo: "ENC_1", CaseNo: "CASE_1",
			PatientId: "P1", WardId: "WARD_1",
		}},
		Clinical: clinical,
		Access:   encounterAccessAllowed{},
		DrugCatalog: &fakeDrugCatalog{drugs: []*pharmacy.DrugSpecInfo{{
			DrugId: 7, Name: "头孢克肟片", Stock: 20, Status: 1,
		}}},
	})
	service.now = func() time.Time { return time.UnixMilli(1000) }

	response, err := service.CreateInpatientVerbalOrder(
		t.Context(), &mra.CreateInpatientVerbalOrderReq{
			EncounterNo: "ENC_1", OrderedDoctorId: "DOC_ORDER",
			Urgency: "URGENT", Reason: "抢救期间先执行后补录",
			ConfirmationDueAtMs: 2000,
			DataJson:            `{"drug_name":"头孢克肟片","dose":"0.1 g","route":"PO","frequency":"QD","boxes":1}`,
			RequestId:           "REQ_VERBAL_CREATE", DoctorId: "DOC_RECORD",
		},
	)
	if err != nil {
		t.Fatalf("create verbal order: %v", err)
	}
	if response.Order.Status != "PENDING_CONFIRMATION" ||
		len(clinical.created) != 1 ||
		clinical.created[0].Status != "PENDING_CONFIRMATION" {
		t.Fatalf("verbal order response=%+v created=%+v", response, clinical.created)
	}
}

func TestPharmacistReturnTransitionsOrderAndRecordsIndependentReview(t *testing.T) {
	clinical := &cpoeClinicalStore{
		record: &mra.InpatientRecordDTO{
			RecordId: "ORDER_1", ResourceType: "MEDICATION_ORDER",
			EncounterNo: "ENC_1", PatientId: "P1", WardId: "WARD_1",
			Status: "SUBMITTED", Version: 2,
		},
	}
	service := NewService(Dependencies{
		Clinical: clinical,
		Organization: cpoeAuthorizationStore{
			kind: "PHARMACIST",
			allowedAction: map[string]bool{
				"PHARMACY_REVIEW": true,
			},
		},
	})

	response, err := service.ReviewInpatientMedicationOrder(
		t.Context(), &mra.ReviewInpatientMedicationOrderReq{
			OrderRecordId: "ORDER_1", Decision: "RETURN",
			Opinion: "剂量与诊断不匹配", Reason: "退回医生修改",
			RequestId: "REQ_REVIEW_1", OperatorId: "PHARM_1",
		},
	)
	if err != nil {
		t.Fatalf("review returned medication order: %v", err)
	}
	if response.Order.Status != "RETURNED" ||
		response.Review.ResourceType != "PHARMACIST_REVIEW" ||
		response.Review.Status != "RETURNED" {
		t.Fatalf("review response=%+v", response)
	}
	if len(clinical.created) != 1 ||
		clinical.created[0].SourceId != "ORDER_1" {
		t.Fatalf("independent pharmacist review records=%+v", clinical.created)
	}
}

func TestMedicationReconciliationCreatesVersionedDraft(t *testing.T) {
	clinical := &cpoeClinicalStore{}
	service := NewService(Dependencies{
		Encounters: &patientEncounterStore{encounter: &mra.EncounterDTO{
			EncounterNo: "ENC_1", PatientId: "P1", WardId: "WARD_1",
		}},
		Clinical: clinical,
		Access:   encounterAccessAllowed{},
	})

	response, err := service.CreateInpatientMedicationReconciliation(
		t.Context(), &mra.CreateInpatientMedicationReconciliationReq{
			EncounterNo: "ENC_1",
			ItemsJson: `[{
				"drug_name":"阿司匹林片","source":"OUTPATIENT","decision":"CONTINUE",
				"continue":true
			}]`,
			Reason: "入院用药重整", RequestId: "REQ_RECON_1", DoctorId: "DOC_1",
		},
	)
	if err != nil {
		t.Fatalf("create medication reconciliation: %v", err)
	}
	if response.Reconciliation.Status != "DRAFT" ||
		len(clinical.created) != 1 ||
		clinical.created[0].ResourceType != "MEDICATION_RECONCILIATION" {
		t.Fatalf("reconciliation response=%+v created=%+v", response, clinical.created)
	}
}

func TestMedicationReturnRequiresCompletedPharmacistDispense(t *testing.T) {
	clinical := &cpoeClinicalStore{
		record: &mra.InpatientRecordDTO{
			RecordId: "DISPENSE_1", ResourceType: "MEDICATION_DISPENSE",
			Status: "PENDING", EncounterNo: "ENC_1", WardId: "WARD_1",
		},
	}
	service := NewService(Dependencies{Clinical: clinical})

	_, err := service.ReturnInpatientMedication(
		t.Context(), &mra.ReturnInpatientMedicationReq{
			DispenseRecordId: "DISPENSE_1", Quantity: 1,
			Reason: "退药", DataJson: `{"condition":"sealed"}`,
			RequestId: "REQ_RETURN_1", OperatorId: "PHARM_1",
		},
	)
	if errno.CodeOf(err) != errno.ErrInvalidParam.Code {
		t.Fatalf("error=%v, want invalid completed-dispense precondition", err)
	}
	if len(clinical.created) != 0 {
		t.Fatalf("pending dispense produced return records: %+v", clinical.created)
	}
}

func TestMedicationReturnCannotExceedDispensedQuantity(t *testing.T) {
	clinical := &cpoeClinicalStore{
		record: &mra.InpatientRecordDTO{
			RecordId: "DISPENSE_RETURN_LIMIT", ResourceType: "MEDICATION_DISPENSE",
			Status: "COMPLETED", EncounterNo: "ENC_1", WardId: "WARD_1",
			DataJson: `{"boxes":2}`,
		},
	}
	service := NewService(Dependencies{
		Clinical: clinical,
		Organization: cpoeAuthorizationStore{
			kind: "PHARMACIST",
			allowedAction: map[string]bool{
				"MEDICATION_RETURN_MANAGE": true,
			},
		},
	})

	_, err := service.ReturnInpatientMedication(
		t.Context(), &mra.ReturnInpatientMedicationReq{
			DispenseRecordId: "DISPENSE_RETURN_LIMIT", Quantity: 3,
			Reason: "超量退药", DataJson: `{"condition":"sealed"}`,
			RequestId: "REQ_RETURN_EXCESS", OperatorId: "PHARM_1",
		},
	)
	if errno.CodeOf(err) != errno.ErrInvalidParam.Code {
		t.Fatalf("error=%v, want return quantity rejection", err)
	}
	if len(clinical.created) != 0 {
		t.Fatalf("over-quantity return records=%+v", clinical.created)
	}
}

func TestMedicationReturnCountsPriorRecordedReturns(t *testing.T) {
	clinical := &cpoeClinicalStore{
		record: &mra.InpatientRecordDTO{
			RecordId: "DISPENSE_RETURNED", ResourceType: "MEDICATION_DISPENSE",
			Status: "COMPLETED", EncounterNo: "ENC_1", PatientId: "P1",
			WardId: "WARD_1", DataJson: `{"boxes":2}`,
		},
		listed: []*mra.InpatientRecordDTO{{
			RecordId: "RETURN_1", ResourceType: "MEDICATION_RETURN",
			Status: "RECORDED", SourceType: "MEDICATION_DISPENSE",
			SourceId: "DISPENSE_RETURNED", DataJson: `{"quantity":2}`,
		}},
	}
	service := NewService(Dependencies{
		Clinical: clinical,
		Organization: cpoeAuthorizationStore{
			kind: "PHARMACIST",
			allowedAction: map[string]bool{
				"MEDICATION_RETURN_MANAGE": true,
			},
		},
	})

	_, err := service.ReturnInpatientMedication(
		t.Context(), &mra.ReturnInpatientMedicationReq{
			DispenseRecordId: "DISPENSE_RETURNED", Quantity: 1,
			Reason: "重复退药", DataJson: `{"condition":"sealed"}`,
			RequestId: "REQ_RETURN_REPEAT", OperatorId: "PHARM_1",
		},
	)
	if errno.CodeOf(err) != errno.ErrInvalidParam.Code {
		t.Fatalf("error=%v, want cumulative return rejection", err)
	}
	if len(clinical.created) != 0 {
		t.Fatalf("cumulative over-return records=%+v", clinical.created)
	}
}

type orderSetBatchStoreStub struct {
	InpatientRecordBatchStore
	items []*mra.InpatientRecordDTO
}

func (s *orderSetBatchStoreStub) CreateInpatientRecordBatch(
	_ context.Context,
	items []*mra.InpatientRecordDTO, statuses, _ []string, _ string,
) ([]*mra.InpatientRecordDTO, error) {
	out := make([]*mra.InpatientRecordDTO, 0, len(items))
	for index, item := range items {
		copyItem := *item
		copyItem.Status = statuses[index]
		copyItem.Version = 1
		out = append(out, &copyItem)
	}
	s.items = out
	return out, nil
}

func TestOrderSetReplayRejectsRequestReusedForAnotherEncounter(t *testing.T) {
	existing := &mra.InpatientRecordDTO{
		RecordId: "ORDER_SET_PARENT", ResourceType: "ORDER_SET",
		EncounterNo: "ENC_OTHER", SourceType: "ORDER_SET_TEMPLATE",
		SourceId: "TEMPLATE_1",
	}
	service := NewService(Dependencies{
		Clinical:      &cpoeClinicalStore{byRequest: existing},
		Encounters:    &patientEncounterStore{encounter: &mra.EncounterDTO{EncounterNo: "ENC_1", WardId: "WARD_1"}},
		Access:        encounterAccessAllowed{},
		RecordBatches: &orderSetBatchStoreStub{},
	})

	_, err := service.ApplyInpatientOrderSet(
		t.Context(), &mra.ApplyInpatientOrderSetReq{
			EncounterNo: "ENC_1", TemplateRecordId: "TEMPLATE_1",
			RequestId: "REQ_ORDER_SET_REUSED", DoctorId: "DOC_1",
		},
	)
	if errno.CodeOf(err) != errno.ErrSessionBusy.Code {
		t.Fatalf("error=%v, want order-set replay payload conflict", err)
	}
}

func TestOrderSetTemplateCreateAndApplyExpandAtomically(t *testing.T) {
	template := &mra.InpatientRecordDTO{
		RecordId: "TEMPLATE_ORDER_SET", ResourceType: "ORDER_SET",
		Status: "PUBLISHED", DataJson: `{
			"template_only":true,
			"items":[
				{"resource_type":"ORDER","priority":"URGENT","order_data":{"content":"卧床休息"}},
				{"resource_type":"ORDER","priority":"NORMAL","order_data":{"content":"低盐饮食"}}
			]
		}`,
	}
	clinical := &cpoeClinicalStore{record: template}
	batches := &orderSetBatchStoreStub{}
	service := NewService(Dependencies{
		Clinical: clinical,
		Encounters: &patientEncounterStore{encounter: &mra.EncounterDTO{
			EncounterNo: "ENC_1", PatientId: "P1", WardId: "WARD_1",
		}},
		Access: encounterAccessAllowed{}, RecordBatches: batches,
	})

	createdTemplate, err := service.CreateInpatientOrderSetTemplate(
		t.Context(), &mra.CreateInpatientOrderSetTemplateReq{
			Name: "基础护理套餐", ItemsJson: `[{"resource_type":"ORDER","order_data":{"content":"卧床休息"}}]`,
			RequestId: "REQ_ORDER_SET_TEMPLATE", DoctorId: "DOC_1",
		},
	)
	if err != nil || createdTemplate.Template == nil ||
		createdTemplate.Template.Status != "PUBLISHED" {
		t.Fatalf("order-set template=%+v err=%v", createdTemplate, err)
	}

	applied, err := service.ApplyInpatientOrderSet(
		t.Context(), &mra.ApplyInpatientOrderSetReq{
			EncounterNo: "ENC_1", TemplateRecordId: template.RecordId,
			RequestId: "REQ_ORDER_SET_APPLY", DoctorId: "DOC_1",
		},
	)
	if err != nil || len(applied.Records) != 3 || len(batches.items) != 3 ||
		batches.items[1].SourceType != "ORDER_SET" ||
		batches.items[1].SourceId != applied.Records[0].RecordId {
		t.Fatalf("order-set application=%+v batches=%+v err=%v",
			applied, batches.items, err)
	}
}
