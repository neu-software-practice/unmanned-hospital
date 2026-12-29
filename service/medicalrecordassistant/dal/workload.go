package dal

import (
	"context"
	"errors"
	"sort"
	"strings"

	"github.com/jmoiron/sqlx"
	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type workloadSourceEvent struct {
	StaffID        string
	Role           string
	WardID         string
	NurseStationID string
	ShiftType      string
	Metric         string
	Dataset        string
	SourceID       string
	TotalMinutes   int64
}

const workloadRuleVersion = "INPATIENT_WORKLOAD_V1"

func (s *Store) QueryInpatientWorkload(
	ctx context.Context, fromMS, toMS int64, wardID, staffID, dataset string,
	limit, offset int32,
) ([]*mra.InpatientWorkloadRowDTO, int64, error) {
	events, err := s.loadWorkloadSourceEvents(ctx, fromMS, toMS, wardID, staffID, dataset)
	if err != nil {
		return nil, 0, err
	}
	type aggregate struct {
		row         *mra.InpatientWorkloadRowDTO
		sourceCount int64
	}
	groups := map[string]*aggregate{}
	for _, event := range events {
		if event.StaffID == "" || event.Metric == "" {
			continue
		}
		key := strings.Join([]string{
			event.StaffID, event.Role, event.WardID, event.NurseStationID,
			event.ShiftType, event.Metric, event.Dataset,
		}, "\x00")
		group := groups[key]
		if group == nil {
			group = &aggregate{row: &mra.InpatientWorkloadRowDTO{
				StaffId: event.StaffID, Role: event.Role, WardId: event.WardID,
				NurseStationId: event.NurseStationID, ShiftType: event.ShiftType,
				Metric: event.Metric, Dataset: event.Dataset,
			}}
			groups[key] = group
		}
		group.row.EventCount++
		group.row.TotalMinutes += event.TotalMinutes
		group.sourceCount++
		if event.SourceID != "" && len(group.row.SourceIds) < 200 {
			group.row.SourceIds = append(group.row.SourceIds, event.SourceID)
		}
	}
	rows := make([]*mra.InpatientWorkloadRowDTO, 0, len(groups))
	for _, group := range groups {
		rows = append(rows, group.row)
	}
	sort.Slice(rows, func(i, j int) bool {
		left := rows[i]
		right := rows[j]
		return strings.Join([]string{left.WardId, left.StaffId, left.ShiftType, left.Metric, left.Dataset}, "\x00") <
			strings.Join([]string{right.WardId, right.StaffId, right.ShiftType, right.Metric, right.Dataset}, "\x00")
	})
	totalSourceCount := int64(len(events))
	start := int(offset)
	if start >= len(rows) {
		return []*mra.InpatientWorkloadRowDTO{}, totalSourceCount, nil
	}
	end := start + int(limit)
	if limit <= 0 || end > len(rows) {
		end = len(rows)
	}
	return rows[start:end], totalSourceCount, nil
}

func (s *Store) loadWorkloadSourceEvents(
	ctx context.Context, fromMS, toMS int64, wardID, staffID, dataset string,
) ([]workloadSourceEvent, error) {
	events := []workloadSourceEvent{}
	queryWorkflow := `SELECT r.created_by AS staff_id,
 COALESCE(c.staff_kind,'UNKNOWN') AS role,r.ward_id,
 COALESCE(b.nurse_station_id,'') AS nurse_station_id,
 COALESCE(sh.shift_type,'') AS shift_type,
 CONCAT(r.resource_type,':CREATED') AS metric,
 CASE WHEN e.demo=1 THEN 'DEMO' ELSE 'REAL' END AS dataset,
 r.record_id AS source_id,0 AS total_minutes
 FROM inpatient_records r
 LEFT JOIN inpatient_encounters e ON e.encounter_no=r.encounter_no
 LEFT JOIN beds b ON b.bed_id=e.bed_id
 LEFT JOIN inpatient_staff c ON c.staff_id=r.created_by AND c.active_staff_slot=1
 LEFT JOIN ward_shift_schedules sh ON sh.ward_id=r.ward_id AND sh.status='PUBLISHED'
   AND r.created_by IN (sh.primary_staff_id,sh.backup_staff_id)
   AND r.created_at_ms>=sh.starts_at_ms AND r.created_at_ms<sh.ends_at_ms
 WHERE r.created_at_ms>=? AND r.created_at_ms<?`
	var workflowEvents []workloadSourceEventRow
	args := []any{fromMS, toMS}
	if wardID != "" {
		queryWorkflow += " AND r.ward_id=?"
		args = append(args, wardID)
	}
	if staffID != "" {
		queryWorkflow += " AND r.created_by=?"
		args = append(args, staffID)
	}
	if dataset == "REAL" {
		queryWorkflow += " AND e.demo=0"
	} else if dataset == "DEMO" {
		queryWorkflow += " AND e.demo=1"
	}
	if err := sqlx.SelectContext(ctx, s.db, &workflowEvents, queryWorkflow, args...); err != nil {
		return nil, err
	}
	events = append(events, convertWorkloadRows(workflowEvents)...)

	queryTasks := `SELECT t.primary_staff_id AS staff_id,COALESCE(c.staff_kind,'NURSE') AS role,
 t.ward_id,t.nurse_station_id,COALESCE(sh.shift_type,'') AS shift_type,
 CONCAT('TASK:',t.task_type) AS metric,CASE WHEN t.demo=1 THEN 'DEMO' ELSE 'REAL' END AS dataset,
 t.task_id AS source_id,0 AS total_minutes
 FROM nursing_tasks t
 LEFT JOIN inpatient_staff c ON c.staff_id=t.primary_staff_id AND c.active_staff_slot=1
 LEFT JOIN ward_shift_schedules sh ON sh.ward_id=t.ward_id AND sh.status='PUBLISHED'
   AND t.primary_staff_id IN (sh.primary_staff_id,sh.backup_staff_id)
   AND t.completed_at_ms>=sh.starts_at_ms AND t.completed_at_ms<sh.ends_at_ms
 WHERE t.status='COMPLETED' AND t.completed_at_ms>=? AND t.completed_at_ms<?`
	rows, err := s.loadFilteredWorkloadRows(ctx, queryTasks, fromMS, toMS, wardID, staffID, dataset,
		"t.ward_id", "t.primary_staff_id", "t.demo")
	if err != nil {
		return nil, err
	}
	events = append(events, rows...)

	queryObservations := `SELECT o.recorded_by AS staff_id,COALESCE(c.staff_kind,'CLINICIAN') AS role,
 o.ward_id,o.nurse_station_id,COALESCE(sh.shift_type,'') AS shift_type,
 CONCAT(o.category,':',o.code) AS metric,CASE WHEN e.demo=1 THEN 'DEMO' ELSE 'REAL' END AS dataset,
 o.observation_id AS source_id,0 AS total_minutes
 FROM inpatient_observations o
 JOIN inpatient_encounters e ON e.encounter_no=o.encounter_no
 LEFT JOIN inpatient_staff c ON c.staff_id=o.recorded_by AND c.active_staff_slot=1
 LEFT JOIN ward_shift_schedules sh ON sh.ward_id=o.ward_id AND sh.status='PUBLISHED'
   AND o.recorded_by IN (sh.primary_staff_id,sh.backup_staff_id)
   AND o.measured_at_ms>=sh.starts_at_ms AND o.measured_at_ms<sh.ends_at_ms
 WHERE o.measured_at_ms>=? AND o.measured_at_ms<?`
	rows, err = s.loadFilteredWorkloadRows(ctx, queryObservations, fromMS, toMS, wardID, staffID, dataset,
		"o.ward_id", "o.recorded_by", "e.demo")
	if err != nil {
		return nil, err
	}
	events = append(events, rows...)

	querySignatures := `SELECT v.signer_id AS staff_id,COALESCE(c.staff_kind,'DOCTOR') AS role,
 e.ward_id,COALESCE(b.nurse_station_id,'') AS nurse_station_id,
 COALESCE(sh.shift_type,'') AS shift_type,CONCAT('SIGN:',d.doc_type) AS metric,
 CASE WHEN e.demo=1 THEN 'DEMO' ELSE 'REAL' END AS dataset,v.signature_id AS source_id,
 0 AS total_minutes
 FROM document_versions v JOIN inpatient_documents d ON d.document_id=v.document_id
 JOIN inpatient_encounters e ON e.encounter_no=d.encounter_no
 LEFT JOIN beds b ON b.bed_id=e.bed_id
 LEFT JOIN inpatient_staff c ON c.staff_id=v.signer_id AND c.active_staff_slot=1
 LEFT JOIN ward_shift_schedules sh ON sh.ward_id=e.ward_id AND sh.status='PUBLISHED'
   AND v.signer_id IN (sh.primary_staff_id,sh.backup_staff_id)
   AND v.signed_at_ms>=sh.starts_at_ms AND v.signed_at_ms<sh.ends_at_ms
 WHERE v.signed=1 AND v.signed_at_ms>=? AND v.signed_at_ms<?`
	rows, err = s.loadFilteredWorkloadRows(ctx, querySignatures, fromMS, toMS, wardID, staffID,
		dataset, "e.ward_id", "v.signer_id", "e.demo")
	if err != nil {
		return nil, err
	}
	events = append(events, rows...)

	queryHandled := `SELECT l.actor_id AS staff_id,COALESCE(c.staff_kind,'CLINICIAN') AS role,
 r.ward_id,COALESCE(b.nurse_station_id,'') AS nurse_station_id,
 COALESCE(sh.shift_type,'') AS shift_type,
 CONCAT(r.resource_type,':',l.action) AS metric,
 CASE WHEN e.demo=1 THEN 'DEMO' ELSE 'REAL' END AS dataset,l.audit_id AS source_id,
 0 AS total_minutes
 FROM audit_events l
 JOIN inpatient_records r ON r.record_id=l.resource_id AND r.resource_type=l.resource_type
 LEFT JOIN inpatient_encounters e ON e.encounter_no=r.encounter_no
 LEFT JOIN beds b ON b.bed_id=e.bed_id
 LEFT JOIN inpatient_staff c ON c.staff_id=l.actor_id AND c.active_staff_slot=1
 LEFT JOIN ward_shift_schedules sh ON sh.ward_id=r.ward_id AND sh.status='PUBLISHED'
   AND l.actor_id IN (sh.primary_staff_id,sh.backup_staff_id)
   AND l.created_at_ms>=sh.starts_at_ms AND l.created_at_ms<sh.ends_at_ms
 WHERE l.created_at_ms>=? AND l.created_at_ms<?
 AND l.action IN ('ACKNOWLEDGED','RESOLVED','CLOSED')
 AND JSON_EXTRACT(l.details_json,'$._lifecycle') IS NOT NULL`
	rows, err = s.loadFilteredWorkloadRows(ctx, queryHandled, fromMS, toMS, wardID, staffID,
		dataset, "r.ward_id", "l.actor_id", "e.demo")
	if err != nil {
		return nil, err
	}
	events = append(events, rows...)

	queryShifts := `SELECT sh.primary_staff_id AS staff_id,'DOCTOR' AS role,sh.ward_id,
 '' AS nurse_station_id,sh.shift_type,'SHIFT_COVERAGE' AS metric,
 CASE WHEN w.demo=1 THEN 'DEMO' ELSE 'REAL' END AS dataset,sh.shift_id AS source_id,
 CAST(GREATEST(0,LEAST(sh.ends_at_ms,?)-GREATEST(sh.starts_at_ms,?))/60000 AS SIGNED) AS total_minutes
 FROM ward_shift_schedules sh JOIN wards w ON w.ward_id=sh.ward_id
 WHERE sh.status='PUBLISHED' AND sh.ends_at_ms>? AND sh.starts_at_ms<?`
	shiftArgs := []any{toMS, fromMS, fromMS, toMS}
	if wardID != "" {
		queryShifts += " AND sh.ward_id=?"
		shiftArgs = append(shiftArgs, wardID)
	}
	if staffID != "" {
		queryShifts += " AND sh.primary_staff_id=?"
		shiftArgs = append(shiftArgs, staffID)
	}
	if dataset == "REAL" {
		queryShifts += " AND w.demo=0"
	} else if dataset == "DEMO" {
		queryShifts += " AND w.demo=1"
	}
	rows, err = selectWorkloadEvents(ctx, s.db, queryShifts, shiftArgs...)
	if err != nil {
		return nil, err
	}
	events = append(events, rows...)
	return events, nil
}

type workloadSourceEventRow struct {
	StaffID        string `db:"staff_id"`
	Role           string `db:"role"`
	WardID         string `db:"ward_id"`
	NurseStationID string `db:"nurse_station_id"`
	ShiftType      string `db:"shift_type"`
	Metric         string `db:"metric"`
	Dataset        string `db:"dataset"`
	SourceID       string `db:"source_id"`
	TotalMinutes   int64  `db:"total_minutes"`
}

func (s *Store) loadFilteredWorkloadRows(
	ctx context.Context, query string, fromMS, toMS int64,
	wardID, staffID, dataset, wardColumn, staffColumn, demoColumn string,
) ([]workloadSourceEvent, error) {
	args := []any{fromMS, toMS}
	if wardID != "" {
		query += " AND " + wardColumn + "=?"
		args = append(args, wardID)
	}
	if staffID != "" {
		query += " AND " + staffColumn + "=?"
		args = append(args, staffID)
	}
	if dataset == "REAL" {
		query += " AND " + demoColumn + "=0"
	} else if dataset == "DEMO" {
		query += " AND " + demoColumn + "=1"
	}
	rows, err := selectWorkloadEvents(ctx, s.db, query, args...)
	if err != nil {
		return nil, err
	}
	return rows, nil
}

func selectWorkloadEvents(
	ctx context.Context, db sqlx.QueryerContext, query string, args ...any,
) ([]workloadSourceEvent, error) {
	var rows []workloadSourceEventRow
	if err := sqlx.SelectContext(ctx, db, &rows, query, args...); err != nil {
		return nil, err
	}
	return convertWorkloadRows(rows), nil
}

func convertWorkloadRows(rows []workloadSourceEventRow) []workloadSourceEvent {
	out := make([]workloadSourceEvent, 0, len(rows))
	for _, row := range rows {
		out = append(out, workloadSourceEvent(row))
	}
	return out
}

func (s *Store) CreateInpatientWorkloadSnapshot(
	ctx context.Context, item *mra.InpatientWorkloadSnapshotDTO, rowsJSON []byte,
	sourceEventCount int64, actorID, requestID string,
) (*mra.InpatientWorkloadSnapshotDTO, error) {
	if existing, err := s.workloadSnapshotByRequest(ctx, requestID); err == nil {
		return existing, nil
	} else if !errors.Is(err, errno.ErrNotFound) {
		return nil, err
	}
	now := s.now().UnixMilli()
	if _, err := s.db.ExecContext(ctx, `INSERT INTO inpatient_workload_snapshots
 (snapshot_id,from_ms,to_ms,dataset,ward_id,staff_id,rule_version,rows_json,
 source_event_count,snapshot_hash,request_id,generated_by,generated_at_ms)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		item.SnapshotId, item.FromMs, item.ToMs, item.Dataset, item.WardId, item.StaffId,
		workloadRuleVersion, rowsJSON, sourceEventCount, item.SnapshotHash,
		requestID, actorID, now); err != nil {
		if existing, getErr := s.workloadSnapshotByRequest(ctx, requestID); getErr == nil {
			return existing, nil
		}
		return nil, err
	}
	return s.workloadSnapshotByRequest(ctx, requestID)
}

func (s *Store) workloadSnapshotByRequest(
	ctx context.Context, requestID string,
) (*mra.InpatientWorkloadSnapshotDTO, error) {
	var row struct {
		SnapshotId       string `db:"snapshot_id"`
		FromMs           int64  `db:"from_ms"`
		ToMs             int64  `db:"to_ms"`
		Dataset          string `db:"dataset"`
		WardId           string `db:"ward_id"`
		StaffId          string `db:"staff_id"`
		RuleVersion      string `db:"rule_version"`
		RowsJSON         []byte `db:"rows_json"`
		SourceEventCount int64  `db:"source_event_count"`
		SnapshotHash     string `db:"snapshot_hash"`
		GeneratedAtMs    int64  `db:"generated_at_ms"`
	}
	if err := sqlx.GetContext(ctx, s.db, &row, `SELECT snapshot_id,from_ms,to_ms,dataset,
 ward_id,staff_id,rule_version,rows_json,source_event_count,snapshot_hash,generated_at_ms
 FROM inpatient_workload_snapshots WHERE request_id=?`, requestID); err != nil {
		return nil, notFound(err)
	}
	return &mra.InpatientWorkloadSnapshotDTO{
		SnapshotId: row.SnapshotId, FromMs: row.FromMs, ToMs: row.ToMs,
		Dataset: row.Dataset, WardId: row.WardId, StaffId: row.StaffId,
		RuleVersion: row.RuleVersion, RowsJson: string(row.RowsJSON),
		SourceEventCount: row.SourceEventCount, SnapshotHash: row.SnapshotHash,
		GeneratedAtMs: row.GeneratedAtMs,
	}, nil
}

func (s *Store) ListInpatientWorkloadSnapshots(
	ctx context.Context, fromMS, toMS int64, wardID, dataset string, limit, offset int32,
) ([]*mra.InpatientWorkloadSnapshotDTO, error) {
	query := `SELECT snapshot_id,from_ms,to_ms,dataset,ward_id,staff_id,rule_version,
 rows_json,source_event_count,snapshot_hash,generated_at_ms
 FROM inpatient_workload_snapshots WHERE 1=1`
	args := []any{}
	if fromMS > 0 {
		query += " AND to_ms>?"
		args = append(args, fromMS)
	}
	if toMS > 0 {
		query += " AND from_ms<?"
		args = append(args, toMS)
	}
	if wardID != "" {
		query += " AND ward_id=?"
		args = append(args, wardID)
	}
	if dataset != "" {
		query += " AND dataset=?"
		args = append(args, dataset)
	}
	query += " ORDER BY generated_at_ms DESC,snapshot_id DESC LIMIT ? OFFSET ?"
	args = append(args, limit, offset)
	rows := []struct {
		SnapshotId       string `db:"snapshot_id"`
		FromMs           int64  `db:"from_ms"`
		ToMs             int64  `db:"to_ms"`
		Dataset          string `db:"dataset"`
		WardId           string `db:"ward_id"`
		StaffId          string `db:"staff_id"`
		RuleVersion      string `db:"rule_version"`
		RowsJSON         []byte `db:"rows_json"`
		SourceEventCount int64  `db:"source_event_count"`
		SnapshotHash     string `db:"snapshot_hash"`
		GeneratedAtMs    int64  `db:"generated_at_ms"`
	}{}
	if err := sqlx.SelectContext(ctx, s.db, &rows, query, args...); err != nil {
		return nil, err
	}
	out := make([]*mra.InpatientWorkloadSnapshotDTO, 0, len(rows))
	for _, row := range rows {
		out = append(out, &mra.InpatientWorkloadSnapshotDTO{
			SnapshotId: row.SnapshotId, FromMs: row.FromMs, ToMs: row.ToMs,
			Dataset: row.Dataset, WardId: row.WardId, StaffId: row.StaffId,
			RuleVersion: row.RuleVersion, RowsJson: string(row.RowsJSON),
			SourceEventCount: row.SourceEventCount, SnapshotHash: row.SnapshotHash,
			GeneratedAtMs: row.GeneratedAtMs,
		})
	}
	return out, nil
}
