package biz

import (
	"context"
	"encoding/json"
	"strings"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

func (s *Service) RunInpatientOrderTaskPlanningOnce(ctx context.Context) (bool, error) {
	if s.orderTaskPlanner == nil || s.facilities == nil || s.organization == nil {
		return false, nil
	}
	orders, err := s.orderTaskPlanner.ListInpatientOrdersForTaskPlanning(ctx)
	if err != nil {
		return false, err
	}
	now := s.now().UnixMilli()
	createdAny := false
	for _, order := range orders {
		data := map[string]any{}
		if err := json.Unmarshal([]byte(order.DataJson), &data); err != nil {
			continue
		}
		intervalMinutes := orderTaskIntervalMinutes(data)
		if intervalMinutes <= 0 || intervalMinutes > 7*24*60 {
			continue
		}
		base := order.EffectiveAtMs
		if base <= 0 {
			base = order.CreatedAtMs
		}
		if base <= 0 || now < base {
			continue
		}
		interval := intervalMinutes * 60 * 1000
		slot := base + ((now-base)/interval)*interval
		token := recordDedupeKey("ORDER_TASK", order.RecordId, formatInt64(slot))
		taskID := "NTASK_SCH_" + token[:32]
		if _, err := s.organization.GetNursingTask(ctx, taskID); err == nil {
			continue
		} else if errno.CodeOf(err) != errno.ErrNotFound.Code {
			return createdAny, err
		}
		encounter, err := s.encounters.GetEncounter(ctx, order.EncounterNo)
		if err != nil {
			continue
		}
		bed, err := s.facilities.GetBed(ctx, encounter.BedId)
		if err != nil || bed.NurseStationId == "" {
			continue
		}
		priority := "NORMAL"
		if order.Priority == "URGENT" || order.Priority == "EMERGENT" ||
			order.Priority == "RESCUE" {
			priority = "URGENT"
		}
		title := "执行医嘱"
		if order.ResourceType == "MEDICATION_ORDER" {
			title = "执行药品医嘱"
		}
		_, err = s.organization.CreateNursingTask(ctx, &mra.NursingTaskDTO{
			TaskId: taskID, EncounterNo: encounter.EncounterNo,
			PatientId: encounter.PatientId, WardId: encounter.WardId,
			NurseStationId: bed.NurseStationId, TaskType: "ORDER_EXECUTION",
			Title: title, Requirements: strings.TrimSpace(order.BusinessNo),
			Priority: priority, PlannedAtMs: slot,
			DueAtMs: slot + interval/2, Status: "PENDING",
			DoubleCheckRequired: order.Priority == "EMERGENT" ||
				order.Priority == "RESCUE",
			Version: 1, SourceType: "INPATIENT_ORDER",
			SourceId: order.RecordId, SourceVersion: order.Version,
		}, "ORDER_SCHEDULER", token)
		if err != nil {
			if errno.CodeOf(err) == errno.ErrSessionBusy.Code {
				continue
			}
			return createdAny, err
		}
		createdAny = true
	}
	return createdAny, nil
}

func orderTaskIntervalMinutes(data map[string]any) int64 {
	if minutes := int64Value(data["interval_minutes"]); minutes > 0 {
		return minutes
	}
	frequency := strings.ToUpper(strings.TrimSpace(stringValue(data["frequency"])))
	frequency = strings.NewReplacer(
		" ", "", "-", "", "_", "",
	).Replace(frequency)
	switch frequency {
	case "QD", "Q24H", "DAILY", "ONCE DAILY", "每日1次", "每日一次":
		return 24 * 60
	case "BID", "Q12H", "每日2次", "每日两次":
		return 12 * 60
	case "TID", "Q8H", "每日3次", "每日三次":
		return 8 * 60
	case "QID", "Q6H", "每日4次", "每日四次":
		return 6 * 60
	case "Q4H":
		return 4 * 60
	case "Q2H":
		return 2 * 60
	case "QH", "EVERYHOUR", "每小时":
		return 60
	case "QOD", "隔日", "隔日1次":
		return 48 * 60
	case "WEEKLY", "每周", "每周1次":
		return 7 * 24 * 60
	default:
		return 0
	}
}

func formatInt64(value int64) string {
	const digits = "0123456789"
	if value == 0 {
		return "0"
	}
	var buffer [20]byte
	index := len(buffer)
	for value > 0 {
		index--
		buffer[index] = digits[value%10]
		value /= 10
	}
	return string(buffer[index:])
}
