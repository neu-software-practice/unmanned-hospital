package biz

import (
	"context"
	"encoding/json"
	"math"
	"slices"
	"strings"
	"time"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

func (s *Service) CreateInpatientVerbalOrder(
	ctx context.Context, req *mra.CreateInpatientVerbalOrderReq,
) (*mra.CreateInpatientVerbalOrderResp, error) {
	if req == nil || !validText(req.EncounterNo, 64) ||
		!validText(req.OrderedDoctorId, 64) || !validText(req.Reason, 500) ||
		req.ConfirmationDueAtMs <= s.now().UnixMilli() ||
		!json.Valid([]byte(req.DataJson)) || !validText(req.RequestId, 128) ||
		!validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid verbal order")
	}
	priority, err := requestPriority(req.Urgency)
	if err != nil {
		return nil, err
	}
	encounter, err := s.encounters.GetEncounter(ctx, req.EncounterNo)
	if err != nil {
		return nil, err
	}
	recordReq := &mra.CreateInpatientRecordReq{
		ResourceType: "MEDICATION_ORDER", BusinessNo: "VERBAL_" + s.id(""),
		EncounterNo: req.EncounterNo, Priority: priority, DataJson: req.DataJson,
		RequestId: req.RequestId, DoctorId: req.DoctorId,
	}
	if err := s.authorizeClinicalActor(ctx, req.DoctorId, "MEDICATION_ORDER",
		req.EncounterNo, encounter.WardId, "INPATIENT_RECORD_CREATE"); err != nil {
		return nil, err
	}
	validated, err := s.validateMedicationOrder(ctx, recordReq, encounter)
	if err != nil {
		return nil, err
	}
	data := map[string]any{}
	_ = json.Unmarshal([]byte(validated), &data)
	data["verbal_order"] = true
	data["ordered_by_doctor_id"] = req.OrderedDoctorId
	data["recorded_by_actor_id"] = req.DoctorId
	data["verbal_order_reason"] = strings.TrimSpace(req.Reason)
	data["confirmation_due_at_ms"] = req.ConfirmationDueAtMs
	data["confirmed_by_doctor_id"] = ""
	raw, _ := json.Marshal(data)
	now := s.now().UnixMilli()
	order, err := s.clinical.CreateInpatientRecord(ctx, &mra.InpatientRecordDTO{
		RecordId: s.id("IREC_"), ResourceType: "MEDICATION_ORDER",
		BusinessNo: "VERBAL_" + s.id(""), EncounterNo: req.EncounterNo,
		PatientId: encounter.PatientId, WardId: encounter.WardId,
		Priority: priority, EffectiveAtMs: now, DataJson: string(raw),
	}, "PENDING_CONFIRMATION", recordDedupeKey("VERBAL_ORDER", req.RequestId),
		req.DoctorId, req.RequestId)
	if err != nil {
		return nil, err
	}
	return &mra.CreateInpatientVerbalOrderResp{
		Base: errno.OkBaseResp(), Order: order,
	}, nil
}

func (s *Service) ConfirmInpatientVerbalOrder(
	ctx context.Context, req *mra.ConfirmInpatientVerbalOrderReq,
) (*mra.ConfirmInpatientVerbalOrderResp, error) {
	if req == nil || !validText(req.RecordId, 64) ||
		req.ExpectedVersion <= 0 || !validText(req.Reason, 500) ||
		!validText(req.RequestId, 128) || !validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam
	}
	current, err := s.clinical.GetInpatientRecord(ctx, req.RecordId)
	if err != nil {
		return nil, err
	}
	if current.ResourceType != "MEDICATION_ORDER" ||
		current.Status != "PENDING_CONFIRMATION" {
		return nil, errno.ErrInvalidParam.WithMsg("verbal order is not pending confirmation")
	}
	data := map[string]any{}
	_ = json.Unmarshal([]byte(current.DataJson), &data)
	if stringValue(data["ordered_by_doctor_id"]) != req.DoctorId {
		return nil, errno.ErrNotFound
	}
	patch, _ := json.Marshal(map[string]any{
		"confirmed_by_doctor_id": req.DoctorId,
		"confirmed_at_ms":        s.now().UnixMilli(),
		"confirmation_reason":    strings.TrimSpace(req.Reason),
	})
	result, err := s.TransitionInpatientRecord(ctx, &mra.TransitionInpatientRecordReq{
		RecordId: req.RecordId, Action: "CONFIRM",
		ExpectedVersion: req.ExpectedVersion, Reason: strings.TrimSpace(req.Reason),
		DataJson: string(patch), RequestId: req.RequestId, DoctorId: req.DoctorId,
	})
	if err != nil {
		return nil, err
	}
	return &mra.ConfirmInpatientVerbalOrderResp{
		Base: errno.OkBaseResp(), Order: result.Record,
	}, nil
}

func (s *Service) CreateInpatientMedicationReconciliation(
	ctx context.Context, req *mra.CreateInpatientMedicationReconciliationReq,
) (*mra.CreateInpatientMedicationReconciliationResp, error) {
	if req == nil || !validText(req.EncounterNo, 64) ||
		!validText(req.Reason, 500) || !validText(req.RequestId, 128) ||
		!validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam
	}
	var items []map[string]any
	if err := json.Unmarshal([]byte(req.ItemsJson), &items); err != nil || len(items) == 0 {
		return nil, errno.ErrInvalidParam.WithMsg(
			"medication reconciliation items must be a non-empty JSON array",
		)
	}
	for _, item := range items {
		if !validText(stringValue(item["drug_name"]), 256) ||
			!validText(stringValue(item["source"]), 128) ||
			!validText(stringValue(item["decision"]), 64) {
			return nil, errno.ErrInvalidParam.WithMsg(
				"each medication reconciliation item requires drug_name, source and decision",
			)
		}
		if item["continue"] == nil {
			return nil, errno.ErrInvalidParam.WithMsg(
				"each medication reconciliation item requires continue boolean",
			)
		}
	}
	encounter, err := s.encounters.GetEncounter(ctx, req.EncounterNo)
	if err != nil {
		return nil, err
	}
	if err := s.authorizeClinicalActor(ctx, req.DoctorId, "MEDICATION_RECONCILIATION",
		req.EncounterNo, encounter.WardId, "MEDICATION_RECONCILIATION_MANAGE"); err != nil {
		return nil, err
	}
	data, _ := json.Marshal(map[string]any{
		"items": items, "reason": strings.TrimSpace(req.Reason),
		"created_by": req.DoctorId,
	})
	now := s.now().UnixMilli()
	record, err := s.clinical.CreateInpatientRecord(ctx, &mra.InpatientRecordDTO{
		RecordId: s.id("IREC_"), ResourceType: "MEDICATION_RECONCILIATION",
		BusinessNo: "MREC_" + s.id(""), EncounterNo: req.EncounterNo,
		PatientId: encounter.PatientId, WardId: encounter.WardId,
		Priority: "NORMAL", EffectiveAtMs: now, DataJson: string(data),
	}, "DRAFT", recordDedupeKey("MED_RECON", req.RequestId),
		req.DoctorId, req.RequestId)
	if err != nil {
		return nil, err
	}
	return &mra.CreateInpatientMedicationReconciliationResp{
		Base: errno.OkBaseResp(), Reconciliation: record,
	}, nil
}

func (s *Service) ConfirmInpatientMedicationReconciliation(
	ctx context.Context, req *mra.ConfirmInpatientMedicationReconciliationReq,
) (*mra.ConfirmInpatientMedicationReconciliationResp, error) {
	if req == nil || !validText(req.RecordId, 64) ||
		req.ExpectedVersion <= 0 || !validText(req.Reason, 500) ||
		!validText(req.RequestId, 128) || !validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam
	}
	current, err := s.clinical.GetInpatientRecord(ctx, req.RecordId)
	if err != nil {
		return nil, err
	}
	if current.ResourceType != "MEDICATION_RECONCILIATION" {
		return nil, errno.ErrInvalidParam.WithMsg("record is not a medication reconciliation")
	}
	result, err := s.TransitionInpatientRecord(ctx, &mra.TransitionInpatientRecordReq{
		RecordId: req.RecordId, Action: "CONFIRM",
		ExpectedVersion: req.ExpectedVersion, Reason: strings.TrimSpace(req.Reason),
		RequestId: req.RequestId, DoctorId: req.DoctorId,
	})
	if err != nil {
		return nil, err
	}
	return &mra.ConfirmInpatientMedicationReconciliationResp{
		Base: errno.OkBaseResp(), Reconciliation: result.Record,
	}, nil
}

func (s *Service) ReviewInpatientMedicationOrder(
	ctx context.Context, req *mra.ReviewInpatientMedicationOrderReq,
) (*mra.ReviewInpatientMedicationOrderResp, error) {
	if req == nil || !validText(req.OrderRecordId, 64) ||
		!slices.Contains([]string{"APPROVE", "RETURN"}, req.Decision) ||
		!validText(req.Opinion, 4000) || !validText(req.Reason, 500) ||
		!validText(req.RequestId, 128) || !validText(req.OperatorId, 64) {
		return nil, errno.ErrInvalidParam
	}
	order, err := s.clinical.GetInpatientRecord(ctx, req.OrderRecordId)
	if err != nil {
		return nil, err
	}
	if order.ResourceType != "MEDICATION_ORDER" {
		return nil, errno.ErrInvalidParam.WithMsg("record is not a medication order")
	}
	if err := s.authorizeClinicalStaff(ctx, req.OperatorId, "PHARMACIST",
		order.WardId, "PHARMACY_REVIEW"); err != nil {
		return nil, err
	}
	if req.Decision == "RETURN" &&
		!slices.Contains([]string{"SUBMITTED", "RETURNED"}, order.Status) {
		return nil, errno.ErrInvalidParam.WithMsg("only submitted medication orders can be returned")
	}
	if req.Decision == "APPROVE" && order.Status != "SUBMITTED" {
		return nil, errno.ErrInvalidParam.WithMsg(
			"only submitted medication orders can be approved",
		)
	}
	reviewedOrderVersion := order.Version
	if req.Decision == "RETURN" && order.Status == "SUBMITTED" {
		_, transitionErr := s.clinical.TransitionInpatientRecord(
			ctx, order.RecordId, "RETURN", "RETURNED",
			strings.TrimSpace(req.Reason), `{"pharmacist_return":true}`, "",
			s.now().UnixMilli(), order.Version, req.OperatorId, req.RequestId+":order",
		)
		if transitionErr != nil {
			return nil, transitionErr
		}
		order, transitionErr = s.clinical.GetInpatientRecord(ctx, order.RecordId)
		if transitionErr != nil {
			return nil, transitionErr
		}
	}
	reviewData, _ := json.Marshal(map[string]any{
		"order_record_id": order.RecordId, "decision": req.Decision,
		"opinion": strings.TrimSpace(req.Opinion), "reviewed_by": req.OperatorId,
		"reviewed_at_ms": s.now().UnixMilli(), "reason": strings.TrimSpace(req.Reason),
		"order_version": reviewedOrderVersion,
	})
	now := s.now().UnixMilli()
	reviewStatus := "APPROVED"
	if req.Decision == "RETURN" {
		reviewStatus = "RETURNED"
	}
	review, err := s.clinical.CreateInpatientRecord(ctx, &mra.InpatientRecordDTO{
		RecordId: s.id("IREC_"), ResourceType: "PHARMACIST_REVIEW",
		BusinessNo: "RXREV_" + s.id(""), EncounterNo: order.EncounterNo,
		PatientId: order.PatientId, WardId: order.WardId,
		Priority: order.Priority, SourceType: "MEDICATION_ORDER",
		SourceId: order.RecordId, EffectiveAtMs: now, DataJson: string(reviewData),
	}, reviewStatus, recordDedupeKey("RX_REVIEW", req.RequestId),
		req.OperatorId, req.RequestId)
	if err != nil {
		return nil, err
	}
	return &mra.ReviewInpatientMedicationOrderResp{
		Base: errno.OkBaseResp(), Review: review, Order: order,
	}, nil
}

func (s *Service) ReturnInpatientMedication(
	ctx context.Context, req *mra.ReturnInpatientMedicationReq,
) (*mra.ReturnInpatientMedicationResp, error) {
	if req == nil || !validText(req.DispenseRecordId, 64) ||
		req.Quantity < 1 || req.Quantity > 1_000_000 ||
		!validText(req.Reason, 500) || !json.Valid([]byte(req.DataJson)) ||
		!validText(req.RequestId, 128) || !validText(req.OperatorId, 64) {
		return nil, errno.ErrInvalidParam
	}
	dispense, err := s.clinical.GetInpatientRecord(ctx, req.DispenseRecordId)
	if err != nil {
		return nil, err
	}
	if dispense.ResourceType != "MEDICATION_DISPENSE" ||
		dispense.Status != "COMPLETED" {
		return nil, errno.ErrInvalidParam.WithMsg(
			"only a completed medication dispense can be returned",
		)
	}
	if err := s.authorizeClinicalStaff(ctx, req.OperatorId, "PHARMACIST",
		dispense.WardId, "MEDICATION_RETURN_MANAGE"); err != nil {
		return nil, err
	}
	dispenseData := map[string]any{}
	if err := json.Unmarshal([]byte(dispense.DataJson), &dispenseData); err != nil {
		return nil, errno.ErrInvalidParam.WithMsg("medication dispense data is invalid")
	}
	dispensedQuantity := int32JSON(dispenseData["boxes"])
	if dispensedQuantity < 1 {
		return nil, errno.ErrInvalidParam.WithMsg(
			"medication dispense has no returnable quantity",
		)
	}
	returnedQuantity, err := s.returnedMedicationQuantity(ctx, dispense)
	if err != nil {
		return nil, err
	}
	if returnedQuantity > dispensedQuantity ||
		req.Quantity > dispensedQuantity-returnedQuantity {
		return nil, errno.ErrInvalidParam.WithMsg(
			"medication return quantity exceeds the remaining dispensed quantity",
		)
	}
	remainingQuantity := dispensedQuantity - returnedQuantity
	if req.Quantity < remainingQuantity {
		return nil, errno.ErrInvalidParam.WithMsg(
			"medication return must include the full remaining pharmacy quantity",
		)
	}
	if req.Quantity == remainingQuantity {
		if err := s.cancelPharmacyDispense(ctx, dispenseData); err != nil {
			return nil, err
		}
	}
	data, _ := json.Marshal(map[string]any{
		"dispense_record_id": dispense.RecordId, "quantity": req.Quantity,
		"reason": strings.TrimSpace(req.Reason), "details": json.RawMessage(req.DataJson),
	})
	now := s.now().UnixMilli()
	item, err := s.clinical.CreateInpatientRecord(ctx, &mra.InpatientRecordDTO{
		RecordId: s.id("IREC_"), ResourceType: "MEDICATION_RETURN",
		BusinessNo: "RXRET_" + s.id(""), EncounterNo: dispense.EncounterNo,
		PatientId: dispense.PatientId, WardId: dispense.WardId,
		Priority: dispense.Priority, SourceType: "MEDICATION_DISPENSE",
		SourceId: dispense.RecordId, EffectiveAtMs: now, DataJson: string(data),
	}, "RECORDED", recordDedupeKey("MED_RETURN", req.RequestId),
		req.OperatorId, req.RequestId)
	if err != nil {
		return nil, err
	}
	return &mra.ReturnInpatientMedicationResp{
		Base: errno.OkBaseResp(), ReturnRecord: item,
	}, nil
}

func (s *Service) cancelPharmacyDispense(
	ctx context.Context, dispenseData map[string]any,
) error {
	pharmacyData, _ := dispenseData["pharmacy_dispense"].(map[string]any)
	orderNo := stringValue(pharmacyData["order_no"])
	if orderNo == "" {
		return errno.ErrInvalidParam.WithMsg(
			"medication dispense has no pharmacy order reference",
		)
	}
	if s.drugCatalog == nil {
		return errno.ErrCacheUnavailable.WithMsg("pharmacy service is unavailable")
	}
	cancelCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	response, err := s.drugCatalog.CancelDispense(
		cancelCtx, &pharmacy.CancelDispenseReq{OrderNo: orderNo},
	)
	if err != nil {
		return errno.ErrUpstreamTimeout.WithMsg(
			"pharmacy return result is unknown; query before retry",
		)
	}
	if response == nil || response.Base == nil {
		return errno.ErrInternal.WithMsg("pharmacy return response is invalid")
	}
	if response.Base.Code != 0 {
		return errno.Errno{Code: response.Base.Code, Msg: response.Base.Msg}
	}
	return nil
}

func (s *Service) returnedMedicationQuantity(
	ctx context.Context, dispense *mra.InpatientRecordDTO,
) (int32, error) {
	const pageSize int32 = 100
	var total int32
	for offset := int32(0); ; offset += pageSize {
		items, err := s.clinical.ListInpatientRecords(
			ctx, dispense.EncounterNo, dispense.PatientId, dispense.WardId,
			"MEDICATION_RETURN", "RECORDED", pageSize, offset,
		)
		if err != nil {
			return 0, err
		}
		for _, item := range items {
			if item == nil || item.SourceType != "MEDICATION_DISPENSE" ||
				item.SourceId != dispense.RecordId {
				continue
			}
			data := map[string]any{}
			if json.Unmarshal([]byte(item.DataJson), &data) != nil {
				continue
			}
			quantity := int32JSON(data["quantity"])
			if quantity < 1 || quantity > math.MaxInt32-total {
				return 0, errno.ErrInternal.WithMsg(
					"medication returned quantity is invalid",
				)
			}
			total += quantity
		}
		if len(items) < int(pageSize) {
			return total, nil
		}
	}
}
