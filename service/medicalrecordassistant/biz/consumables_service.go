package biz

import (
	"context"
	"encoding/json"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

func (s *Service) ListConsumableUsage(
	ctx context.Context, req *mra.ListConsumableUsageReq,
) (*mra.ListConsumableUsageResp, error) {
	if req == nil || !validText(req.DoctorId, 64) || req.Offset < 0 ||
		(req.PatientId != "" && !validText(req.PatientId, 64)) ||
		(req.BatchNo != "" && !validText(req.BatchNo, 128)) ||
		(req.SerialNo != "" && !validText(req.SerialNo, 128)) ||
		(req.PatientId == "" && req.BatchNo == "" && req.SerialNo == "") {
		return nil, errno.ErrInvalidParam.WithMsg(
			"patient_id, batch_no or serial_no is required",
		)
	}
	if req.PatientId != "" {
		if err := s.requirePatientAccess(ctx, req.DoctorId, req.PatientId); err != nil &&
			s.authorizeClinicalStaff(ctx, req.DoctorId, "", "",
				"CONSUMABLE_VIEW") != nil {
			return nil, err
		}
	} else if err := s.authorizeClinicalStaff(ctx, req.DoctorId, "", "",
		"CONSUMABLE_VIEW"); err != nil {
		return nil, err
	}
	items, err := s.consumables.ListConsumableUsage(ctx, req.PatientId, req.BatchNo,
		req.SerialNo, normalizedLimit(req.Limit), req.Offset)
	if err != nil {
		return nil, err
	}
	visible := make([]*mra.InpatientRecordDTO, 0, len(items))
	for _, item := range items {
		if item.PatientId == "" {
			visible = append(visible, item)
			continue
		}
		if err := s.requirePatientAccess(ctx, req.DoctorId, item.PatientId); err == nil ||
			s.authorizeClinicalStaff(ctx, req.DoctorId, "", item.WardId,
				"CONSUMABLE_VIEW") == nil {
			visible = append(visible, item)
		}
	}
	if err := s.auditRead(ctx, req.DoctorId, "CONSUMABLE_USAGE_LIST",
		"consumable_usage", req.BatchNo+":"+req.SerialNo); err != nil {
		return nil, err
	}
	return &mra.ListConsumableUsageResp{Base: errno.OkBaseResp(), Usages: visible}, nil
}

func (s *Service) RecallConsumableBatch(
	ctx context.Context, req *mra.RecallConsumableBatchReq,
) (*mra.RecallConsumableBatchResp, error) {
	if req == nil || !validText(req.BatchNo, 128) ||
		!validText(req.Reason, 500) || !validText(req.RequestId, 128) ||
		!validText(req.OperatorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid consumable recall request")
	}
	if err := s.authorizeClinicalStaff(ctx, req.OperatorId, "", "",
		"CONSUMABLE_RECALL"); err != nil {
		return nil, err
	}
	count, followUps, err := s.consumables.RecallConsumableBatch(ctx,
		req.BatchNo, req.Reason, req.OperatorId, req.RequestId)
	if err != nil {
		return nil, err
	}
	return &mra.RecallConsumableBatchResp{
		Base: errno.OkBaseResp(), AffectedCount: count, FollowUpRecordIds: followUps,
	}, nil
}

func validateConsumableData(resourceType, raw string) error {
	data := map[string]any{}
	if err := json.Unmarshal([]byte(raw), &data); err != nil {
		return errno.ErrInvalidParam.WithMsg("consumable data must be a JSON object")
	}
	if !validText(stringValue(data["product_code"]), 128) ||
		!validText(stringValue(data["batch_no"]), 128) ||
		!validText(stringValue(data["barcode"]), 128) {
		return errno.ErrInvalidParam.WithMsg(
			"consumable usage requires product_code, batch_no and barcode",
		)
	}
	if resourceType == "IMPLANT_USAGE" &&
		(!validText(stringValue(data["serial_no"]), 128) ||
			!validText(stringValue(data["sterile_batch_no"]), 128)) {
		return errno.ErrInvalidParam.WithMsg(
			"implant usage requires serial_no and sterile_batch_no",
		)
	}
	if quantity := int32JSON(data["quantity"]); quantity != 0 && quantity < 1 {
		return errno.ErrInvalidParam.WithMsg("consumable quantity must be positive")
	}
	return nil
}
