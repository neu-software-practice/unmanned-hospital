package biz

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

func (s *Service) CreateInpatientOrderSetTemplate(
	ctx context.Context, req *mra.CreateInpatientOrderSetTemplateReq,
) (*mra.CreateInpatientOrderSetTemplateResp, error) {
	if req == nil || !validText(req.Name, 128) ||
		!validText(req.RequestId, 128) || !validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid order-set template")
	}
	var items []map[string]any
	if err := json.Unmarshal([]byte(req.ItemsJson), &items); err != nil ||
		len(items) == 0 || len(items) > 50 {
		return nil, errno.ErrInvalidParam.WithMsg(
			"order-set items must contain 1-50 JSON objects",
		)
	}
	for _, item := range items {
		if !validText(stringValue(item["resource_type"]), 40) ||
			item["order_data"] == nil {
			return nil, errno.ErrInvalidParam.WithMsg(
				"each order-set item requires resource_type and order_data",
			)
		}
	}
	data, _ := json.Marshal(map[string]any{
		"template_only": true, "name": strings.TrimSpace(req.Name), "items": items,
	})
	now := s.now().UnixMilli()
	record, err := s.clinical.CreateInpatientRecord(ctx, &mra.InpatientRecordDTO{
		RecordId: s.id("IREC_"), ResourceType: "ORDER_SET",
		BusinessNo: "OSET_" + s.id(""), Priority: "NORMAL",
		SourceType: "CONFIG", SourceId: "order_set_template",
		EffectiveAtMs: now, DataJson: string(data),
	}, "PUBLISHED", recordDedupeKey("ORDER_SET_TEMPLATE", req.RequestId),
		req.DoctorId, req.RequestId)
	if err != nil {
		return nil, err
	}
	return &mra.CreateInpatientOrderSetTemplateResp{
		Base: errno.OkBaseResp(), Template: record,
	}, nil
}

func (s *Service) ApplyInpatientOrderSet(
	ctx context.Context, req *mra.ApplyInpatientOrderSetReq,
) (*mra.ApplyInpatientOrderSetResp, error) {
	if req == nil || !validText(req.EncounterNo, 64) ||
		!validText(req.TemplateRecordId, 64) ||
		!validText(req.RequestId, 128) || !validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam
	}
	if s.recordBatches == nil {
		return nil, errno.ErrNotFound.WithMsg("record batch storage is not configured")
	}
	encounter, err := s.encounters.GetEncounter(ctx, req.EncounterNo)
	if err != nil {
		return nil, err
	}
	if err := s.authorizeClinicalActor(ctx, req.DoctorId, "ORDER_SET",
		req.EncounterNo, encounter.WardId, "ORDER_SET_APPLY"); err != nil {
		return nil, err
	}
	if existing, lookupErr := s.clinical.FindInpatientRecordByRequest(
		ctx, req.RequestId,
	); lookupErr == nil {
		if existing.ResourceType != "ORDER_SET" ||
			existing.EncounterNo != req.EncounterNo ||
			existing.SourceType != "ORDER_SET_TEMPLATE" ||
			existing.SourceId != req.TemplateRecordId {
			return nil, errno.ErrSessionBusy.WithMsg(
				"order-set application request payload mismatch",
			)
		}
		records, listErr := s.clinical.ListInpatientRecords(
			ctx, req.EncounterNo, "", "", "", "", 100, 0,
		)
		if listErr != nil {
			return nil, listErr
		}
		out := []*mra.InpatientRecordDTO{existing}
		for _, record := range records {
			if record.SourceType == "ORDER_SET" && record.SourceId == existing.RecordId {
				out = append(out, record)
			}
		}
		return &mra.ApplyInpatientOrderSetResp{
			Base: errno.OkBaseResp(), Records: out,
		}, nil
	} else if errno.CodeOf(lookupErr) != errno.ErrNotFound.Code {
		return nil, lookupErr
	}
	template, err := s.clinical.GetInpatientRecord(ctx, req.TemplateRecordId)
	if err != nil {
		return nil, err
	}
	if template.ResourceType != "ORDER_SET" || template.Status != "PUBLISHED" {
		return nil, errno.ErrInvalidParam.WithMsg("order-set template is not published")
	}
	templateData := map[string]any{}
	if err := json.Unmarshal([]byte(template.DataJson), &templateData); err != nil {
		return nil, err
	}
	templateOnly, _ := templateData["template_only"].(bool)
	rawItems, _ := templateData["items"].([]any)
	if !templateOnly || len(rawItems) == 0 || len(rawItems) > 50 {
		return nil, errno.ErrInvalidParam.WithMsg("invalid order-set template payload")
	}
	now := s.now().UnixMilli()
	parentID := s.id("IREC_")
	parent := &mra.InpatientRecordDTO{
		RecordId: parentID, ResourceType: "ORDER_SET",
		BusinessNo: "OSAPP_" + s.id(""), EncounterNo: req.EncounterNo,
		PatientId: encounter.PatientId, WardId: encounter.WardId,
		Priority: "NORMAL", SourceType: "ORDER_SET_TEMPLATE",
		SourceId: template.RecordId, EffectiveAtMs: now,
		DataJson: template.DataJson,
	}
	records := []*mra.InpatientRecordDTO{parent}
	statuses := []string{"SUBMITTED"}
	requestIDs := []string{req.RequestId}
	for index, raw := range rawItems {
		item, _ := raw.(map[string]any)
		resourceType := strings.ToUpper(strings.TrimSpace(stringValue(item["resource_type"])))
		if resourceType != "ORDER" && resourceType != "MEDICATION_ORDER" &&
			resourceType != "CLINICAL_REQUEST" {
			return nil, errno.ErrInvalidParam.WithMsg(
				"order-set item resource_type must be ORDER, MEDICATION_ORDER or CLINICAL_REQUEST",
			)
		}
		var orderData []byte
		switch typed := item["order_data"].(type) {
		case string:
			if !json.Valid([]byte(typed)) {
				return nil, errno.ErrInvalidParam.WithMsg("order_data string must be valid JSON")
			}
			orderData = []byte(typed)
		default:
			orderData, err = json.Marshal(typed)
			if err != nil {
				return nil, err
			}
		}
		if resourceType == "MEDICATION_ORDER" {
			validated, validateErr := s.validateMedicationOrder(
				ctx, &mra.CreateInpatientRecordReq{
					DataJson: string(orderData), DoctorId: req.DoctorId,
				}, encounter,
			)
			if validateErr != nil {
				return nil, validateErr
			}
			orderData = []byte(validated)
		}
		priority := strings.ToUpper(strings.TrimSpace(stringValue(item["priority"])))
		if priority == "" {
			priority = "NORMAL"
		}
		if priority != "NORMAL" && priority != "URGENT" &&
			priority != "EMERGENT" && priority != "RESCUE" {
			return nil, errno.ErrInvalidParam.WithMsg("invalid order-set item priority")
		}
		childID := s.id("IREC_")
		records = append(records, &mra.InpatientRecordDTO{
			RecordId: childID, ResourceType: resourceType,
			BusinessNo:  "OSITEM_" + strconv.Itoa(index+1) + "_" + s.id(""),
			EncounterNo: req.EncounterNo, PatientId: encounter.PatientId,
			WardId: encounter.WardId, Priority: priority,
			SourceType: "ORDER_SET", SourceId: parentID,
			EffectiveAtMs: now, DataJson: string(orderData),
		})
		statuses = append(statuses, "SUBMITTED")
		requestIDs = append(requestIDs,
			recordDedupeKey("ORDER_SET_ITEM", req.RequestId, strconv.Itoa(index)))
	}
	created, err := s.recordBatches.CreateInpatientRecordBatch(
		ctx, records, statuses, requestIDs, req.DoctorId,
	)
	if err != nil {
		return nil, err
	}
	return &mra.ApplyInpatientOrderSetResp{
		Base: errno.OkBaseResp(), Records: created,
	}, nil
}
