CREATE TABLE IF NOT EXISTS agent_event_receipts (
  event_id VARCHAR(128) PRIMARY KEY,
  topic VARCHAR(128) NOT NULL,
  aggregate_type VARCHAR(64) NOT NULL,
  aggregate_id VARCHAR(128) NOT NULL,
  event_type VARCHAR(128) NOT NULL,
  state VARCHAR(32) NOT NULL,
  attempts INT NOT NULL,
  authorization_count INT NOT NULL DEFAULT 0,
  last_error VARCHAR(1000) NOT NULL DEFAULT '',
  received_at_ms BIGINT NOT NULL,
  processed_at_ms BIGINT NOT NULL DEFAULT 0,
  updated_at_ms BIGINT NOT NULL,
  KEY idx_agent_event_received (received_at_ms DESC),
  KEY idx_agent_event_state (state,updated_at_ms),
  CHECK (attempts >= 1),
  CHECK (authorization_count >= 0),
  CHECK (state IN ('PROCESSING','PROCESSED'))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS agent_reconciliations (
  reconciliation_id VARCHAR(64) PRIMARY KEY,
  task_id VARCHAR(64) NOT NULL,
  action_id VARCHAR(64) NOT NULL,
  capability_id VARCHAR(128) NOT NULL,
  expected_fact_hash VARCHAR(64) NOT NULL,
  observed_fact_hash VARCHAR(64) NOT NULL DEFAULT '',
  state VARCHAR(32) NOT NULL,
  drift_code VARCHAR(128) NOT NULL DEFAULT '',
  evidence_json JSON NOT NULL,
  started_at_ms BIGINT NOT NULL,
  completed_at_ms BIGINT NOT NULL DEFAULT 0,
  request_id VARCHAR(128) NOT NULL,
  UNIQUE KEY uk_agent_reconciliation_request (request_id),
  KEY idx_agent_reconciliation_task (task_id,started_at_ms DESC),
  KEY idx_agent_reconciliation_state (state,started_at_ms),
  CHECK (state IN ('RUNNING','MATCHED','DRIFT','UPGRADED'))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;
