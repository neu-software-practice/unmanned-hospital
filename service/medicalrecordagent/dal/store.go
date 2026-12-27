package dal

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/jmoiron/sqlx"
	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordagent/biz"
)

type Store struct {
	db *sqlx.DB
}

func New(db *sqlx.DB) *Store {
	return &Store{db: db}
}

type taskRow struct {
	TaskID               string `db:"task_id"`
	Kind                 string `db:"kind"`
	State                string `db:"state"`
	Goal                 string `db:"goal"`
	ActorID              string `db:"actor_id"`
	ActorRole            string `db:"actor_role"`
	HospitalID           string `db:"hospital_id"`
	DepartmentID         string `db:"department_id"`
	WardID               string `db:"ward_id"`
	ShiftID              string `db:"shift_id"`
	PatientID            string `db:"patient_id"`
	EncounterNo          string `db:"encounter_no"`
	DelegationID         string `db:"delegation_id"`
	AuthorizationID      string `db:"authorization_id"`
	AuthorizationVersion int64  `db:"authorization_version"`
	PlanJSON             string `db:"plan_json"`
	PlanHash             string `db:"plan_hash"`
	StepsJSON            string `db:"steps_json"`
	ResultJSON           string `db:"result_json"`
	ResultStatus         string `db:"result_status"`
	ErrorCode            string `db:"error_code"`
	RetryCount           int    `db:"retry_count"`
	StopRequested        bool   `db:"stop_requested"`
	IdempotencyKey       string `db:"idempotency_key"`
	LeaseOwner           string `db:"lease_owner"`
	LeaseUntilMS         int64  `db:"lease_until_ms"`
	CreatedAtMS          int64  `db:"created_at_ms"`
	UpdatedAtMS          int64  `db:"updated_at_ms"`
	RowVersion           int64  `db:"row_version"`
}

const taskSelect = `SELECT task_id,kind,state,goal,actor_id,actor_role,hospital_id,department_id,
 ward_id,shift_id,patient_id,encounter_no,delegation_id,authorization_id,authorization_version,
 plan_json,plan_hash,steps_json,result_json,result_status,error_code,retry_count,stop_requested,
 idempotency_key,lease_owner,lease_until_ms,created_at_ms,updated_at_ms,row_version
 FROM agent_tasks`

func (r taskRow) dto() (*biz.Task, error) {
	task := &biz.Task{
		TaskID: r.TaskID, Kind: r.Kind, State: r.State, Goal: r.Goal,
		Actor: biz.Actor{
			ID: r.ActorID, Role: r.ActorRole, HospitalID: r.HospitalID,
			DepartmentID: r.DepartmentID, WardID: r.WardID, ShiftID: r.ShiftID,
		},
		PatientID: r.PatientID, EncounterNo: r.EncounterNo,
		DelegationID: r.DelegationID, AuthorizationID: r.AuthorizationID,
		AuthorizationVersion: r.AuthorizationVersion, PlanHash: r.PlanHash,
		ResultStatus: r.ResultStatus, ErrorCode: r.ErrorCode,
		RetryCount: r.RetryCount, StopRequested: r.StopRequested,
		IdempotencyKey: r.IdempotencyKey, LeaseOwner: r.LeaseOwner,
		LeaseUntilMS: r.LeaseUntilMS, CreatedAtMS: r.CreatedAtMS,
		UpdatedAtMS: r.UpdatedAtMS, Version: r.RowVersion,
	}
	if r.PlanJSON != "" && r.PlanJSON != "null" {
		task.Plan = &biz.Plan{}
		if err := json.Unmarshal([]byte(r.PlanJSON), task.Plan); err != nil {
			return nil, err
		}
	}
	if r.StepsJSON != "" {
		if err := json.Unmarshal([]byte(r.StepsJSON), &task.Steps); err != nil {
			return nil, err
		}
	}
	if r.ResultJSON != "" {
		if err := json.Unmarshal([]byte(r.ResultJSON), &task.Result); err != nil {
			return nil, err
		}
	}
	return task, nil
}

func (s *Store) CreateTask(
	ctx context.Context, task *biz.Task, delegation *biz.Delegation,
) (*biz.Task, error) {
	if existing, err := s.getTaskByIdempotency(ctx, task.IdempotencyKey); err == nil {
		return existing, nil
	} else if !errors.Is(err, biz.ErrNotFound) {
		return nil, err
	}
	planJSON, err := json.Marshal(task.Plan)
	if err != nil {
		return nil, err
	}
	stepsJSON, err := json.Marshal(task.Steps)
	if err != nil {
		return nil, err
	}
	resultJSON, err := json.Marshal(task.Result)
	if err != nil {
		return nil, err
	}
	if task.Version == 0 {
		task.Version = 1
	}
	err = s.withTx(ctx, func(tx *sqlx.Tx) error {
		capabilities, err := json.Marshal(delegation.Capabilities)
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO agent_delegations
 (delegation_id,task_id,actor_id,actor_role,hospital_id,department_id,ward_id,shift_id,
 capabilities_json,scope_json,expires_at_ms,created_at_ms)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
			delegation.DelegationID, delegation.TaskID, delegation.Actor.ID,
			delegation.Actor.Role, delegation.Actor.HospitalID,
			delegation.Actor.DepartmentID, delegation.Actor.WardID, delegation.Actor.ShiftID,
			string(capabilities), defaultJSON(delegation.ScopeJSON),
			delegation.ExpiresAtMS, delegation.CreatedAtMS); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO agent_tasks
 (task_id,kind,state,goal,actor_id,actor_role,hospital_id,department_id,ward_id,shift_id,
 patient_id,encounter_no,delegation_id,authorization_id,authorization_version,plan_json,
 plan_hash,steps_json,result_json,result_status,error_code,retry_count,stop_requested,
 idempotency_key,lease_owner,lease_until_ms,created_at_ms,updated_at_ms,row_version)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			task.TaskID, task.Kind, task.State, task.Goal,
			task.Actor.ID, task.Actor.Role, task.Actor.HospitalID,
			task.Actor.DepartmentID, task.Actor.WardID, task.Actor.ShiftID,
			task.PatientID, task.EncounterNo, task.DelegationID,
			task.AuthorizationID, task.AuthorizationVersion, string(planJSON),
			task.PlanHash, string(stepsJSON), string(resultJSON), task.ResultStatus,
			task.ErrorCode, task.RetryCount, task.StopRequested, task.IdempotencyKey,
			task.LeaseOwner, task.LeaseUntilMS, task.CreatedAtMS, task.UpdatedAtMS,
			task.Version)
		return err
	})
	if err != nil {
		if existing, getErr := s.getTaskByIdempotency(ctx, task.IdempotencyKey); getErr == nil {
			return existing, nil
		}
		return nil, err
	}
	return s.GetTask(ctx, task.TaskID)
}

func (s *Store) getTaskByIdempotency(
	ctx context.Context, idempotencyKey string,
) (*biz.Task, error) {
	var row taskRow
	if err := sqlx.GetContext(ctx, s.db, &row, taskSelect+
		" WHERE idempotency_key=?", idempotencyKey); err != nil {
		return nil, mapNotFound(err)
	}
	return row.dto()
}

type delegationRow struct {
	DelegationID     string `db:"delegation_id"`
	TaskID           string `db:"task_id"`
	ActorID          string `db:"actor_id"`
	ActorRole        string `db:"actor_role"`
	HospitalID       string `db:"hospital_id"`
	DepartmentID     string `db:"department_id"`
	WardID           string `db:"ward_id"`
	ShiftID          string `db:"shift_id"`
	CapabilitiesJSON string `db:"capabilities_json"`
	ScopeJSON        string `db:"scope_json"`
	ExpiresAtMS      int64  `db:"expires_at_ms"`
	CreatedAtMS      int64  `db:"created_at_ms"`
}

func (s *Store) GetDelegation(
	ctx context.Context, id string,
) (*biz.Delegation, error) {
	var row delegationRow
	if err := sqlx.GetContext(ctx, s.db, &row, `SELECT delegation_id,task_id,
 actor_id,actor_role,hospital_id,department_id,ward_id,shift_id,capabilities_json,
 scope_json,expires_at_ms,created_at_ms FROM agent_delegations WHERE delegation_id=?`, id); err != nil {
		return nil, mapNotFound(err)
	}
	var capabilities []string
	if err := json.Unmarshal([]byte(row.CapabilitiesJSON), &capabilities); err != nil {
		return nil, err
	}
	return &biz.Delegation{
		DelegationID: row.DelegationID, TaskID: row.TaskID,
		Actor: biz.Actor{
			ID: row.ActorID, Role: row.ActorRole, HospitalID: row.HospitalID,
			DepartmentID: row.DepartmentID, WardID: row.WardID, ShiftID: row.ShiftID,
		},
		Capabilities: capabilities, ScopeJSON: row.ScopeJSON,
		ExpiresAtMS: row.ExpiresAtMS, CreatedAtMS: row.CreatedAtMS,
	}, nil
}

func (s *Store) GetTask(ctx context.Context, id string) (*biz.Task, error) {
	var row taskRow
	if err := sqlx.GetContext(ctx, s.db, &row, taskSelect+" WHERE task_id=?", id); err != nil {
		return nil, mapNotFound(err)
	}
	return row.dto()
}

func (s *Store) ListTasks(
	ctx context.Context, filter biz.TaskFilter,
) ([]*biz.Task, error) {
	query := taskSelect + " WHERE 1=1"
	args := make([]any, 0, 4)
	if filter.ActorID != "" {
		query += " AND actor_id=?"
		args = append(args, filter.ActorID)
	}
	if filter.State != "" {
		query += " AND state=?"
		args = append(args, filter.State)
	}
	if filter.AuthorizationID != "" {
		query += " AND authorization_id=?"
		args = append(args, filter.AuthorizationID)
	}
	if filter.PatientID != "" {
		query += " AND patient_id=?"
		args = append(args, filter.PatientID)
	}
	if filter.WardID != "" {
		query += " AND ward_id=?"
		args = append(args, filter.WardID)
	}
	if filter.ResponsibleActorID != "" {
		query += ` AND authorization_id IN
 (SELECT authorization_id FROM continuous_authorizations WHERE responsible_actor_id=?)`
		args = append(args, filter.ResponsibleActorID)
	}
	query += " ORDER BY created_at_ms DESC,task_id DESC LIMIT ? OFFSET ?"
	limit := filter.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 100 {
		limit = 100
	}
	args = append(args, limit, max(filter.Offset, 0))
	var rows []taskRow
	if err := sqlx.SelectContext(ctx, s.db, &rows, query, args...); err != nil {
		return nil, err
	}
	out := make([]*biz.Task, 0, len(rows))
	for _, row := range rows {
		item, err := row.dto()
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, nil
}

func (s *Store) ClaimTask(
	ctx context.Context, worker string, nowMS, leaseUntilMS int64,
) (*biz.Task, error) {
	for attempt := 0; attempt < 5; attempt++ {
		tx, err := s.db.BeginTxx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
		if err != nil {
			return nil, err
		}
		var row taskRow
		err = sqlx.GetContext(ctx, tx, &row, taskSelect+`
 WHERE state IN (?,?,?) AND lease_until_ms<=?
 ORDER BY updated_at_ms ASC,task_id ASC LIMIT 1`,
			biz.TaskStateCreated, biz.TaskStateWaitingReview,
			biz.TaskStateRunning, nowMS)
		if errors.Is(err, sql.ErrNoRows) {
			_ = tx.Rollback()
			return nil, biz.ErrNoWork
		}
		if err != nil {
			_ = tx.Rollback()
			return nil, err
		}
		result, err := tx.ExecContext(ctx, `UPDATE agent_tasks
 SET lease_owner=?,lease_until_ms=?,updated_at_ms=?,row_version=row_version+1
 WHERE task_id=? AND row_version=?`, worker, leaseUntilMS,
			nowMS, row.TaskID, row.RowVersion)
		if err != nil {
			_ = tx.Rollback()
			return nil, err
		}
		affected, err := result.RowsAffected()
		if err != nil {
			_ = tx.Rollback()
			return nil, err
		}
		if affected == 0 {
			_ = tx.Rollback()
			continue
		}
		if err := tx.Commit(); err != nil {
			return nil, err
		}
		row.LeaseOwner, row.LeaseUntilMS = worker, leaseUntilMS
		row.RowVersion++
		row.UpdatedAtMS = nowMS
		return row.dto()
	}
	return nil, biz.ErrNoWork
}

func (s *Store) RenewTaskLease(
	ctx context.Context, taskID, worker string, nowMS, leaseUntilMS int64,
) (bool, error) {
	result, err := s.db.ExecContext(ctx, `UPDATE agent_tasks
 SET lease_until_ms=?,updated_at_ms=?
 WHERE task_id=? AND lease_owner=? AND stop_requested=0
   AND state IN (?,?,?)`,
		leaseUntilMS, nowMS, taskID, worker,
		biz.TaskStateCreated, biz.TaskStateWaitingReview, biz.TaskStateRunning,
	)
	if err != nil {
		return false, err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, err
	}
	return affected == 1, nil
}

func (s *Store) SaveTask(
	ctx context.Context, task *biz.Task, expectedVersion int64,
) (*biz.Task, error) {
	planJSON, err := json.Marshal(task.Plan)
	if err != nil {
		return nil, err
	}
	stepsJSON, err := json.Marshal(task.Steps)
	if err != nil {
		return nil, err
	}
	resultJSON, err := json.Marshal(task.Result)
	if err != nil {
		return nil, err
	}
	result, err := s.db.ExecContext(ctx, `UPDATE agent_tasks SET
 state=?,plan_json=?,plan_hash=?,steps_json=?,result_json=?,result_status=?,error_code=?,
 retry_count=?,stop_requested=?,authorization_version=?,lease_owner=?,lease_until_ms=?,
 updated_at_ms=?,row_version=row_version+1
 WHERE task_id=? AND row_version=?`, task.State, string(planJSON), task.PlanHash,
		string(stepsJSON), string(resultJSON), task.ResultStatus, task.ErrorCode,
		task.RetryCount, task.StopRequested, task.AuthorizationVersion,
		task.LeaseOwner, task.LeaseUntilMS, task.UpdatedAtMS, task.TaskID, expectedVersion)
	if err != nil {
		return nil, err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return nil, err
	}
	if affected != 1 {
		return nil, biz.ErrVersionConflict
	}
	task.Version = expectedVersion + 1
	return s.GetTask(ctx, task.TaskID)
}

type authorizationRow struct {
	AuthorizationID       string `db:"authorization_id"`
	FunctionKind          string `db:"function_kind"`
	State                 string `db:"state"`
	HospitalID            string `db:"hospital_id"`
	DepartmentID          string `db:"department_id"`
	WardID                string `db:"ward_id"`
	NurseStationID        string `db:"nurse_station_id"`
	AllowedStationsJSON   []byte `db:"allowed_nurse_station_ids_json"`
	AssignedStaffID       string `db:"assigned_staff_id"`
	ResponsibleDepartment string `db:"responsible_department"`
	ResponsibleActorID    string `db:"responsible_actor_id"`
	CreatedBy             string `db:"created_by"`
	MaxActionsPerBatch    int    `db:"max_actions_per_batch"`
	ValidFromMS           int64  `db:"valid_from_ms"`
	ValidUntilMS          int64  `db:"valid_until_ms"`
	LastRunAtMS           int64  `db:"last_run_at_ms"`
	RequestID             string `db:"request_id"`
	CreatedAtMS           int64  `db:"created_at_ms"`
	UpdatedAtMS           int64  `db:"updated_at_ms"`
	RowVersion            int64  `db:"row_version"`
}

const authorizationSelect = `SELECT authorization_id,function_kind,state,hospital_id,
 department_id,ward_id,nurse_station_id,allowed_nurse_station_ids_json,
 assigned_staff_id,responsible_department,
 responsible_actor_id,created_by,max_actions_per_batch,valid_from_ms,valid_until_ms,
 last_run_at_ms,request_id,created_at_ms,updated_at_ms,row_version
 FROM continuous_authorizations`

func (r authorizationRow) dto() *biz.ContinuousAuthorization {
	var allowed []string
	_ = json.Unmarshal(r.AllowedStationsJSON, &allowed)
	return &biz.ContinuousAuthorization{
		AuthorizationID: r.AuthorizationID, FunctionKind: r.FunctionKind, State: r.State,
		HospitalID: r.HospitalID, DepartmentID: r.DepartmentID, WardID: r.WardID,
		NurseStationID: r.NurseStationID, AssignedStaffID: r.AssignedStaffID,
		AllowedNurseStationIDs: allowed,
		ResponsibleDepartment:  r.ResponsibleDepartment,
		ResponsibleActorID:     r.ResponsibleActorID, CreatedBy: r.CreatedBy,
		MaxActionsPerBatch: r.MaxActionsPerBatch, ValidFromMS: r.ValidFromMS,
		ValidUntilMS: r.ValidUntilMS, LastRunAtMS: r.LastRunAtMS,
		RequestID: r.RequestID, CreatedAtMS: r.CreatedAtMS,
		UpdatedAtMS: r.UpdatedAtMS, Version: r.RowVersion,
	}
}

func (s *Store) CreateAuthorization(
	ctx context.Context, auth *biz.ContinuousAuthorization,
) (*biz.ContinuousAuthorization, error) {
	if existing, err := s.getAuthorizationByRequest(ctx, auth.RequestID); err == nil {
		return existing, nil
	} else if !errors.Is(err, biz.ErrNotFound) {
		return nil, err
	}
	if auth.Version == 0 {
		auth.Version = 1
	}
	if len(auth.AllowedNurseStationIDs) == 0 {
		auth.AllowedNurseStationIDs = []string{auth.NurseStationID}
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO continuous_authorizations
 (authorization_id,function_kind,state,hospital_id,department_id,ward_id,nurse_station_id,
 allowed_nurse_station_ids_json,assigned_staff_id,responsible_department,responsible_actor_id,created_by,
 max_actions_per_batch,valid_from_ms,valid_until_ms,last_run_at_ms,request_id,
 created_at_ms,updated_at_ms,row_version)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		auth.AuthorizationID, auth.FunctionKind, auth.State, auth.HospitalID,
		auth.DepartmentID, auth.WardID, auth.NurseStationID,
		defaultJSON(mustMarshalStrings(auth.AllowedNurseStationIDs)),
		auth.AssignedStaffID,
		auth.ResponsibleDepartment, auth.ResponsibleActorID, auth.CreatedBy,
		auth.MaxActionsPerBatch, auth.ValidFromMS, auth.ValidUntilMS, auth.LastRunAtMS,
		auth.RequestID, auth.CreatedAtMS, auth.UpdatedAtMS, auth.Version)
	if err != nil {
		if existing, getErr := s.getAuthorizationByRequest(ctx, auth.RequestID); getErr == nil {
			return existing, nil
		}
		return nil, err
	}
	return s.GetAuthorization(ctx, auth.AuthorizationID)
}

func mustMarshalStrings(values []string) string {
	raw, _ := json.Marshal(values)
	return string(raw)
}

func (s *Store) getAuthorizationByRequest(
	ctx context.Context, requestID string,
) (*biz.ContinuousAuthorization, error) {
	var row authorizationRow
	if err := sqlx.GetContext(ctx, s.db, &row, authorizationSelect+
		" WHERE request_id=?", requestID); err != nil {
		return nil, mapNotFound(err)
	}
	return row.dto(), nil
}

func (s *Store) GetAuthorization(
	ctx context.Context, id string,
) (*biz.ContinuousAuthorization, error) {
	var row authorizationRow
	if err := sqlx.GetContext(ctx, s.db, &row, authorizationSelect+
		" WHERE authorization_id=?", id); err != nil {
		return nil, mapNotFound(err)
	}
	return row.dto(), nil
}

func (s *Store) ListAuthorizations(
	ctx context.Context, filter biz.AuthorizationFilter,
) ([]*biz.ContinuousAuthorization, error) {
	query := authorizationSelect + " WHERE 1=1"
	args := make([]any, 0, 3)
	if filter.State != "" {
		query += " AND state=?"
		args = append(args, filter.State)
	}
	if filter.WardID != "" {
		query += " AND ward_id=?"
		args = append(args, filter.WardID)
	}
	if filter.ResponsibleActorID != "" {
		query += " AND responsible_actor_id=?"
		args = append(args, filter.ResponsibleActorID)
	}
	query += " ORDER BY created_at_ms DESC,authorization_id DESC LIMIT ? OFFSET ?"
	limit := filter.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 100 {
		limit = 100
	}
	args = append(args, limit, max(filter.Offset, 0))
	var rows []authorizationRow
	if err := sqlx.SelectContext(ctx, s.db, &rows, query, args...); err != nil {
		return nil, err
	}
	out := make([]*biz.ContinuousAuthorization, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.dto())
	}
	return out, nil
}

func (s *Store) SaveAuthorization(
	ctx context.Context, auth *biz.ContinuousAuthorization, expectedVersion int64,
) (*biz.ContinuousAuthorization, error) {
	result, err := s.db.ExecContext(ctx, `UPDATE continuous_authorizations SET
 state=?,last_run_at_ms=?,updated_at_ms=?,row_version=row_version+1
 WHERE authorization_id=? AND row_version=?`, auth.State, auth.LastRunAtMS,
		auth.UpdatedAtMS, auth.AuthorizationID, expectedVersion)
	if err != nil {
		return nil, err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return nil, err
	}
	if affected != 1 {
		return nil, biz.ErrVersionConflict
	}
	auth.Version = expectedVersion + 1
	return s.GetAuthorization(ctx, auth.AuthorizationID)
}

type reviewRow struct {
	ReviewID     string `db:"review_id"`
	TaskID       string `db:"task_id"`
	PlanHash     string `db:"plan_hash"`
	RiskLevel    string `db:"risk_level"`
	ReviewerKind string `db:"reviewer_kind"`
	ReviewerID   string `db:"reviewer_id"`
	SessionID    string `db:"session_id"`
	Decision     string `db:"decision"`
	Reason       string `db:"reason"`
	ChecksJSON   string `db:"checks_json"`
	CreatedAtMS  int64  `db:"created_at_ms"`
}

func (r reviewRow) dto() *biz.ReviewRecord {
	return &biz.ReviewRecord{
		ReviewID: r.ReviewID, TaskID: r.TaskID, PlanHash: r.PlanHash,
		RiskLevel: r.RiskLevel, ReviewerKind: r.ReviewerKind,
		ReviewerID: r.ReviewerID, SessionID: r.SessionID, Decision: r.Decision,
		Reason: r.Reason, ChecksJSON: r.ChecksJSON, CreatedAtMS: r.CreatedAtMS,
	}
}

func (s *Store) SaveReview(
	ctx context.Context, review *biz.ReviewRecord,
) (*biz.ReviewRecord, error) {
	err := s.withTx(ctx, func(tx *sqlx.Tx) error {
		var existing string
		err := tx.GetContext(ctx, &existing, `SELECT review_id FROM agent_reviews
 WHERE task_id=? AND plan_hash=?`, review.TaskID, review.PlanHash)
		if errors.Is(err, sql.ErrNoRows) {
			_, err = tx.ExecContext(ctx, `INSERT INTO agent_reviews
 (review_id,task_id,plan_hash,risk_level,reviewer_kind,reviewer_id,session_id,
 decision,reason,checks_json,created_at_ms) VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
				review.ReviewID, review.TaskID, review.PlanHash, review.RiskLevel,
				review.ReviewerKind, review.ReviewerID, review.SessionID,
				review.Decision, review.Reason, defaultJSON(review.ChecksJSON),
				review.CreatedAtMS)
			return err
		}
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE agent_reviews SET
 decision=?,reason=?,checks_json=?,created_at_ms=? WHERE review_id=?`,
			review.Decision, review.Reason, defaultJSON(review.ChecksJSON),
			review.CreatedAtMS, existing)
		return err
	})
	if err != nil {
		return nil, err
	}
	return s.GetReview(ctx, review.TaskID, review.PlanHash)
}

func (s *Store) GetReview(
	ctx context.Context, taskID, planHash string,
) (*biz.ReviewRecord, error) {
	var row reviewRow
	if err := sqlx.GetContext(ctx, s.db, &row, `SELECT review_id,task_id,plan_hash,
 risk_level,reviewer_kind,reviewer_id,session_id,decision,reason,checks_json,created_at_ms
 FROM agent_reviews WHERE task_id=? AND plan_hash=?`, taskID, planHash); err != nil {
		return nil, mapNotFound(err)
	}
	return row.dto(), nil
}

type actionRow struct {
	TaskID         string `db:"task_id"`
	ActionID       string `db:"action_id"`
	CapabilityID   string `db:"capability_id"`
	IdempotencyKey string `db:"idempotency_key"`
	GrantID        string `db:"grant_id"`
	State          string `db:"state"`
	ResultJSON     string `db:"result_json"`
	CreatedAtMS    int64  `db:"created_at_ms"`
	UpdatedAtMS    int64  `db:"updated_at_ms"`
}

func (r actionRow) dto() *biz.ActionRecord {
	return &biz.ActionRecord{
		TaskID: r.TaskID, ActionID: r.ActionID, CapabilityID: r.CapabilityID,
		IdempotencyKey: r.IdempotencyKey, GrantID: r.GrantID, State: r.State,
		ResultJSON: r.ResultJSON, CreatedAtMS: r.CreatedAtMS, UpdatedAtMS: r.UpdatedAtMS,
	}
}

func (s *Store) GetAction(
	ctx context.Context, idempotencyKey string,
) (*biz.ActionRecord, error) {
	var row actionRow
	if err := sqlx.GetContext(ctx, s.db, &row, `SELECT task_id,action_id,
 capability_id,idempotency_key,grant_id,state,result_json,created_at_ms,updated_at_ms
 FROM agent_actions WHERE idempotency_key=?`, idempotencyKey); err != nil {
		return nil, mapNotFound(err)
	}
	return row.dto(), nil
}

func (s *Store) SaveAction(
	ctx context.Context, action *biz.ActionRecord,
) (*biz.ActionRecord, error) {
	if existing, err := s.GetAction(ctx, action.IdempotencyKey); err == nil {
		return existing, nil
	} else if !errors.Is(err, biz.ErrNotFound) {
		return nil, err
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO agent_actions
 (task_id,action_id,capability_id,idempotency_key,grant_id,state,result_json,
 created_at_ms,updated_at_ms) VALUES(?,?,?,?,?,?,?,?,?)`,
		action.TaskID, action.ActionID, action.CapabilityID, action.IdempotencyKey,
		action.GrantID, action.State, defaultJSON(action.ResultJSON),
		action.CreatedAtMS, action.UpdatedAtMS)
	if err != nil {
		if existing, getErr := s.GetAction(ctx, action.IdempotencyKey); getErr == nil {
			return existing, nil
		}
		return nil, err
	}
	return s.GetAction(ctx, action.IdempotencyKey)
}

func (s *Store) AppendAudit(ctx context.Context, event biz.AuditEvent) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO agent_audits
 (entity_type,entity_id,action,actor_id,delegation_id,authorization_id,payload_json,created_at_ms)
 VALUES(?,?,?,?,?,?,?,?)`, event.EntityType, event.EntityID, event.Action,
		event.ActorID, event.DelegationID, event.AuthorizationID,
		defaultJSON(event.PayloadJSON), event.CreatedAtMS)
	return err
}

func (s *Store) AppendDeadLetter(ctx context.Context, item biz.DeadLetter) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO agent_dead_letters
 (task_id,action_id,error_code,payload_json,created_at_ms) VALUES(?,?,?,?,?)`,
		item.TaskID, item.ActionID, item.ErrorCode,
		defaultJSON(item.PayloadJSON), item.CreatedAtMS)
	return err
}

func (s *Store) withTx(ctx context.Context, fn func(*sqlx.Tx) error) error {
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func mapNotFound(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return biz.ErrNotFound
	}
	return err
}

func defaultJSON(value string) string {
	if strings.TrimSpace(value) == "" {
		return "{}"
	}
	return value
}
