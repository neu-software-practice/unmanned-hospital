package biz

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"strings"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type AgentRuntimeScope struct {
	HospitalID     string
	DepartmentID   string
	WardID         string
	NurseStationID string
}

type AgentBedQuery struct {
	AgentRuntimeScope
	Status        string
	BedClass      string
	IsolationKind string
	Limit         int
}

type AgentBedCandidate struct {
	BedID          string `json:"bed_id"`
	Status         string `json:"status"`
	BedClass       string `json:"bed_class"`
	IsolationKind  string `json:"isolation_kind"`
	AllowedGender  string `json:"allowed_gender"`
	NurseStationID string `json:"nurse_station_id"`
	Version        int64  `json:"version"`
	UpdatedAtMS    int64  `json:"updated_at_ms"`
}

type AgentNursingTaskLoad struct {
	WardID          string `json:"ward_id"`
	NurseStationID  string `json:"nurse_station_id"`
	AssignedStaffID string `json:"assigned_staff_id"`
	Status          string `json:"status"`
	Count           int64  `json:"count"`
	OverdueCount    int64  `json:"overdue_count"`
	DueWithin15Min  int64  `json:"due_within_15_min"`
	DueWithin60Min  int64  `json:"due_within_60_min"`
	DueLaterCount   int64  `json:"due_later_count"`
	Version         int64  `json:"version"`
	LastUpdatedAtMS int64  `json:"last_updated_at_ms"`
}

type AgentTaskLoadQuery struct {
	AgentRuntimeScope
	StaffID string
	AtMS    int64
	Limit   int
}

type AgentRuntimeStore interface {
	ListAgentNursingTaskLoad(
		context.Context, string, string, string, int64, int32,
	) ([]*AgentNursingTaskLoad, error)
}

type AgentNurseAvailabilityQuery struct {
	AgentRuntimeScope
	AtMS  int64
	Limit int
}

type AgentNurseAvailability struct {
	StaffID              string   `json:"staff_id"`
	StaffKind            string   `json:"staff_kind"`
	JobRole              string   `json:"job_role"`
	ProfessionalTitle    string   `json:"professional_title"`
	NursingLevel         string   `json:"nursing_level"`
	CredentialVersion    int64    `json:"credential_version"`
	CredentialValidUntil int64    `json:"credential_valid_until_ms"`
	ShiftTypes           []string `json:"shift_types"`
	CoverageRoles        []string `json:"coverage_roles"`
	CoverageScopes       []string `json:"coverage_scopes"`
	ShiftIDs             []string `json:"shift_ids"`
	CoverageIDs          []string `json:"coverage_ids"`
	PendingTaskCount     int64    `json:"pending_task_count"`
	InProgressTaskCount  int64    `json:"in_progress_task_count"`
	OverdueTaskCount     int64    `json:"overdue_task_count"`
	TaskLoadVersion      int64    `json:"task_load_version"`
}

type AgentWorkloadQuery struct {
	AgentRuntimeScope
	FromMS  int64
	ToMS    int64
	StaffID string
	Limit   int
}

type AgentWorkloadAggregateRow struct {
	StaffID        string   `json:"staff_id"`
	Role           string   `json:"role"`
	WardID         string   `json:"ward_id"`
	NurseStationID string   `json:"nurse_station_id"`
	ShiftType      string   `json:"shift_type"`
	Metric         string   `json:"metric"`
	Dataset        string   `json:"dataset"`
	EventCount     int64    `json:"event_count"`
	TotalMinutes   int64    `json:"total_minutes"`
	SourceIDs      []string `json:"source_ids,omitempty"`
}

type AgentWorkloadAggregateResult struct {
	CalculatedAtMS   int64                        `json:"calculated_at_ms"`
	RuleVersion      string                       `json:"rule_version"`
	FromMS           int64                        `json:"from_ms"`
	ToMS             int64                        `json:"to_ms"`
	SourceEventCount int64                        `json:"source_event_count"`
	CalculationHash  string                       `json:"calculation_hash"`
	Rows             []*AgentWorkloadAggregateRow `json:"rows"`
}

func (s *Service) ListAgentBedCandidates(
	ctx context.Context, query AgentBedQuery,
) ([]*AgentBedCandidate, error) {
	if s.facilities == nil || !validAgentRuntimeScope(query.AgentRuntimeScope) ||
		(query.Status != "" && !validText(query.Status, 32)) ||
		len(query.BedClass) > 64 || len(query.IsolationKind) > 64 {
		return nil, errno.ErrInvalidParam
	}
	limit := boundedAgentLimit(query.Limit, 200)
	beds, err := s.facilities.ListBeds(
		ctx, query.WardID, strings.TrimSpace(query.Status), 200, 0,
	)
	if err != nil {
		return nil, err
	}
	out := make([]*AgentBedCandidate, 0, min(limit, len(beds)))
	for _, bed := range beds {
		if bed == nil || bed.WardId != query.WardID ||
			bed.NurseStationId != query.NurseStationID {
			continue
		}
		if query.BedClass != "" && bed.BedClass != query.BedClass {
			continue
		}
		if query.IsolationKind != "" && bed.IsolationKind != query.IsolationKind {
			continue
		}
		out = append(out, &AgentBedCandidate{
			BedID: bed.BedId, Status: bed.Status, BedClass: bed.BedClass,
			IsolationKind: bed.IsolationKind, AllowedGender: bed.AllowedGender,
			NurseStationID: bed.NurseStationId, Version: bed.Version,
			UpdatedAtMS: bed.UpdatedAtMs,
		})
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (s *Service) ListAgentNursingTaskLoad(
	ctx context.Context, query AgentTaskLoadQuery,
) ([]*AgentNursingTaskLoad, error) {
	if s.agentRuntime == nil || !validAgentRuntimeScope(query.AgentRuntimeScope) ||
		(query.StaffID != "" && !validText(query.StaffID, 64)) {
		return nil, errno.ErrInvalidParam
	}
	atMS := query.AtMS
	if atMS <= 0 {
		atMS = s.now().UnixMilli()
	}
	limit := boundedAgentLimit(query.Limit, 200)
	loads, err := s.agentRuntime.ListAgentNursingTaskLoad(
		ctx, query.WardID, query.NurseStationID, query.StaffID,
		atMS, int32(limit),
	)
	if err != nil {
		return nil, err
	}
	out := make([]*AgentNursingTaskLoad, 0, len(loads))
	for _, load := range loads {
		if load == nil || load.WardID != query.WardID ||
			load.NurseStationID != query.NurseStationID {
			continue
		}
		if query.StaffID != "" && load.AssignedStaffID != query.StaffID {
			continue
		}
		copy := *load
		out = append(out, &copy)
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (s *Service) ListAgentNurseAvailability(
	ctx context.Context, query AgentNurseAvailabilityQuery,
) ([]*AgentNurseAvailability, error) {
	if s.organization == nil || s.agentRuntime == nil ||
		!validAgentRuntimeScope(query.AgentRuntimeScope) {
		return nil, errno.ErrInvalidParam
	}
	atMS := query.AtMS
	if atMS <= 0 {
		atMS = s.now().UnixMilli()
	}
	limit := boundedAgentLimit(query.Limit, 200)
	shifts, err := s.organization.ListWardShifts(
		ctx, query.WardID, "PUBLISHED", atMS, atMS+1, 200, 0,
	)
	if err != nil {
		return nil, err
	}
	coverages, err := s.organization.ListCoverageAssignments(
		ctx, "", query.WardID, "ACTIVE", 200, 0,
	)
	if err != nil {
		return nil, err
	}
	loads, err := s.agentRuntime.ListAgentNursingTaskLoad(
		ctx, query.WardID, query.NurseStationID, "", atMS, 500,
	)
	if err != nil {
		return nil, err
	}
	type candidate struct {
		item          *AgentNurseAvailability
		shiftTypes    []string
		coverageRole  []string
		coverageScope []string
		shiftIDs      []string
		coverageIDs   []string
	}
	candidates := map[string]*candidate{}
	ensure := func(staffID string) *candidate {
		value := candidates[staffID]
		if value == nil {
			value = &candidate{item: &AgentNurseAvailability{StaffID: staffID}}
			candidates[staffID] = value
		}
		return value
	}
	for _, shift := range shifts {
		if shift == nil || shift.WardId != query.WardID ||
			shift.Status != "PUBLISHED" || shift.StartsAtMs > atMS ||
			shift.EndsAtMs <= atMS {
			continue
		}
		for _, staffID := range []string{
			shift.PrimaryStaffId, shift.BackupStaffId, shift.EscalationStaffId,
		} {
			if strings.TrimSpace(staffID) == "" {
				continue
			}
			value := ensure(staffID)
			value.shiftTypes = appendUnique(value.shiftTypes, shift.ShiftType)
			value.shiftIDs = appendUnique(value.shiftIDs, shift.ShiftId)
			value.coverageScope = appendUnique(
				value.coverageScope, shift.CoverageScope,
			)
		}
	}
	for _, coverage := range coverages {
		if coverage == nil || coverage.WardId != query.WardID ||
			coverage.Status != "ACTIVE" ||
			(coverage.NurseStationId != "" &&
				coverage.NurseStationId != query.NurseStationID) ||
			coverage.ValidFromMs > atMS || coverage.ValidUntilMs <= atMS {
			continue
		}
		value := ensure(coverage.StaffId)
		value.coverageRole = appendUnique(value.coverageRole, coverage.CoverageRole)
		value.coverageIDs = appendUnique(value.coverageIDs, coverage.CoverageId)
		for _, scope := range coverage.Scopes {
			value.coverageScope = appendUnique(value.coverageScope, scope)
		}
	}
	loadByStaff := map[string][3]int64{}
	versionByStaff := map[string]int64{}
	for _, load := range loads {
		if load == nil || load.WardID != query.WardID ||
			load.NurseStationID != query.NurseStationID ||
			strings.TrimSpace(load.AssignedStaffID) == "" {
			continue
		}
		counts := loadByStaff[load.AssignedStaffID]
		switch load.Status {
		case "PENDING":
			counts[0] += load.Count
		case "IN_PROGRESS":
			counts[1] += load.Count
		}
		counts[2] += load.OverdueCount
		loadByStaff[load.AssignedStaffID] = counts
		if load.Version > versionByStaff[load.AssignedStaffID] {
			versionByStaff[load.AssignedStaffID] = load.Version
		}
	}
	out := make([]*AgentNurseAvailability, 0, len(candidates))
	for staffID, value := range candidates {
		allowed, _, credential, authErr := s.organization.GetStaffAuthorization(
			ctx, staffID, "NURSE", query.WardID,
			"NURSING_TASK_EXECUTE", atMS,
		)
		if authErr != nil || !allowed || credential == nil ||
			credential.StaffKind != "NURSE" || credential.Status != "ACTIVE" {
			continue
		}
		item := value.item
		item.StaffKind = credential.StaffKind
		item.JobRole = credential.JobRole
		item.ProfessionalTitle = credential.ProfessionalTitle
		item.NursingLevel = credential.NursingLevel
		item.CredentialVersion = credential.Version
		item.CredentialValidUntil = credential.ValidUntilMs
		item.ShiftTypes = value.shiftTypes
		item.CoverageRoles = value.coverageRole
		item.CoverageScopes = value.coverageScope
		item.ShiftIDs = value.shiftIDs
		item.CoverageIDs = value.coverageIDs
		counts := loadByStaff[staffID]
		item.PendingTaskCount = counts[0]
		item.InProgressTaskCount = counts[1]
		item.OverdueTaskCount = counts[2]
		item.TaskLoadVersion = versionByStaff[staffID]
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].StaffID < out[j].StaffID })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (s *Service) QueryAgentWorkloadAggregate(
	ctx context.Context, query AgentWorkloadQuery,
) (*AgentWorkloadAggregateResult, error) {
	if s.workload == nil || !validAgentRuntimeScope(query.AgentRuntimeScope) ||
		!validWorkloadRange(query.FromMS, query.ToMS) ||
		(query.StaffID != "" && !validText(query.StaffID, 64)) {
		return nil, errno.ErrInvalidParam
	}
	limit := boundedAgentLimit(query.Limit, 500)
	rows, _, err := s.workload.QueryInpatientWorkload(
		ctx, query.FromMS, query.ToMS, query.WardID, query.StaffID,
		"REAL", 0, 0,
	)
	if err != nil {
		return nil, err
	}
	type aggregate struct {
		row *AgentWorkloadAggregateRow
	}
	groups := map[string]*aggregate{}
	var sourceEventCount int64
	for _, row := range rows {
		if row == nil || row.WardId != query.WardID ||
			row.NurseStationId != query.NurseStationID ||
			row.Dataset != "REAL" ||
			(query.StaffID != "" && row.StaffId != query.StaffID) {
			continue
		}
		key := strings.Join([]string{
			row.StaffId, row.Role, row.WardId, row.NurseStationId,
			row.ShiftType, row.Metric, row.Dataset,
		}, "\x00")
		group := groups[key]
		if group == nil {
			group = &aggregate{row: &AgentWorkloadAggregateRow{
				StaffID: row.StaffId, Role: row.Role, WardID: row.WardId,
				NurseStationID: row.NurseStationId, ShiftType: row.ShiftType,
				Metric: row.Metric, Dataset: row.Dataset,
			}}
			groups[key] = group
		}
		group.row.EventCount += row.EventCount
		group.row.TotalMinutes += row.TotalMinutes
		sourceEventCount += row.EventCount
	}
	resultRows := make([]*AgentWorkloadAggregateRow, 0, len(groups))
	for _, group := range groups {
		resultRows = append(resultRows, group.row)
	}
	sort.Slice(resultRows, func(i, j int) bool {
		return strings.Join([]string{
			resultRows[i].WardID, resultRows[i].NurseStationID,
			resultRows[i].StaffID, resultRows[i].ShiftType,
			resultRows[i].Metric,
		}, "\x00") < strings.Join([]string{
			resultRows[j].WardID, resultRows[j].NurseStationID,
			resultRows[j].StaffID, resultRows[j].ShiftType,
			resultRows[j].Metric,
		}, "\x00")
	})
	if len(resultRows) > limit {
		resultRows = resultRows[:limit]
	}
	nowMS := s.now().UnixMilli()
	hash := agentWorkloadHash(
		query.WardID, query.NurseStationID, query.FromMS, query.ToMS, resultRows,
	)
	return &AgentWorkloadAggregateResult{
		CalculatedAtMS: nowMS, RuleVersion: inpatientWorkloadRuleVersion,
		FromMS: query.FromMS, ToMS: query.ToMS,
		SourceEventCount: sourceEventCount,
		CalculationHash:  hash, Rows: resultRows,
	}, nil
}

func (s *Service) GetAgentNursingTask(
	ctx context.Context, scope AgentRuntimeScope, taskID string,
) (*mra.NursingTaskDTO, error) {
	if s.organization == nil || !validAgentRuntimeScope(scope) ||
		!validText(taskID, 64) {
		return nil, errno.ErrInvalidParam
	}
	task, err := s.organization.GetNursingTask(ctx, taskID)
	if err != nil {
		return nil, err
	}
	if task == nil || task.TaskId != taskID ||
		task.WardId != scope.WardID ||
		task.NurseStationId != scope.NurseStationID {
		return nil, errno.ErrNotFound.WithMsg(
			"nursing task is outside the authorized scope",
		)
	}
	return task, nil
}

func agentWorkloadHash(
	wardID, stationID string, fromMS, toMS int64,
	rows []*AgentWorkloadAggregateRow,
) string {
	raw, _ := json.Marshal(map[string]any{
		"ward_id": wardID, "nurse_station_id": stationID,
		"from_ms": fromMS, "to_ms": toMS, "rows": rows,
	})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func validAgentRuntimeScope(scope AgentRuntimeScope) bool {
	return validText(scope.WardID, 64) && validText(scope.NurseStationID, 64) &&
		(len(scope.HospitalID) <= 64) && (len(scope.DepartmentID) <= 64)
}

func boundedAgentLimit(limit, maximum int) int {
	if limit <= 0 {
		return min(50, maximum)
	}
	if limit > maximum {
		return maximum
	}
	return limit
}

func appendUnique(values []string, value string) []string {
	value = strings.TrimSpace(value)
	if value == "" {
		return values
	}
	for _, existing := range values {
		if existing == value {
			return values
		}
	}
	return append(values, value)
}
