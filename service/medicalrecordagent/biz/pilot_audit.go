package biz

import (
	"context"
	"sort"
)

type PilotAuditFilter struct {
	GovernanceID string
	HospitalID   string
	WardID       string
	CapabilityID string
	FromMS       int64
	ToMS         int64
	SampleSize   int
}

type PilotAuditTask struct {
	TaskID               string     `json:"task_id"`
	Kind                 string     `json:"kind"`
	State                string     `json:"state"`
	AuthorizationID      string     `json:"authorization_id"`
	AuthorizationVersion int64      `json:"authorization_version"`
	PlanHash             string     `json:"plan_hash"`
	GovernanceID         string     `json:"governance_id"`
	GovernanceVersion    int64      `json:"governance_version"`
	ResultStatus         string     `json:"result_status"`
	ErrorCode            string     `json:"error_code"`
	Steps                []TaskStep `json:"steps"`
	Result               Result     `json:"result"`
	CreatedAtMS          int64      `json:"created_at_ms"`
	UpdatedAtMS          int64      `json:"updated_at_ms"`
}

type PilotAuditExport struct {
	ExportID         string           `json:"export_id"`
	GeneratedAtMS    int64            `json:"generated_at_ms"`
	Filter           PilotAuditFilter `json:"filter"`
	Tasks            []PilotAuditTask `json:"tasks"`
	SampledTaskIDs   []string         `json:"sampled_task_ids"`
	WritesAuthorized bool             `json:"writes_authorized"`
}

func (s *Service) ExportPilotAudit(
	ctx context.Context, actor Actor, filter PilotAuditFilter,
) (*PilotAuditExport, error) {
	if s.store == nil || actor.Role != "ADMIN" ||
		!validAgentText(actor.ID, 128) ||
		!validAgentText(filter.GovernanceID, 64) ||
		!validAgentText(filter.HospitalID, 64) ||
		!validAgentText(filter.WardID, 64) ||
		!validAgentText(filter.CapabilityID, 128) ||
		filter.FromMS <= 0 || filter.ToMS <= filter.FromMS ||
		filter.SampleSize < 0 || filter.SampleSize > 100 {
		return nil, ErrForbidden
	}
	states := []string{
		TaskStateCreated, TaskStateRunning, TaskStateWaitingReview,
		TaskStateWaitingHuman, TaskStateCompleted, TaskStateFailed,
		TaskStateCancelled, TaskStateHumanTakeover,
	}
	out := make([]PilotAuditTask, 0)
	seen := map[string]struct{}{}
	for _, state := range states {
		for offset := 0; offset < 1000; offset += 100 {
			tasks, err := s.store.ListTasks(ctx, TaskFilter{
				State: state, Limit: 100, Offset: offset,
			})
			if err != nil {
				return nil, err
			}
			for _, task := range tasks {
				if !pilotAuditTaskMatches(task, filter) {
					continue
				}
				if _, duplicate := seen[task.TaskID]; duplicate {
					continue
				}
				seen[task.TaskID] = struct{}{}
				out = append(out, pilotAuditTask(task))
			}
			if len(tasks) < 100 {
				break
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAtMS == out[j].CreatedAtMS {
			return out[i].TaskID < out[j].TaskID
		}
		return out[i].CreatedAtMS < out[j].CreatedAtMS
	})
	candidates := make([]string, 0, len(out))
	for _, task := range out {
		if task.State == TaskStateCompleted ||
			task.State == TaskStateWaitingHuman ||
			task.State == TaskStateHumanTakeover {
			candidates = append(candidates, task.TaskID)
		}
	}
	sort.Slice(candidates, func(i, j int) bool {
		return digestStrings(filter.GovernanceID, candidates[i]) <
			digestStrings(filter.GovernanceID, candidates[j])
	})
	if len(candidates) > filter.SampleSize {
		candidates = candidates[:filter.SampleSize]
	}
	nowMS := s.now().UnixMilli()
	exportID := s.newID("PILOT_EXPORT_")
	_ = s.store.AppendAudit(ctx, AuditEvent{
		EntityType: "agent_capability_governance",
		EntityID:   filter.GovernanceID, Action: "PILOT_AUDIT_EXPORTED",
		ActorID: actor.ID,
		PayloadJSON: mustJSON(map[string]any{
			"export_id": exportID, "hospital_id": filter.HospitalID,
			"ward_id": filter.WardID, "capability_id": filter.CapabilityID,
			"from_ms": filter.FromMS, "to_ms": filter.ToMS,
			"task_count": len(out), "sampled": len(candidates),
		}), CreatedAtMS: nowMS,
	})
	return &PilotAuditExport{
		ExportID: exportID, GeneratedAtMS: nowMS, Filter: filter,
		Tasks: out, SampledTaskIDs: candidates, WritesAuthorized: false,
	}, nil
}

func pilotAuditTaskMatches(task *Task, filter PilotAuditFilter) bool {
	if task == nil || task.Plan == nil ||
		task.Plan.Governance == nil ||
		task.Plan.Governance.GovernanceID != filter.GovernanceID ||
		task.Actor.HospitalID != filter.HospitalID ||
		task.Actor.WardID != filter.WardID ||
		task.CreatedAtMS < filter.FromMS || task.CreatedAtMS > filter.ToMS {
		return false
	}
	for _, step := range task.Plan.Steps {
		if step.CapabilityID == filter.CapabilityID {
			return true
		}
	}
	return false
}

func pilotAuditTask(task *Task) PilotAuditTask {
	binding := task.Plan.Governance
	return PilotAuditTask{
		TaskID: task.TaskID, Kind: task.Kind, State: task.State,
		AuthorizationID:      task.AuthorizationID,
		AuthorizationVersion: task.AuthorizationVersion,
		PlanHash:             task.PlanHash, GovernanceID: binding.GovernanceID,
		GovernanceVersion: binding.Version,
		ResultStatus:      task.ResultStatus, ErrorCode: task.ErrorCode,
		Steps: append([]TaskStep(nil), task.Steps...), Result: task.Result,
		CreatedAtMS: task.CreatedAtMS, UpdatedAtMS: task.UpdatedAtMS,
	}
}
