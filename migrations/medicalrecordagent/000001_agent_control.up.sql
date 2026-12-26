CREATE TABLE IF NOT EXISTS agent_delegations (
  delegation_id VARCHAR(64) PRIMARY KEY,
  task_id VARCHAR(64) NOT NULL UNIQUE,
  actor_id VARCHAR(64) NOT NULL,
  actor_role VARCHAR(32) NOT NULL,
  hospital_id VARCHAR(64) NOT NULL DEFAULT '',
  department_id VARCHAR(64) NOT NULL DEFAULT '',
  ward_id VARCHAR(64) NOT NULL DEFAULT '',
  shift_id VARCHAR(64) NOT NULL DEFAULT '',
  capabilities_json JSON NOT NULL,
  scope_json JSON NOT NULL,
  expires_at_ms BIGINT NOT NULL,
  created_at_ms BIGINT NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS agent_tasks (
  task_id VARCHAR(64) PRIMARY KEY,
  kind VARCHAR(64) NOT NULL,
  state VARCHAR(32) NOT NULL,
  goal TEXT NOT NULL,
  actor_id VARCHAR(64) NOT NULL,
  actor_role VARCHAR(32) NOT NULL,
  hospital_id VARCHAR(64) NOT NULL DEFAULT '',
  department_id VARCHAR(64) NOT NULL DEFAULT '',
  ward_id VARCHAR(64) NOT NULL DEFAULT '',
  shift_id VARCHAR(64) NOT NULL DEFAULT '',
  patient_id VARCHAR(64) NOT NULL DEFAULT '',
  encounter_no VARCHAR(64) NOT NULL DEFAULT '',
  delegation_id VARCHAR(64) NOT NULL DEFAULT '',
  authorization_id VARCHAR(64) NOT NULL DEFAULT '',
  authorization_version BIGINT NOT NULL DEFAULT 0,
  plan_json JSON NOT NULL,
  plan_hash VARCHAR(64) NOT NULL,
  steps_json JSON NOT NULL,
  result_json JSON NOT NULL,
  result_status VARCHAR(64) NOT NULL DEFAULT '',
  error_code VARCHAR(64) NOT NULL DEFAULT '',
  retry_count INT NOT NULL DEFAULT 0,
  stop_requested TINYINT(1) NOT NULL DEFAULT 0,
  idempotency_key VARCHAR(128) NOT NULL UNIQUE,
  lease_owner VARCHAR(128) NOT NULL DEFAULT '',
  lease_until_ms BIGINT NOT NULL DEFAULT 0,
  created_at_ms BIGINT NOT NULL,
  updated_at_ms BIGINT NOT NULL,
  row_version BIGINT NOT NULL,
  KEY idx_agent_tasks_claim (state,stop_requested,lease_until_ms,updated_at_ms),
  KEY idx_agent_tasks_actor (actor_id,created_at_ms),
  KEY idx_agent_tasks_authorization (authorization_id,state)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS continuous_authorizations (
  authorization_id VARCHAR(64) PRIMARY KEY,
  function_kind VARCHAR(64) NOT NULL,
  state VARCHAR(32) NOT NULL,
  hospital_id VARCHAR(64) NOT NULL,
  department_id VARCHAR(64) NOT NULL,
  ward_id VARCHAR(64) NOT NULL,
  nurse_station_id VARCHAR(64) NOT NULL,
  assigned_staff_id VARCHAR(64) NOT NULL,
  responsible_department VARCHAR(64) NOT NULL,
  responsible_actor_id VARCHAR(64) NOT NULL,
  created_by VARCHAR(64) NOT NULL,
  max_actions_per_batch INT NOT NULL,
  valid_from_ms BIGINT NOT NULL,
  valid_until_ms BIGINT NOT NULL DEFAULT 0,
  last_run_at_ms BIGINT NOT NULL DEFAULT 0,
  request_id VARCHAR(128) NOT NULL UNIQUE,
  created_at_ms BIGINT NOT NULL,
  updated_at_ms BIGINT NOT NULL,
  row_version BIGINT NOT NULL,
  KEY idx_continuous_authorizations_due (state,valid_from_ms,valid_until_ms,last_run_at_ms)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS agent_reviews (
  review_id VARCHAR(64) PRIMARY KEY,
  task_id VARCHAR(64) NOT NULL,
  plan_hash VARCHAR(64) NOT NULL,
  risk_level VARCHAR(8) NOT NULL,
  reviewer_kind VARCHAR(64) NOT NULL,
  reviewer_id VARCHAR(128) NOT NULL,
  session_id VARCHAR(128) NOT NULL,
  decision VARCHAR(32) NOT NULL,
  reason VARCHAR(1000) NOT NULL,
  checks_json JSON NOT NULL,
  created_at_ms BIGINT NOT NULL,
  UNIQUE KEY uniq_agent_review_plan (task_id,plan_hash)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS agent_actions (
  task_id VARCHAR(64) NOT NULL,
  action_id VARCHAR(64) NOT NULL,
  capability_id VARCHAR(128) NOT NULL,
  idempotency_key VARCHAR(191) NOT NULL UNIQUE,
  grant_id VARCHAR(64) NOT NULL,
  state VARCHAR(32) NOT NULL,
  result_json JSON NOT NULL,
  created_at_ms BIGINT NOT NULL,
  updated_at_ms BIGINT NOT NULL,
  PRIMARY KEY (task_id,action_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS agent_audits (
  audit_id BIGINT PRIMARY KEY AUTO_INCREMENT,
  entity_type VARCHAR(64) NOT NULL,
  entity_id VARCHAR(64) NOT NULL,
  action VARCHAR(64) NOT NULL,
  actor_id VARCHAR(128) NOT NULL,
  delegation_id VARCHAR(64) NOT NULL DEFAULT '',
  authorization_id VARCHAR(64) NOT NULL DEFAULT '',
  payload_json JSON NOT NULL,
  created_at_ms BIGINT NOT NULL,
  KEY idx_agent_audits_entity (entity_type,entity_id,created_at_ms)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS agent_dead_letters (
  dead_letter_id BIGINT PRIMARY KEY AUTO_INCREMENT,
  task_id VARCHAR(64) NOT NULL,
  action_id VARCHAR(64) NOT NULL DEFAULT '',
  error_code VARCHAR(64) NOT NULL,
  payload_json JSON NOT NULL,
  created_at_ms BIGINT NOT NULL,
  KEY idx_agent_dead_letters_task (task_id,created_at_ms)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
