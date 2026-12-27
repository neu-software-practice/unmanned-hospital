package biz

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

func requestPriority(urgency string) (string, error) {
	switch strings.ToUpper(strings.TrimSpace(urgency)) {
	case "NORMAL", "ELECTIVE", "ROUTINE":
		return "NORMAL", nil
	case "URGENT":
		return "URGENT", nil
	case "EMERGENT", "EMERGENCY", "CRITICAL":
		return "EMERGENT", nil
	default:
		return "", errno.ErrInvalidParam.WithMsg("unsupported clinical request urgency")
	}
}

func jsonObjectValue(value any) (map[string]any, bool) {
	switch typed := value.(type) {
	case map[string]any:
		return typed, len(typed) > 0
	case string:
		if !validText(typed, 16_384) {
			return nil, false
		}
		object := map[string]any{}
		if err := json.Unmarshal([]byte(typed), &object); err != nil ||
			len(object) == 0 {
			return nil, false
		}
		return object, true
	default:
		return nil, false
	}
}

func (s *Service) CreateInpatientConsultation(
	ctx context.Context, req *mra.CreateInpatientConsultationReq,
) (*mra.CreateInpatientConsultationResp, error) {
	if req == nil ||
		!validText(req.EncounterNo, 64) ||
		!validText(req.TargetDepartment, 128) ||
		!validText(req.Purpose, 2000) ||
		!validText(req.PatientSummary, 4000) ||
		!json.Valid([]byte(req.KeyResultsJson)) ||
		req.ExpectedDueAtMs <= s.now().UnixMilli() ||
		!validText(req.RequestId, 128) || !validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid consultation request")
	}
	priority, err := requestPriority(req.Urgency)
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(map[string]any{
		"request_kind": "CONSULT", "target_department": req.TargetDepartment,
		"assigned_doctor_id": req.TargetDoctorId, "purpose": req.Purpose,
		"urgency": strings.ToUpper(req.Urgency), "patient_summary": req.PatientSummary,
		"key_results":        json.RawMessage(req.KeyResultsJson),
		"expected_due_at_ms": req.ExpectedDueAtMs,
	})
	if err != nil {
		return nil, err
	}
	record, err := s.CreateInpatientRecord(ctx, &mra.CreateInpatientRecordReq{
		ResourceType: "CLINICAL_REQUEST", BusinessNo: "CONS_" +
			strings.ReplaceAll(s.id(""), "-", ""), EncounterNo: req.EncounterNo,
		Priority: priority, EffectiveAtMs: s.now().UnixMilli(),
		DataJson: string(data), RequestId: req.RequestId, DoctorId: req.DoctorId,
	})
	if err != nil {
		return nil, err
	}
	return &mra.CreateInpatientConsultationResp{
		Base: errno.OkBaseResp(), Consultation: record.Record,
	}, nil
}

func (s *Service) TransitionInpatientConsultation(
	ctx context.Context, req *mra.TransitionInpatientConsultationReq,
) (*mra.TransitionInpatientConsultationResp, error) {
	if req == nil || !validText(req.RecordId, 64) ||
		!slices.Contains([]string{
			"ASSIGN", "ACCEPT", "REJECT", "RETURN", "START", "REPORT", "CLOSE", "CANCEL",
		}, req.Action) ||
		!validText(req.Reason, 500) || req.ExpectedVersion <= 0 ||
		!validText(req.RequestId, 128) || !validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid consultation transition")
	}
	current, err := s.clinical.GetInpatientRecord(ctx, req.RecordId)
	if err != nil {
		return nil, err
	}
	data := map[string]any{}
	if err := json.Unmarshal([]byte(current.DataJson), &data); err != nil ||
		!strings.EqualFold(stringValue(data["request_kind"]), "CONSULT") {
		return nil, errno.ErrInvalidParam.WithMsg("record is not a consultation")
	}
	patch := map[string]any{}
	if req.Action == "ASSIGN" {
		if !validText(req.AssignedDoctorId, 64) {
			return nil, errno.ErrInvalidParam.WithMsg("assigned_doctor_id is required")
		}
		patch["assigned_doctor_id"] = req.AssignedDoctorId
	}
	if req.Action == "ACCEPT" && stringValue(data["assigned_doctor_id"]) != "" &&
		stringValue(data["assigned_doctor_id"]) != req.DoctorId {
		return nil, errno.ErrInvalidParam.WithMsg("only assigned consultant can accept")
	}
	if req.Action == "REPORT" && !validText(req.Opinion, 8000) {
		return nil, errno.ErrInvalidParam.WithMsg("consultation opinion is required")
	}
	if req.Action == "REPORT" {
		patch["opinion"] = req.Opinion
		patch["reported_by"] = req.DoctorId
		patch["reported_at_ms"] = s.now().UnixMilli()
	}
	patch["last_action"] = req.Action
	raw, _ := json.Marshal(patch)
	result, err := s.TransitionInpatientRecord(ctx, &mra.TransitionInpatientRecordReq{
		RecordId: req.RecordId, Action: req.Action, ExpectedVersion: req.ExpectedVersion,
		Reason: req.Reason, DataJson: string(raw), RequestId: req.RequestId,
		DoctorId: req.DoctorId,
	})
	if err != nil {
		return nil, err
	}
	return &mra.TransitionInpatientConsultationResp{
		Base: errno.OkBaseResp(), Consultation: result.Record,
	}, nil
}

func (s *Service) CreateInpatientMDT(
	ctx context.Context, req *mra.CreateInpatientMDTReq,
) (*mra.CreateInpatientMDTResp, error) {
	if req == nil {
		return nil, errno.ErrInvalidParam.WithMsg("invalid MDT request")
	}
	members := cleanList(req.GetMemberIds())
	if !validText(req.EncounterNo, 64) ||
		!validText(req.TeamName, 256) || len(members) < 2 ||
		len(members) != len(req.GetMemberIds()) ||
		!validText(req.Purpose, 2000) || !validText(req.PatientSummary, 4000) ||
		req.PlannedAtMs <= s.now().UnixMilli() ||
		!validText(req.RequestId, 128) || !validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid MDT request")
	}
	encounter, err := s.encounters.GetEncounter(ctx, req.EncounterNo)
	if err != nil {
		return nil, err
	}
	if err := s.authorizeClinicalActor(ctx, req.DoctorId, "MDT",
		req.EncounterNo, encounter.WardId, "MDT_MANAGE"); err != nil {
		return nil, err
	}
	data, _ := json.Marshal(map[string]any{
		"team_name": strings.TrimSpace(req.TeamName), "member_ids": members,
		"purpose":         strings.TrimSpace(req.Purpose),
		"patient_summary": strings.TrimSpace(req.PatientSummary),
		"planned_at_ms":   req.PlannedAtMs, "opinions": []any{},
	})
	record, err := s.clinical.CreateInpatientRecord(ctx, &mra.InpatientRecordDTO{
		RecordId: s.id("IREC_"), ResourceType: "MDT",
		BusinessNo:  "MDT_" + strings.ReplaceAll(s.id(""), "-", ""),
		EncounterNo: req.EncounterNo, PatientId: encounter.PatientId,
		WardId: encounter.WardId, Priority: "NORMAL",
		EffectiveAtMs: s.now().UnixMilli(), DataJson: string(data),
	}, "IN_PROGRESS", "", req.DoctorId, req.RequestId)
	if err != nil {
		return nil, err
	}
	return &mra.CreateInpatientMDTResp{
		Base: errno.OkBaseResp(), Mdt: record,
	}, nil
}

func (s *Service) AppendInpatientMDTOpinion(
	ctx context.Context, req *mra.AppendInpatientMDTOpinionReq,
) (*mra.AppendInpatientMDTOpinionResp, error) {
	if req == nil || !validText(req.RecordId, 64) ||
		!validText(req.Opinion, 8000) ||
		!validText(req.Recommendation, 4000) ||
		req.ExpectedVersion <= 0 || !validText(req.RequestId, 128) ||
		!validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid MDT opinion")
	}
	current, err := s.clinical.GetInpatientRecord(ctx, req.RecordId)
	if err != nil {
		return nil, err
	}
	if err := s.requireMDTMutation(ctx, current, req.DoctorId); err != nil {
		return nil, err
	}
	if s.mdts == nil {
		return nil, errno.ErrNotFound.WithMsg("MDT storage is not configured")
	}
	record, err := s.mdts.AppendInpatientMDTOpinion(ctx, req.RecordId,
		strings.TrimSpace(req.Opinion), strings.TrimSpace(req.Recommendation),
		req.ExpectedVersion, req.DoctorId, req.RequestId)
	if err != nil {
		return nil, err
	}
	return &mra.AppendInpatientMDTOpinionResp{
		Base: errno.OkBaseResp(), Mdt: record,
	}, nil
}

func (s *Service) CloseInpatientMDT(
	ctx context.Context, req *mra.CloseInpatientMDTReq,
) (*mra.CloseInpatientMDTResp, error) {
	if req == nil {
		return nil, errno.ErrInvalidParam.WithMsg("invalid MDT close request")
	}
	followups := cleanList(req.GetFollowupItems())
	if !validText(req.RecordId, 64) ||
		!validText(req.CommonOpinion, 8000) ||
		len(followups) != len(req.GetFollowupItems()) ||
		!validText(req.Reason, 500) || req.ExpectedVersion <= 0 ||
		!validText(req.RequestId, 128) || !validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid MDT close request")
	}
	current, err := s.clinical.GetInpatientRecord(ctx, req.RecordId)
	if err != nil {
		return nil, err
	}
	if err := s.requireMDTMutation(ctx, current, req.DoctorId); err != nil {
		return nil, err
	}
	data := map[string]any{}
	if err := json.Unmarshal([]byte(current.DataJson), &data); err != nil {
		return nil, errno.ErrInvalidParam.WithMsg("stored MDT data is invalid")
	}
	opinions, _ := data["opinions"].([]any)
	authors := map[string]struct{}{}
	for _, raw := range opinions {
		opinion, _ := raw.(map[string]any)
		if author := stringValue(opinion["author_id"]); author != "" {
			authors[author] = struct{}{}
		}
	}
	if len(authors) < 2 {
		return nil, errno.ErrInvalidParam.WithMsg(
			"at least two independent MDT member opinions are required",
		)
	}
	patch, _ := json.Marshal(map[string]any{
		"common_opinion": strings.TrimSpace(req.CommonOpinion),
		"followup_items": followups, "closed_by": req.DoctorId,
		"closed_at_ms": s.now().UnixMilli(),
	})
	result, err := s.TransitionInpatientRecord(ctx, &mra.TransitionInpatientRecordReq{
		RecordId: req.RecordId, Action: "CLOSE", ExpectedVersion: req.ExpectedVersion,
		Reason: strings.TrimSpace(req.Reason), DataJson: string(patch),
		RequestId: req.RequestId, DoctorId: req.DoctorId,
	})
	if err != nil {
		return nil, err
	}
	return &mra.CloseInpatientMDTResp{
		Base: errno.OkBaseResp(), Mdt: result.Record,
	}, nil
}

func (s *Service) requireMDTMutation(
	ctx context.Context, record *mra.InpatientRecordDTO, doctorID string,
) error {
	if record.ResourceType != "MDT" || record.Status != "IN_PROGRESS" {
		return errno.ErrInvalidParam.WithMsg("MDT is not in progress")
	}
	if err := s.authorizeClinicalActor(ctx, doctorID, "MDT",
		record.EncounterNo, record.WardId, "MDT_MANAGE"); err != nil {
		return err
	}
	data := map[string]any{}
	if err := json.Unmarshal([]byte(record.DataJson), &data); err != nil {
		return errno.ErrInvalidParam.WithMsg("stored MDT data is invalid")
	}
	members, ok := data["member_ids"].([]any)
	if !ok {
		return errno.ErrInvalidParam.WithMsg("stored MDT member list is invalid")
	}
	for _, raw := range members {
		if stringValue(raw) == doctorID {
			return nil
		}
	}
	return errno.ErrInvalidParam.WithMsg(
		"only an assigned MDT member may record or close the discussion",
	)
}

func (s *Service) CreateInpatientSurgery(
	ctx context.Context, req *mra.CreateInpatientSurgeryReq,
) (*mra.CreateInpatientSurgeryResp, error) {
	if req == nil || !validText(req.EncounterNo, 64) ||
		!validText(req.ProcedureName, 500) || !validText(req.Site, 200) ||
		!validText(req.Side, 32) || !validText(req.LeadSurgeonId, 64) ||
		!validText(req.AnesthesiaMethod, 128) ||
		!json.Valid([]byte(req.PreparationJson)) ||
		!validText(req.Reason, 500) ||
		!validText(req.RequestId, 128) || !validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid surgery request")
	}
	priority, err := requestPriority(req.Urgency)
	if err != nil {
		return nil, err
	}
	data, _ := json.Marshal(map[string]any{
		"request_kind": "SURGERY", "procedure_name": req.ProcedureName,
		"site": req.Site, "side": req.Side, "lead_surgeon_id": req.LeadSurgeonId,
		"assistant_ids": cleanList(req.AssistantIds), "anesthesia_method": req.AnesthesiaMethod,
		"urgency": strings.ToUpper(req.Urgency), "planned_at_ms": req.PlannedAtMs,
		"preparation": json.RawMessage(req.PreparationJson), "reason": req.Reason,
	})
	result, err := s.CreateInpatientRecord(ctx, &mra.CreateInpatientRecordReq{
		ResourceType: "CLINICAL_REQUEST", BusinessNo: "SURG_" +
			strings.ReplaceAll(s.id(""), "-", ""), EncounterNo: req.EncounterNo,
		Priority: priority, EffectiveAtMs: s.now().UnixMilli(),
		DataJson: string(data), RequestId: req.RequestId, DoctorId: req.DoctorId,
	})
	if err != nil {
		return nil, err
	}
	return &mra.CreateInpatientSurgeryResp{
		Base: errno.OkBaseResp(), Surgery: result.Record,
	}, nil
}

func (s *Service) TransitionInpatientSurgery(
	ctx context.Context, req *mra.TransitionInpatientSurgeryReq,
) (*mra.TransitionInpatientSurgeryResp, error) {
	if req == nil || !validText(req.RecordId, 64) ||
		!slices.Contains([]string{
			"SCHEDULE", "ADD_ON", "EMERGENCY_INSERT", "PREPARE", "POSTPONE",
			"START", "COMPLETE", "TO_RECOVERY", "RETURN_WARD", "CLOSE", "CANCEL",
		}, req.Action) ||
		!validText(req.Reason, 500) || req.ExpectedVersion <= 0 ||
		(req.DataJson != "" && !json.Valid([]byte(req.DataJson))) ||
		!validText(req.RequestId, 128) || !validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid surgery transition")
	}
	current, err := s.clinical.GetInpatientRecord(ctx, req.RecordId)
	if err != nil {
		return nil, err
	}
	currentData := map[string]any{}
	if err := json.Unmarshal([]byte(current.DataJson), &currentData); err != nil ||
		!strings.EqualFold(stringValue(currentData["request_kind"]), "SURGERY") {
		return nil, errno.ErrInvalidParam.WithMsg("record is not a surgery request")
	}
	patch := map[string]any{}
	if req.DataJson != "" {
		_ = json.Unmarshal([]byte(req.DataJson), &patch)
	}
	now := s.now().UnixMilli()
	switch req.Action {
	case "SCHEDULE":
		if req.PlannedAtMs <= now {
			return nil, errno.ErrInvalidParam.WithMsg("future planned_at_ms is required")
		}
		patch["planned_at_ms"] = req.PlannedAtMs
		patch["slot_kind"] = "NORMAL"
	case "ADD_ON":
		if req.PlannedAtMs <= now ||
			!validText(stringValue(patch["slot_authorized_by"]), 64) ||
			!validText(stringValue(patch["theater_slot"]), 128) {
			return nil, errno.ErrInvalidParam.WithMsg(
				"add-on surgery requires a future slot, theater and authorizing clinician",
			)
		}
		patch["planned_at_ms"] = req.PlannedAtMs
		patch["slot_kind"] = "ADD_ON"
		patch["insertion_reason"] = req.Reason
	case "EMERGENCY_INSERT":
		if req.PlannedAtMs < now-300_000 ||
			!validText(stringValue(patch["slot_authorized_by"]), 64) ||
			!validText(stringValue(patch["theater_slot"]), 128) {
			return nil, errno.ErrInvalidParam.WithMsg(
				"emergency surgery insertion requires a current slot, theater and authorizing clinician",
			)
		}
		patch["planned_at_ms"] = req.PlannedAtMs
		patch["slot_kind"] = "EMERGENCY_INSERT"
		patch["insertion_reason"] = req.Reason
	case "COMPLETE":
		if !validText(stringValue(patch["surgery_summary"]), 8000) ||
			!validText(stringValue(patch["post_op_assessment"]), 4000) {
			return nil, errno.ErrInvalidParam.WithMsg(
				"surgery completion requires summary and post-op assessment",
			)
		}
		anesthesia, ok := jsonObjectValue(patch["anesthesia_summary_json"])
		if !ok || !validText(stringValue(anesthesia["anesthesia_method"]), 128) ||
			!validText(stringValue(anesthesia["provider_id"]), 64) ||
			int64Value(anesthesia["started_at_ms"]) <= 0 ||
			int64Value(anesthesia["ended_at_ms"]) <= int64Value(anesthesia["started_at_ms"]) {
			return nil, errno.ErrInvalidParam.WithMsg(
				"surgery completion requires a complete anesthesia summary",
			)
		}
		patch["anesthesia_summary"] = anesthesia
	case "TO_RECOVERY":
		handoff, ok := jsonObjectValue(patch["recovery_handoff_json"])
		if !ok || !validText(stringValue(handoff["received_by_id"]), 64) ||
			!validText(stringValue(handoff["recovery_location"]), 128) ||
			!validText(stringValue(handoff["assessment"]), 2000) ||
			stringValue(handoff["received_by_id"]) == req.DoctorId {
			return nil, errno.ErrInvalidParam.WithMsg(
				"recovery handoff requires an independent receiver and assessment",
			)
		}
		handoff["handed_off_by"] = req.DoctorId
		patch["recovery_handoff"] = handoff
	case "RETURN_WARD":
		handoff, ok := jsonObjectValue(patch["ward_handoff_json"])
		if !ok || !validText(stringValue(handoff["received_by_id"]), 64) ||
			!validText(stringValue(handoff["ward_id"]), 64) ||
			stringValue(handoff["received_by_id"]) == req.DoctorId {
			return nil, errno.ErrInvalidParam.WithMsg(
				"post-op ward handoff requires an independent receiver and target ward",
			)
		}
		handoff["handed_off_by"] = req.DoctorId
		encoded, _ := json.Marshal(handoff)
		patch["ward_handoff"] = handoff
		patch["ward_handoff_json"] = string(encoded)
	}
	patch["last_action"] = req.Action
	switch req.Action {
	case "POSTPONE", "CANCEL":
		patch["interruption_reason"] = req.Reason
	}
	raw, _ := json.Marshal(patch)
	result, err := s.TransitionInpatientRecord(ctx, &mra.TransitionInpatientRecordReq{
		RecordId: req.RecordId, Action: req.Action, ExpectedVersion: req.ExpectedVersion,
		Reason: req.Reason, DataJson: string(raw),
		SecondaryActorId: req.SecondaryActorId, RequestId: req.RequestId,
		DoctorId: req.DoctorId,
	})
	if err != nil {
		return nil, err
	}
	return &mra.TransitionInpatientSurgeryResp{
		Base: errno.OkBaseResp(), Surgery: result.Record,
	}, nil
}

func (s *Service) CreateInpatientTransfusion(
	ctx context.Context, req *mra.CreateInpatientTransfusionReq,
) (*mra.CreateInpatientTransfusionResp, error) {
	if req == nil || !validText(req.EncounterNo, 64) ||
		!validText(req.BloodType, 32) || !validText(req.ProductType, 64) ||
		req.Quantity < 1 || req.Quantity > 100 ||
		!validText(req.Indication, 2000) ||
		req.ExpectedDueAtMs <= s.now().UnixMilli() ||
		!validText(req.RequestId, 128) || !validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid transfusion request")
	}
	priority, err := requestPriority(req.Urgency)
	if err != nil {
		return nil, err
	}
	data, _ := json.Marshal(map[string]any{
		"request_kind": "TRANSFUSION", "blood_type": req.BloodType,
		"product_type": req.ProductType, "quantity": req.Quantity,
		"crossmatch_required": req.CrossmatchRequired, "indication": req.Indication,
		"urgency": strings.ToUpper(req.Urgency), "expected_due_at_ms": req.ExpectedDueAtMs,
	})
	result, err := s.CreateInpatientRecord(ctx, &mra.CreateInpatientRecordReq{
		ResourceType: "CLINICAL_REQUEST", BusinessNo: "TRANS_" +
			strings.ReplaceAll(s.id(""), "-", ""), EncounterNo: req.EncounterNo,
		Priority: priority, EffectiveAtMs: s.now().UnixMilli(),
		DataJson: string(data), RequestId: req.RequestId, DoctorId: req.DoctorId,
	})
	if err != nil {
		return nil, err
	}
	return &mra.CreateInpatientTransfusionResp{
		Base: errno.OkBaseResp(), Transfusion: result.Record,
	}, nil
}

func (s *Service) TransitionInpatientTransfusion(
	ctx context.Context, req *mra.TransitionInpatientTransfusionReq,
) (*mra.TransitionInpatientTransfusionResp, error) {
	if req == nil || !validText(req.RecordId, 64) ||
		!slices.Contains([]string{
			"CROSSMATCH", "ISSUE", "START", "RETURN", "COMPLETE", "REACTION",
			"DISCARD", "CANCEL",
		}, req.Action) ||
		!validText(req.Reason, 500) || req.ExpectedVersion <= 0 ||
		(req.DataJson != "" && !json.Valid([]byte(req.DataJson))) ||
		!validText(req.RequestId, 128) || !validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid transfusion transition")
	}
	current, err := s.clinical.GetInpatientRecord(ctx, req.RecordId)
	if err != nil {
		return nil, err
	}
	currentData := map[string]any{}
	if err := json.Unmarshal([]byte(current.DataJson), &currentData); err != nil ||
		!strings.EqualFold(stringValue(currentData["request_kind"]), "TRANSFUSION") {
		return nil, errno.ErrInvalidParam.WithMsg("record is not a transfusion request")
	}
	patch := map[string]any{}
	if req.DataJson != "" {
		_ = json.Unmarshal([]byte(req.DataJson), &patch)
	}
	if req.BloodBagNo != "" {
		patch["blood_bag_no"] = req.BloodBagNo
	}
	if req.Quantity > 0 {
		patch["issued_quantity"] = req.Quantity
	}
	switch req.Action {
	case "CROSSMATCH":
		if !validText(stringValue(patch["crossmatch_result"]), 64) {
			return nil, errno.ErrInvalidParam.WithMsg("crossmatch_result is required")
		}
	case "ISSUE":
		if !validText(req.BloodBagNo, 128) ||
			!validText(stringValue(patch["product_expiry"]), 64) {
			return nil, errno.ErrInvalidParam.WithMsg("blood bag and expiry are required")
		}
	case "COMPLETE":
		if !validText(stringValue(patch["infusion_result"]), 500) {
			return nil, errno.ErrInvalidParam.WithMsg("infusion_result is required")
		}
	case "REACTION":
		if !validText(stringValue(patch["reaction_description"]), 4000) ||
			!validText(stringValue(patch["reaction_action"]), 2000) {
			return nil, errno.ErrInvalidParam.WithMsg(
				"reaction description and immediate action are required",
			)
		}
	case "DISCARD":
		if !validText(stringValue(patch["disposition"]), 500) ||
			float64Value(patch["returned_or_wasted_volume_ml"]) <= 0 {
			return nil, errno.ErrInvalidParam.WithMsg(
				"discard requires disposition and a positive blood volume",
			)
		}
	}
	patch["last_action"] = req.Action
	raw, _ := json.Marshal(patch)
	result, err := s.TransitionInpatientRecord(ctx, &mra.TransitionInpatientRecordReq{
		RecordId: req.RecordId, Action: req.Action, ExpectedVersion: req.ExpectedVersion,
		Reason: req.Reason, DataJson: string(raw),
		SecondaryActorId: req.SecondaryActorId, RequestId: req.RequestId,
		DoctorId: req.DoctorId,
	})
	if err != nil {
		return nil, err
	}
	return &mra.TransitionInpatientTransfusionResp{
		Base: errno.OkBaseResp(), Transfusion: result.Record,
	}, nil
}

func (s *Service) AppendInpatientTransfusionProcess(
	ctx context.Context, req *mra.AppendInpatientTransfusionProcessReq,
) (*mra.AppendInpatientTransfusionProcessResp, error) {
	if req == nil || !validText(req.RecordId, 64) ||
		req.ObservedAtMs <= 0 || req.ObservedAtMs > s.now().UnixMilli()+300_000 ||
		req.InfusionRateMlMin <= 0 || req.InfusionRateMlMin > 2000 ||
		req.RemainingVolumeMl < 0 || req.RemainingVolumeMl > 10_000 ||
		!validText(req.Content, 1000) ||
		!validText(req.RequestId, 128) || !validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg(
			"invalid transfusion process observation",
		)
	}
	vitalSigns := map[string]any{}
	if err := json.Unmarshal([]byte(req.VitalSignsJson), &vitalSigns); err != nil ||
		len(vitalSigns) == 0 {
		return nil, errno.ErrInvalidParam.WithMsg(
			"transfusion vital signs must be a non-empty JSON object",
		)
	}
	current, err := s.clinical.GetInpatientRecord(ctx, req.RecordId)
	if err != nil {
		return nil, err
	}
	if err := s.authorizeClinicalActor(ctx, req.DoctorId, current.ResourceType,
		current.EncounterNo, current.WardId, "TRANSFUSION_MANAGE"); err != nil {
		return nil, err
	}
	if s.transfusionProcess == nil {
		return nil, errno.ErrNotFound.WithMsg(
			"transfusion process storage is not configured",
		)
	}
	record, err := s.transfusionProcess.AppendInpatientTransfusionProcess(
		ctx, req.RecordId, req.ObservedAtMs, req.InfusionRateMlMin,
		req.RemainingVolumeMl, req.VitalSignsJson, strings.TrimSpace(req.Content),
		req.ExpectedVersion, req.DoctorId, req.RequestId,
	)
	if err != nil {
		return nil, err
	}
	return &mra.AppendInpatientTransfusionProcessResp{
		Base: errno.OkBaseResp(), Transfusion: record,
	}, nil
}

func (s *Service) RunConsultationEscalationOnce(ctx context.Context) (bool, error) {
	if s.consultations == nil {
		return false, nil
	}
	return s.consultations.EscalateOverdueConsultationsOnce(ctx)
}
