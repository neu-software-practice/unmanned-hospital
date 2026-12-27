CREATE TABLE IF NOT EXISTS agent_emergency_stops (
  stop_id VARCHAR(64) PRIMARY KEY,
  scope_type VARCHAR(32) NOT NULL,
  scope_id VARCHAR(64) NOT NULL,
  hospital_id VARCHAR(64) NOT NULL,
  capability_id VARCHAR(128) NOT NULL DEFAULT '',
  authorization_id VARCHAR(64) NOT NULL DEFAULT '',
  task_id VARCHAR(64) NOT NULL DEFAULT '',
  state VARCHAR(16) NOT NULL,
  reason VARCHAR(1000) NOT NULL,
  set_by VARCHAR(128) NOT NULL,
  set_at_ms BIGINT NOT NULL,
  cleared_by VARCHAR(128) NOT NULL DEFAULT '',
  cleared_at_ms BIGINT NOT NULL DEFAULT 0,
  request_id VARCHAR(128) NOT NULL UNIQUE,
  row_version BIGINT NOT NULL DEFAULT 1,
  KEY idx_agent_emergency_stop_active
    (state,hospital_id,scope_type,scope_id),
  KEY idx_agent_emergency_stop_task
    (state,task_id,authorization_id,capability_id),
  CHECK (scope_type IN ('HOSPITAL','CAPABILITY','AUTHORIZATION','TASK')),
  CHECK (state IN ('ACTIVE','CLEARED')),
  CHECK (row_version >= 1)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS agent_pilot_metrics (
  governance_id VARCHAR(64) NOT NULL,
  metric VARCHAR(64) NOT NULL,
  metric_value BIGINT NOT NULL DEFAULT 0,
  updated_at_ms BIGINT NOT NULL,
  PRIMARY KEY (governance_id,metric)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;
