package biz

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

func (s *Service) DispenseInpatientMedication(
	ctx context.Context, req *mra.DispenseInpatientMedicationReq,
) (*mra.DispenseInpatientMedicationResp, error) {
	if req == nil ||
		!validText(req.OrderRecordId, 64) ||
		!validText(req.RequestId, 128) ||
		!validText(req.OperatorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid medication dispense request")
	}
	if existing, err := s.clinical.FindInpatientRecordByRequest(ctx, req.RequestId); err == nil {
		if existing.EncounterNo == "" ||
			existing.ResourceType != "MEDICATION_DISPENSE" ||
			existing.SourceId != req.OrderRecordId {
			return nil, errno.ErrSessionBusy.WithMsg(
				"medication dispense request payload mismatch",
			)
		}
		encounter, getErr := s.encounters.GetEncounter(ctx, existing.EncounterNo)
		if getErr != nil {
			return nil, getErr
		}
		if authErr := s.authorizeClinicalStaff(
			ctx, req.OperatorId, "PHARMACIST", encounter.WardId, "MEDICATION_DISPENSE",
		); authErr != nil {
			return nil, authErr
		}
		return &mra.DispenseInpatientMedicationResp{
			Base: errno.OkBaseResp(), Dispense: existing,
		}, nil
	} else if errno.CodeOf(err) != errno.ErrNotFound.Code {
		return nil, err
	}
	order, err := s.clinical.GetInpatientRecord(ctx, req.OrderRecordId)
	if err != nil {
		return nil, err
	}
	if order.ResourceType != "MEDICATION_ORDER" ||
		!slices.Contains([]string{"SUBMITTED", "EXECUTING"}, order.Status) {
		return nil, errno.ErrInvalidParam.WithMsg("order is not dispensable")
	}
	if err := s.authorizeClinicalStaff(ctx, req.OperatorId, "PHARMACIST", order.WardId,
		"MEDICATION_DISPENSE"); err != nil {
		return nil, err
	}
	if err := s.requireCurrentPharmacistApproval(ctx, order); err != nil {
		return nil, err
	}
	orderData := map[string]any{}
	if err := json.Unmarshal([]byte(order.DataJson), &orderData); err != nil {
		return nil, errno.ErrInvalidParam.WithMsg("medication order data is invalid")
	}
	safety, _ := orderData["medication_safety"].(map[string]any)
	drugID := int64Value(safety["catalog_drug_id"])
	boxes := int32JSON(orderData["boxes"])
	if boxes < 1 {
		boxes = 1
	}
	drugName := stringValue(orderData["drug_name"])
	if drugID <= 0 {
		if s.drugCatalog == nil {
			return nil, errno.ErrCacheUnavailable.WithMsg("pharmacy drug catalog is unavailable")
		}
		queryCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		response, queryErr := s.drugCatalog.QueryDrugSpecs(queryCtx,
			&pharmacy.QueryDrugSpecsReq{DrugNames: []string{drugName}})
		cancel()
		if queryErr != nil || response == nil || response.Base == nil || response.Base.Code != 0 {
			return nil, errno.ErrCacheUnavailable.WithMsg("pharmacy drug catalog is unavailable")
		}
		for _, drug := range response.Drugs {
			if strings.EqualFold(drug.Name, drugName) {
				drugID = drug.DrugId
				break
			}
		}
	}
	if drugID <= 0 || boxes < 1 {
		return nil, errno.ErrInvalidParam.WithMsg("medication order has no dispensable catalog item")
	}
	if s.drugCatalog == nil {
		return nil, errno.ErrCacheUnavailable.WithMsg("pharmacy service is unavailable")
	}
	source := "INPATIENT"
	dispenseCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	dispenseResponse, err := s.drugCatalog.DispenseDrugs(dispenseCtx,
		&pharmacy.DispenseDrugsReq{
			OrderNo:        order.BusinessNo,
			PrescriptionId: order.RecordId,
			Items:          []*pharmacy.DispenseItem{{DrugId: drugID, Boxes: boxes}},
			Source:         &source,
		})
	cancel()
	if err != nil || dispenseResponse == nil || dispenseResponse.Base == nil {
		return nil, errno.ErrUpstreamTimeout.WithMsg("pharmacy dispense result is unknown; query before retry")
	}
	if dispenseResponse.Base.Code != 0 {
		return nil, pharmacyError(dispenseResponse.Base.Code)
	}
	if !validText(dispenseResponse.PickupCode, 64) {
		return nil, errno.ErrInternal.WithMsg("pharmacy did not return a pickup code")
	}
	orderData["pharmacy_dispense"] = map[string]any{
		"pickup_code": dispenseResponse.PickupCode,
		"drug_id":     drugID,
		"boxes":       boxes,
		"order_no":    order.BusinessNo,
	}
	data, err := json.Marshal(orderData)
	if err != nil {
		return nil, err
	}
	dispense, err := s.clinical.CreateInpatientRecord(ctx, &mra.InpatientRecordDTO{
		RecordId: s.id("IREC_"), ResourceType: "MEDICATION_DISPENSE",
		BusinessNo: "DISP_" + order.BusinessNo, EncounterNo: order.EncounterNo,
		Priority: order.Priority, SourceType: "MEDICATION_ORDER",
		SourceId: order.RecordId, EffectiveAtMs: s.now().UnixMilli(),
		DataJson: string(data),
	}, "COMPLETED", recordDedupeKey("MEDICATION_DISPENSE", order.RecordId),
		req.OperatorId, req.RequestId)
	if err != nil {
		return nil, err
	}
	return &mra.DispenseInpatientMedicationResp{
		Base: errno.OkBaseResp(), Dispense: dispense,
	}, nil
}

func (s *Service) requireCurrentPharmacistApproval(
	ctx context.Context, order *mra.InpatientRecordDTO,
) error {
	const pageSize int32 = 100
	for offset := int32(0); ; offset += pageSize {
		reviews, err := s.clinical.ListInpatientRecords(
			ctx, order.EncounterNo, "", "", "PHARMACIST_REVIEW", "APPROVED",
			pageSize, offset,
		)
		if err != nil {
			return err
		}
		for _, review := range reviews {
			if review == nil || review.ResourceType != "PHARMACIST_REVIEW" ||
				review.Status != "APPROVED" ||
				review.SourceType != "MEDICATION_ORDER" ||
				review.SourceId != order.RecordId {
				continue
			}
			data := map[string]any{}
			if json.Unmarshal([]byte(review.DataJson), &data) != nil {
				continue
			}
			approvedVersion := int64Value(data["order_version"])
			if stringValue(data["decision"]) == "APPROVE" &&
				(approvedVersion == order.Version ||
					(order.Status == "EXECUTING" &&
						approvedVersion > 0 &&
						approvedVersion+1 == order.Version)) {
				return nil
			}
		}
		if len(reviews) < int(pageSize) {
			break
		}
	}
	return errno.ErrInvalidParam.WithMsg(
		"medication order requires pharmacist approval for the current version",
	)
}

func pharmacyError(code int32) error {
	switch code {
	case errno.ErrInvalidParam.Code:
		return errno.ErrInvalidParam.WithMsg("pharmacy rejected dispense request")
	case errno.ErrInsufficientStock.Code:
		return errno.ErrInsufficientStock.WithMsg("pharmacy stock is insufficient")
	case errno.ErrCacheUnavailable.Code:
		return errno.ErrCacheUnavailable.WithMsg("pharmacy service is unavailable")
	case errno.ErrUpstreamTimeout.Code:
		return errno.ErrUpstreamTimeout.WithMsg("pharmacy dispense timed out; query before retry")
	default:
		return errno.ErrInternal.WithMsg("pharmacy dispense failed")
	}
}

func int64Value(value any) int64 {
	number, ok := value.(float64)
	if !ok {
		return 0
	}
	return int64(number)
}

func float64Value(value any) float64 {
	switch typed := value.(type) {
	case float64:
		return typed
	case int64:
		return float64(typed)
	case int:
		return float64(typed)
	default:
		return 0
	}
}

func int32JSON(value any) int32 {
	return int32(int64Value(value))
}
