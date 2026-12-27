CREATE TABLE agent_delegations (
  delegation_id TEXT PRIMARY KEY,
  task_id TEXT NOT NULL UNIQUE,
  actor_id TEXT NOT NULL,
  actor_role TEXT NOT NULL,
  hospital_id TEXT NOT NULL DEFAULT '',
  department_id TEXT NOT NULL DEFAULT '',
  ward_id TEXT NOT NULL DEFAULT '',
  shift_id TEXT NOT NULL DEFAULT '',
  capabilities_json TEXT NOT NULL,
  scope_json TEXT NOT NULL,
  expires_at_ms INTEGER NOT NULL,
  created_at_ms INTEGER NOT NULL
);

CREATE TABLE agent_tasks (
  task_id TEXT PRIMARY KEY,
  kind TEXT NOT NULL,
  state TEXT NOT NULL,
  goal TEXT NOT NULL,
  actor_id TEXT NOT NULL,
  actor_role TEXT NOT NULL,
  hospital_id TEXT NOT NULL DEFAULT '',
  department_id TEXT NOT NULL DEFAULT '',
  ward_id TEXT NOT NULL DEFAULT '',
  shift_id TEXT NOT NULL DEFAULT '',
  patient_id TEXT NOT NULL DEFAULT '',
  encounter_no TEXT NOT NULL DEFAULT '',
  delegation_id TEXT NOT NULL DEFAULT '',
  authorization_id TEXT NOT NULL DEFAULT '',
  authorization_version INTEGER NOT NULL DEFAULT 0,
  plan_json TEXT NOT NULL,
  plan_hash TEXT NOT NULL,
  steps_json TEXT NOT NULL,
  result_json TEXT NOT NULL,
  result_status TEXT NOT NULL DEFAULT '',
  error_code TEXT NOT NULL DEFAULT '',
  retry_count INTEGER NOT NULL DEFAULT 0,
  stop_requested INTEGER NOT NULL DEFAULT 0,
  idempotency_key TEXT NOT NULL UNIQUE,
  lease_owner TEXT NOT NULL DEFAULT '',
  lease_until_ms INTEGER NOT NULL DEFAULT 0,
  created_at_ms INTEGER NOT NULL,
  updated_at_ms INTEGER NOT NULL,
  row_version INTEGER NOT NULL
);

CREATE INDEX idx_agent_tasks_claim
  ON agent_tasks(state, stop_requested, lease_until_ms, updated_at_ms);
CREATE INDEX idx_agent_tasks_actor
  ON agent_tasks(actor_id, created_at_ms DESC);
CREATE INDEX idx_agent_tasks_authorization
  ON agent_tasks(authorization_id, state);

CREATE TABLE continuous_authorizations (
  authorization_id TEXT PRIMARY KEY,
  function_kind TEXT NOT NULL,
  state TEXT NOT NULL,
  hospital_id TEXT NOT NULL,
  department_id TEXT NOT NULL,
  ward_id TEXT NOT NULL,
  nurse_station_id TEXT NOT NULL,
  allowed_nurse_station_ids_json TEXT NOT NULL DEFAULT '[]',
  assigned_staff_id TEXT NOT NULL,
  responsible_department TEXT NOT NULL,
  responsible_actor_id TEXT NOT NULL,
  created_by TEXT NOT NULL,
  max_actions_per_batch INTEGER NOT NULL,
  valid_from_ms INTEGER NOT NULL,
  valid_until_ms INTEGER NOT NULL DEFAULT 0,
  last_run_at_ms INTEGER NOT NULL DEFAULT 0,
  request_id TEXT NOT NULL UNIQUE,
  created_at_ms INTEGER NOT NULL,
  updated_at_ms INTEGER NOT NULL,
  row_version INTEGER NOT NULL
);

CREATE TABLE agent_reviews (
  review_id TEXT PRIMARY KEY,
  task_id TEXT NOT NULL,
  plan_hash TEXT NOT NULL,
  risk_level TEXT NOT NULL,
  reviewer_kind TEXT NOT NULL,
  reviewer_id TEXT NOT NULL,
  session_id TEXT NOT NULL,
  decision TEXT NOT NULL,
  reason TEXT NOT NULL,
  checks_json TEXT NOT NULL,
  created_at_ms INTEGER NOT NULL,
  UNIQUE(task_id, plan_hash)
);

CREATE TABLE agent_actions (
  task_id TEXT NOT NULL,
  action_id TEXT NOT NULL,
  capability_id TEXT NOT NULL,
  idempotency_key TEXT NOT NULL UNIQUE,
  grant_id TEXT NOT NULL,
  state TEXT NOT NULL,
  result_json TEXT NOT NULL,
  created_at_ms INTEGER NOT NULL,
  updated_at_ms INTEGER NOT NULL,
  PRIMARY KEY(task_id, action_id)
);

CREATE TABLE agent_audits (
  audit_id INTEGER PRIMARY KEY AUTOINCREMENT,
  entity_type TEXT NOT NULL,
  entity_id TEXT NOT NULL,
  action TEXT NOT NULL,
  actor_id TEXT NOT NULL,
  delegation_id TEXT NOT NULL DEFAULT '',
  authorization_id TEXT NOT NULL DEFAULT '',
  payload_json TEXT NOT NULL,
  created_at_ms INTEGER NOT NULL
);

CREATE TABLE agent_dead_letters (
  dead_letter_id INTEGER PRIMARY KEY AUTOINCREMENT,
  task_id TEXT NOT NULL,
  action_id TEXT NOT NULL DEFAULT '',
  error_code TEXT NOT NULL,
  payload_json TEXT NOT NULL,
  created_at_ms INTEGER NOT NULL
);

CREATE TABLE agent_event_receipts (
  event_id TEXT PRIMARY KEY,
  topic TEXT NOT NULL,
  aggregate_type TEXT NOT NULL,
  aggregate_id TEXT NOT NULL,
  event_type TEXT NOT NULL,
  state TEXT NOT NULL,
  attempts INTEGER NOT NULL,
  authorization_count INTEGER NOT NULL DEFAULT 0,
  last_error TEXT NOT NULL DEFAULT '',
  received_at_ms INTEGER NOT NULL,
  processed_at_ms INTEGER NOT NULL DEFAULT 0,
  updated_at_ms INTEGER NOT NULL
);

CREATE INDEX idx_agent_event_received
  ON agent_event_receipts(received_at_ms DESC);
CREATE INDEX idx_agent_event_state
  ON agent_event_receipts(state, updated_at_ms);

CREATE TABLE agent_reconciliations (
  reconciliation_id TEXT PRIMARY KEY,
  task_id TEXT NOT NULL,
  action_id TEXT NOT NULL,
  capability_id TEXT NOT NULL,
  expected_fact_hash TEXT NOT NULL,
  observed_fact_hash TEXT NOT NULL DEFAULT '',
  state TEXT NOT NULL,
  drift_code TEXT NOT NULL DEFAULT '',
  evidence_json TEXT NOT NULL,
  started_at_ms INTEGER NOT NULL,
  completed_at_ms INTEGER NOT NULL DEFAULT 0,
  request_id TEXT NOT NULL UNIQUE
);

CREATE INDEX idx_agent_reconciliation_task
  ON agent_reconciliations(task_id, started_at_ms DESC);
CREATE INDEX idx_agent_reconciliation_state
  ON agent_reconciliations(state, started_at_ms);

CREATE TABLE agent_l3_review_votes (
  task_id TEXT NOT NULL,
  plan_hash TEXT NOT NULL,
  dimension TEXT NOT NULL,
  reviewer_kind TEXT NOT NULL,
  reviewer_id TEXT NOT NULL,
  session_id TEXT NOT NULL,
  model_name TEXT NOT NULL DEFAULT '',
  prompt_version TEXT NOT NULL,
  decision TEXT NOT NULL,
  reason TEXT NOT NULL,
  checks_json TEXT NOT NULL,
  created_at_ms INTEGER NOT NULL,
  PRIMARY KEY(task_id, plan_hash, dimension),
  UNIQUE(task_id, plan_hash, session_id)
);

CREATE TABLE agent_human_confirmations (
  request_id TEXT PRIMARY KEY,
  task_id TEXT NOT NULL,
  plan_hash TEXT NOT NULL,
  confirmer_id TEXT NOT NULL,
  confirmer_role TEXT NOT NULL,
  hospital_id TEXT NOT NULL,
  department_id TEXT NOT NULL DEFAULT '',
  decision TEXT NOT NULL,
  reason TEXT NOT NULL,
  evidence_hash TEXT NOT NULL,
  authority_version TEXT NOT NULL,
  authority_checked_at_ms INTEGER NOT NULL,
  confirmed_at_ms INTEGER NOT NULL
);

CREATE INDEX idx_agent_human_confirmation_task
  ON agent_human_confirmations(task_id, plan_hash, confirmed_at_ms DESC);

CREATE TABLE agent_emergency_stops (
  stop_id TEXT PRIMARY KEY,
  scope_type TEXT NOT NULL,
  scope_id TEXT NOT NULL,
  hospital_id TEXT NOT NULL,
  capability_id TEXT NOT NULL DEFAULT '',
  authorization_id TEXT NOT NULL DEFAULT '',
  task_id TEXT NOT NULL DEFAULT '',
  state TEXT NOT NULL,
  reason TEXT NOT NULL,
  set_by TEXT NOT NULL,
  set_at_ms INTEGER NOT NULL,
  cleared_by TEXT NOT NULL DEFAULT '',
  cleared_at_ms INTEGER NOT NULL DEFAULT 0,
  request_id TEXT NOT NULL UNIQUE,
  row_version INTEGER NOT NULL DEFAULT 1
);

CREATE INDEX idx_agent_emergency_stop_active
  ON agent_emergency_stops(state, hospital_id, scope_type, scope_id);
CREATE INDEX idx_agent_emergency_stop_task
  ON agent_emergency_stops(state, task_id, authorization_id, capability_id);

CREATE TABLE agent_pilot_metrics (
  governance_id TEXT NOT NULL,
  metric TEXT NOT NULL,
  metric_value INTEGER NOT NULL DEFAULT 0,
  updated_at_ms INTEGER NOT NULL,
  PRIMARY KEY(governance_id, metric)
);
