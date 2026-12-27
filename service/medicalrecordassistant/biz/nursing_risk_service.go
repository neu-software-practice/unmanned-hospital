package biz

import (
	"context"
	"encoding/json"
	"math"
	"slices"
	"strconv"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

var riskScaleTypes = []string{
	"ADL", "BRADEN", "MORSE", "VTE", "PAIN", "NUTRITION", "CONSCIOUSNESS",
	"SWALLOW", "RESTRAINT", "UNPLANNED_EXTUBATION",
}

func (s *Service) CalculateInpatientRiskScale(
	ctx context.Context, req *mra.CalculateInpatientRiskScaleReq,
) (*mra.CalculateInpatientRiskScaleResp, error) {
	if req == nil || !validText(req.EncounterNo, 64) ||
		!slices.Contains(riskScaleTypes, req.ScaleType) ||
		!validText(req.ScaleVersion, 64) ||
		!json.Valid([]byte(req.AnswersJson)) ||
		req.MeasuredAtMs <= 0 || req.MeasuredAtMs > s.now().UnixMilli()+300_000 ||
		!validText(req.RequestId, 128) || !validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid risk scale request")
	}
	answers := map[string]any{}
	if err := json.Unmarshal([]byte(req.AnswersJson), &answers); err != nil ||
		len(answers) == 0 {
		return nil, errno.ErrInvalidParam.WithMsg("risk answers must be a non-empty JSON object")
	}
	evaluation, err := s.evaluateRiskScale(
		ctx, req.ScaleType, req.ScaleVersion, answers,
	)
	if err != nil {
		return nil, err
	}
	total, risk := evaluation.total, evaluation.riskLevel
	encounter, err := s.encounters.GetEncounter(ctx, req.EncounterNo)
	if err != nil {
		return nil, err
	}
	reassessmentDue := s.now().UnixMilli() + evaluation.intervalMillis
	data, _ := json.Marshal(map[string]any{
		"scale_type": req.ScaleType, "scale_version": req.ScaleVersion,
		"scale_rule_id":   evaluation.ruleID,
		"scale_rule_hash": evaluation.ruleHash,
		"answers":         answers, "server_total_score": total, "risk_level": risk,
		"reassessment_due_at_ms": reassessmentDue,
	})
	observation, err := s.RecordInpatientObservation(ctx, &mra.RecordInpatientObservationReq{
		EncounterNo: req.EncounterNo, Category: "SCREEN", Code: "RISK:" + req.ScaleType,
		NumericValue: float64(total), HasNumericValue: true, Unit: "score",
		MeasuredAtMs: req.MeasuredAtMs,
		Abnormal:     risk == "HIGH" || risk == "CRITICAL", RiskLevel: risk,
		DataJson: string(data), RequestId: req.RequestId, DoctorId: req.DoctorId,
	})
	if err != nil {
		return nil, err
	}
	taskIDs := []string{}
	if risk == "HIGH" || risk == "CRITICAL" || risk == "MODERATE" {
		bed, bedErr := s.facilities.GetBed(ctx, encounter.BedId)
		if bedErr == nil && bed.NurseStationId != "" {
			specs := []struct {
				taskType string
				title    string
				due      int64
			}{
				{"RISK_REASSESSMENT", "风险量表复评", reassessmentDue},
			}
			if risk == "HIGH" || risk == "CRITICAL" {
				specs = append(specs, struct {
					taskType string
					title    string
					due      int64
				}{"RISK_PREVENTION", "落实风险预防措施", s.now().UnixMilli() + 30*60*1000})
			}
			for _, spec := range specs {
				task, taskErr := s.organization.CreateNursingTask(ctx, &mra.NursingTaskDTO{
					TaskId: s.id("NTASK_"), EncounterNo: req.EncounterNo,
					PatientId: encounter.PatientId, WardId: encounter.WardId,
					NurseStationId: bed.NurseStationId, TaskType: spec.taskType,
					Title: spec.title, Requirements: req.ScaleType + " " + risk,
					Priority: "URGENT", PlannedAtMs: s.now().UnixMilli(), DueAtMs: spec.due,
					Status: "PENDING", Version: 1,
				}, req.DoctorId, recordDedupeKey("RISK_TASK",
					observation.Observation.ObservationId, spec.taskType))
				if taskErr != nil {
					return nil, taskErr
				}
				taskIDs = append(taskIDs, task.TaskId)
			}
		}
	}
	return &mra.CalculateInpatientRiskScaleResp{
		Base: errno.OkBaseResp(), Observation: observation.Observation,
		TotalScore: strconvItoa(total), RiskLevel: risk, TaskIds: taskIDs,
	}, nil
}

func riskScaleTotal(scale string, answers map[string]any) (int, error) {
	total := 0
	for _, raw := range answers {
		number, ok := raw.(float64)
		if !ok || number != math.Trunc(number) {
			return 0, errno.ErrInvalidParam.WithMsg("risk answers must contain integer scores")
		}
		total += int(number)
	}
	switch scale {
	case "BRADEN":
		for _, raw := range answers {
			value := int(raw.(float64))
			if value < 1 || value > 4 {
				return 0, errno.ErrInvalidParam.WithMsg("Braden item score must be 1..4")
			}
		}
	case "PAIN":
		if total < 0 || total > 10 || len(answers) > 1 {
			return 0, errno.ErrInvalidParam.WithMsg("pain score must be 0..10")
		}
	case "ADL":
		if total < 0 || total > 100 {
			return 0, errno.ErrInvalidParam.WithMsg("ADL score must be 0..100")
		}
	case "CONSCIOUSNESS":
		if total < 3 || total > 15 {
			return 0, errno.ErrInvalidParam.WithMsg("consciousness score must be 3..15")
		}
	}
	return total, nil
}

func riskScaleLevel(scale string, score int) string {
	switch scale {
	case "BRADEN":
		switch {
		case score <= 9:
			return "CRITICAL"
		case score <= 11:
			return "HIGH"
		case score <= 15:
			return "MODERATE"
		default:
			return "LOW"
		}
	case "MORSE":
		switch {
		case score >= 50:
			return "CRITICAL"
		case score >= 45:
			return "HIGH"
		case score >= 25:
			return "MODERATE"
		default:
			return "LOW"
		}
	case "ADL":
		switch {
		case score <= 20:
			return "CRITICAL"
		case score <= 40:
			return "HIGH"
		case score <= 60:
			return "MODERATE"
		default:
			return "LOW"
		}
	case "PAIN":
		switch {
		case score >= 9:
			return "CRITICAL"
		case score >= 7:
			return "HIGH"
		case score >= 4:
			return "MODERATE"
		default:
			return "LOW"
		}
	case "CONSCIOUSNESS":
		switch {
		case score <= 8:
			return "CRITICAL"
		case score <= 12:
			return "HIGH"
		default:
			return "LOW"
		}
	default:
		switch {
		case score >= 7:
			return "CRITICAL"
		case score >= 5:
			return "HIGH"
		case score >= 3:
			return "MODERATE"
		default:
			return "LOW"
		}
	}
}

func strconvItoa(value int) string {
	return strconv.Itoa(value)
}

func (s *Service) PlaceInpatientCareDevice(
	ctx context.Context, req *mra.PlaceInpatientCareDeviceReq,
) (*mra.PlaceInpatientCareDeviceResp, error) {
	if req == nil || !validText(req.EncounterNo, 64) ||
		!slices.Contains([]string{
			"CONSTRAINT", "URINARY_CATHETER", "CVC", "DRAIN",
			"NC_TUBE", "GASTRIC_TUBE", "OTHER_TUBE",
		}, req.DeviceType) ||
		!validText(req.DeviceIdentifier, 128) ||
		req.PlacedAtMs <= 0 || req.PlacedAtMs > s.now().UnixMilli()+300_000 ||
		!json.Valid([]byte(req.DataJson)) ||
		!validText(req.RequestId, 128) || !validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid care device")
	}
	encounter, err := s.encounters.GetEncounter(ctx, req.EncounterNo)
	if err != nil {
		return nil, err
	}
	if err := s.authorizeClinicalActor(ctx, req.DoctorId, "OBSERVATION",
		req.EncounterNo, encounter.WardId, "CARE_DEVICE_MANAGE"); err != nil {
		return nil, err
	}
	now := s.now().UnixMilli()
	reviewDue := req.ReviewDueAtMs
	if reviewDue <= 0 {
		reviewDue = now + 24*60*60*1000
	}
	if reviewDue <= req.PlacedAtMs || reviewDue > now+72*60*60*1000 {
		return nil, errno.ErrInvalidParam.WithMsg("device review due time is invalid")
	}
	device, taskID, err := s.careDevices.PlaceInpatientCareDevice(ctx,
		&mra.InpatientCareDeviceDTO{
			DeviceId: s.id("DEV_"), EncounterNo: req.EncounterNo,
			PatientId: encounter.PatientId, WardId: encounter.WardId,
			DeviceType: req.DeviceType, DeviceIdentifier: req.DeviceIdentifier,
			Status: "ACTIVE", PlacedAtMs: req.PlacedAtMs, PlacedBy: req.DoctorId,
			ReviewDueAtMs: reviewDue, DataJson: req.DataJson, Version: 1,
		}, s.id("NTASK_"), req.DoctorId, req.RequestId)
	if err != nil {
		return nil, err
	}
	return &mra.PlaceInpatientCareDeviceResp{
		Base: errno.OkBaseResp(), Device: device, TaskId: taskID,
	}, nil
}

func (s *Service) ReviewInpatientCareDevice(
	ctx context.Context, req *mra.ReviewInpatientCareDeviceReq,
) (*mra.ReviewInpatientCareDeviceResp, error) {
	if req == nil || !validText(req.DeviceId, 64) ||
		req.ExpectedVersion <= 0 || req.NextReviewDueAtMs <= s.now().UnixMilli() ||
		req.NextReviewDueAtMs > s.now().UnixMilli()+72*60*60*1000 ||
		!json.Valid([]byte(req.DataJson)) ||
		!validText(req.Reason, 500) || !validText(req.RequestId, 128) ||
		!validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid device review")
	}
	current, err := s.careDevices.GetInpatientCareDevice(ctx, req.DeviceId)
	if err != nil {
		return nil, err
	}
	if err := s.authorizeClinicalActor(ctx, req.DoctorId, "OBSERVATION",
		current.EncounterNo, current.WardId, "CARE_DEVICE_MANAGE"); err != nil {
		return nil, err
	}
	device, taskID, err := s.careDevices.ReviewInpatientCareDevice(ctx, req.DeviceId,
		req.ExpectedVersion, req.NextReviewDueAtMs, req.DataJson, req.Reason,
		req.DoctorId, req.RequestId, s.id("NTASK_"))
	if err != nil {
		return nil, err
	}
	return &mra.ReviewInpatientCareDeviceResp{
		Base: errno.OkBaseResp(), Device: device, TaskId: taskID,
	}, nil
}

func (s *Service) RemoveInpatientCareDevice(
	ctx context.Context, req *mra.RemoveInpatientCareDeviceReq,
) (*mra.RemoveInpatientCareDeviceResp, error) {
	if req == nil || !validText(req.DeviceId, 64) ||
		req.ExpectedVersion <= 0 || !validText(req.Reason, 500) ||
		!json.Valid([]byte(req.DataJson)) ||
		!validText(req.RequestId, 128) || !validText(req.DoctorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid device removal")
	}
	current, err := s.careDevices.GetInpatientCareDevice(ctx, req.DeviceId)
	if err != nil {
		return nil, err
	}
	if err := s.authorizeClinicalActor(ctx, req.DoctorId, "OBSERVATION",
		current.EncounterNo, current.WardId, "CARE_DEVICE_MANAGE"); err != nil {
		return nil, err
	}
	device, err := s.careDevices.RemoveInpatientCareDevice(ctx, req.DeviceId,
		req.ExpectedVersion, req.Reason, req.DataJson, req.DoctorId, req.RequestId)
	if err != nil {
		return nil, err
	}
	return &mra.RemoveInpatientCareDeviceResp{
		Base: errno.OkBaseResp(), Device: device,
	}, nil
}

func (s *Service) ListInpatientCareDevices(
	ctx context.Context, req *mra.ListInpatientCareDevicesReq,
) (*mra.ListInpatientCareDevicesResp, error) {
	if req == nil || !validText(req.EncounterNo, 64) ||
		!validText(req.DoctorId, 64) || req.Offset < 0 ||
		(req.Status != "" && !slices.Contains([]string{"ACTIVE", "REMOVED"}, req.Status)) ||
		(req.DeviceType != "" && !slices.Contains([]string{
			"CONSTRAINT", "URINARY_CATHETER", "CVC", "DRAIN",
			"NC_TUBE", "GASTRIC_TUBE", "OTHER_TUBE",
		}, req.DeviceType)) {
		return nil, errno.ErrInvalidParam
	}
	encounter, err := s.encounters.GetEncounter(ctx, req.EncounterNo)
	if err != nil {
		return nil, err
	}
	if err := s.authorizeClinicalActor(ctx, req.DoctorId, "OBSERVATION",
		req.EncounterNo, encounter.WardId, "CARE_DEVICE_VIEW"); err != nil {
		return nil, err
	}
	items, err := s.careDevices.ListInpatientCareDevices(ctx, req.EncounterNo,
		req.Status, req.DeviceType, normalizedLimit(req.Limit), req.Offset)
	if err != nil {
		return nil, err
	}
	return &mra.ListInpatientCareDevicesResp{
		Base: errno.OkBaseResp(), Devices: items,
	}, nil
}
