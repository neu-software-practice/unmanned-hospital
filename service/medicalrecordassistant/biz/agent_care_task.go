package biz

import (
	"context"
	"encoding/json"
	"strings"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type AgentCareTaskInput struct {
	OrderRecordID   string
	OrderVersion    int64
	AssignedStaffID string
	WardID          string
	NurseStationID  string
	AuthorizationID string
	RequestID       string
}

type AgentCareScope struct {
	WardID          string
	NurseStationID  string
	AssignedStaffID string
	Limit           int
}

type AgentEligibleCareOrder struct {
	RecordID       string `json:"record_id"`
	Version        int64  `json:"version"`
	EncounterNo    string `json:"encounter_no"`
	PatientID      string `json:"patient_id"`
	WardID         string `json:"ward_id"`
	NurseStationID string `json:"nurse_station_id"`
	Title          string `json:"title"`
	Requirements   string `json:"requirements"`
	Priority       string `json:"priority"`
}

func (s *Service) ListEligibleAgentCareOrders(
	ctx context.Context, scope AgentCareScope,
) ([]AgentEligibleCareOrder, error) {
	if s.orderTaskPlanner == nil || s.encounters == nil ||
		s.facilities == nil || s.organization == nil ||
		!validText(scope.WardID, 64) || !validText(scope.NurseStationID, 64) ||
		!validText(scope.AssignedStaffID, 64) {
		return nil, errno.ErrInvalidParam
	}
	orders, err := s.orderTaskPlanner.ListInpatientOrdersForTaskPlanning(ctx)
	if err != nil {
		return nil, err
	}
	existing, err := s.organization.ListNursingTasks(
		ctx, "", scope.WardID, scope.NurseStationID, "",
		"", "ORDER_EXECUTION", 100, 0,
	)
	if err != nil {
		return nil, err
	}
	existingSources := make(map[string]struct{}, len(existing))
	for _, task := range existing {
		if task.SourceType == "INPATIENT_ORDER" && task.SourceId != "" {
			existingSources[task.SourceId] = struct{}{}
		}
	}
	limit := scope.Limit
	if limit <= 0 || limit > 100 {
		limit = 100
	}
	out := make([]AgentEligibleCareOrder, 0, limit)
	nowMS := s.now().UnixMilli()
	for _, order := range orders {
		if len(out) >= limit {
			break
		}
		if order == nil || !validText(order.RecordId, 64) ||
			(order.ResourceType != "ORDER" && order.ResourceType != "MEDICATION_ORDER") ||
			(order.Status != "SUBMITTED" && order.Status != "EXECUTING") {
			continue
		}
		if _, exists := existingSources[order.RecordId]; exists {
			continue
		}
		data := map[string]any{}
		if err := json.Unmarshal([]byte(order.DataJson), &data); err != nil {
			continue
		}
		interval := orderTaskIntervalMinutes(data)
		if interval <= 0 || interval > 7*24*60 {
			continue
		}
		encounter, getErr := s.encounters.GetEncounter(ctx, order.EncounterNo)
		if getErr != nil || encounter == nil || encounter.WardId != scope.WardID ||
			(encounter.Status != "IN_HOSPITAL" && encounter.Status != "ADMITTED") {
			continue
		}
		bed, getErr := s.facilities.GetBed(ctx, encounter.BedId)
		if getErr != nil || bed == nil || bed.WardId != scope.WardID ||
			bed.NurseStationId != scope.NurseStationID {
			continue
		}
		allowed, _, _, authErr := s.organization.GetStaffAuthorization(
			ctx, scope.AssignedStaffID, "NURSE", scope.WardID,
			"NURSING_TASK_EXECUTE", nowMS,
		)
		if authErr != nil || !allowed {
			continue
		}
		out = append(out, AgentEligibleCareOrder{
			RecordID: order.RecordId, Version: order.Version,
			EncounterNo: encounter.EncounterNo, PatientID: encounter.PatientId,
			WardID: encounter.WardId, NurseStationID: bed.NurseStationId,
			Title:        agentCareTaskTitle(order.ResourceType),
			Requirements: strings.TrimSpace(order.BusinessNo),
			Priority:     agentCareTaskPriority(order.Priority),
		})
	}
	return out, nil
}

func (s *Service) CreateAgentCareTask(
	ctx context.Context, input AgentCareTaskInput,
) (*mra.NursingTaskDTO, error) {
	if s.orderTaskPlanner == nil || s.encounters == nil ||
		s.facilities == nil || s.organization == nil ||
		!validText(input.OrderRecordID, 64) || input.OrderVersion <= 0 ||
		!validText(input.AssignedStaffID, 64) || !validText(input.WardID, 64) ||
		!validText(input.NurseStationID, 64) || !validText(input.AuthorizationID, 64) ||
		!validText(input.RequestID, 128) {
		return nil, errno.ErrInvalidParam
	}
	orders, err := s.orderTaskPlanner.ListInpatientOrdersForTaskPlanning(ctx)
	if err != nil {
		return nil, err
	}
	var order *mra.InpatientRecordDTO
	for _, candidate := range orders {
		if candidate != nil && candidate.RecordId == input.OrderRecordID {
			order = candidate
			break
		}
	}
	if order == nil {
		return nil, errno.ErrNotFound
	}
	if order.Version != input.OrderVersion {
		return nil, errno.ErrSessionBusy.WithMsg("inpatient order version conflict")
	}
	if order.Status != "SUBMITTED" && order.Status != "EXECUTING" {
		return nil, errno.ErrInvalidParam.WithMsg("inpatient order is not executable")
	}
	if order.ResourceType != "ORDER" && order.ResourceType != "MEDICATION_ORDER" {
		return nil, errno.ErrInvalidParam.WithMsg("unsupported order type")
	}
	encounter, err := s.encounters.GetEncounter(ctx, order.EncounterNo)
	if err != nil {
		return nil, err
	}
	if encounter == nil || encounter.WardId != input.WardID ||
		(encounter.Status != "IN_HOSPITAL" && encounter.Status != "ADMITTED") {
		return nil, errno.ErrInvalidParam.WithMsg("order is outside authorized active ward")
	}
	bed, err := s.facilities.GetBed(ctx, encounter.BedId)
	if err != nil {
		return nil, err
	}
	if bed == nil || bed.WardId != input.WardID ||
		bed.NurseStationId != input.NurseStationID {
		return nil, errno.ErrInvalidParam.WithMsg("order is outside authorized nurse station")
	}
	if err := s.authorizeStaff(
		ctx, input.AssignedStaffID, "NURSE", input.WardID,
		"NURSING_TASK_EXECUTE",
	); err != nil {
		return nil, err
	}
	data := map[string]any{}
	if err := json.Unmarshal([]byte(order.DataJson), &data); err != nil {
		return nil, errno.ErrInvalidParam.WithMsg("order schedule data is invalid")
	}
	intervalMinutes := orderTaskIntervalMinutes(data)
	if intervalMinutes <= 0 || intervalMinutes > 7*24*60 {
		return nil, errno.ErrInvalidParam.WithMsg("order has no supported execution interval")
	}
	token := recordDedupeKey(
		"AGENT_CARE_TASK", input.AuthorizationID, order.RecordId,
		formatInt64(order.Version), input.AssignedStaffID,
	)
	taskID := "NTASK_AGT_" + token[:32]
	actorID := "AGENT:" + input.AuthorizationID
	if existing, getErr := s.organization.GetNursingTask(ctx, taskID); getErr == nil {
		if existing.SourceType != "INPATIENT_ORDER" || existing.SourceId != order.RecordId ||
			existing.SourceVersion != order.Version ||
			existing.AssignedStaffId != input.AssignedStaffID {
			return nil, errno.ErrSessionBusy.WithMsg("agent care task idempotency conflict")
		}
		return existing, nil
	} else if errno.CodeOf(getErr) != errno.ErrNotFound.Code {
		return nil, getErr
	}
	intervalMS := intervalMinutes * 60 * 1000
	base := order.EffectiveAtMs
	if base <= 0 {
		base = order.CreatedAtMs
	}
	if base <= 0 {
		return nil, errno.ErrInvalidParam.WithMsg("order has no effective time")
	}
	nowMS := s.now().UnixMilli()
	if nowMS < base {
		nowMS = base
	}
	slot := base + ((nowMS-base)/intervalMS)*intervalMS
	created, err := s.organization.CreateNursingTask(ctx, &mra.NursingTaskDTO{
		TaskId: taskID, EncounterNo: encounter.EncounterNo,
		PatientId: encounter.PatientId, WardId: encounter.WardId,
		NurseStationId: input.NurseStationID, TaskType: "ORDER_EXECUTION",
		Title:        agentCareTaskTitle(order.ResourceType),
		Requirements: strings.TrimSpace(order.BusinessNo),
		Priority:     agentCareTaskPriority(order.Priority),
		PlannedAtMs:  slot, DueAtMs: slot + intervalMS/2,
		AssignedStaffId: input.AssignedStaffID, Status: "PENDING",
		DoubleCheckRequired: order.Priority == "EMERGENT" ||
			order.Priority == "RESCUE",
		Version: 1, SourceType: "INPATIENT_ORDER", SourceId: order.RecordId,
		SourceVersion: order.Version,
	}, actorID, input.RequestID)
	if err != nil {
		return nil, err
	}
	readback, err := s.organization.GetNursingTask(ctx, taskID)
	if err != nil {
		return nil, err
	}
	if readback == nil || readback.TaskId != created.TaskId ||
		readback.EncounterNo != encounter.EncounterNo ||
		readback.AssignedStaffId != input.AssignedStaffID ||
		readback.SourceId != order.RecordId ||
		readback.SourceVersion != order.Version {
		return nil, errno.ErrSessionBusy.WithMsg("nursing task readback does not match committed request")
	}
	return readback, nil
}

func agentCareTaskTitle(resourceType string) string {
	if resourceType == "MEDICATION_ORDER" {
		return "执行药品医嘱"
	}
	return "执行医嘱"
}

func agentCareTaskPriority(priority string) string {
	switch priority {
	case "URGENT", "EMERGENT", "RESCUE":
		return "URGENT"
	default:
		return "NORMAL"
	}
}
