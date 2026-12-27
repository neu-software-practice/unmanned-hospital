CREATE TABLE IF NOT EXISTS agent_l3_review_votes (
  task_id VARCHAR(64) NOT NULL,
  plan_hash VARCHAR(64) NOT NULL,
  dimension VARCHAR(32) NOT NULL,
  reviewer_kind VARCHAR(64) NOT NULL,
  reviewer_id VARCHAR(128) NOT NULL,
  session_id VARCHAR(128) NOT NULL,
  model_name VARCHAR(128) NOT NULL DEFAULT '',
  prompt_version VARCHAR(128) NOT NULL,
  decision VARCHAR(32) NOT NULL,
  reason VARCHAR(1000) NOT NULL,
  checks_json JSON NOT NULL,
  created_at_ms BIGINT NOT NULL,
  PRIMARY KEY (task_id,plan_hash,dimension),
  UNIQUE KEY uk_agent_l3_review_session (task_id,plan_hash,session_id),
  CHECK (decision IN ('APPROVED','REJECTED','NEEDS_CHANGES')),
  CHECK (dimension IN ('PERMISSION','SAFETY','RESOURCE','RECOVERY'))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS agent_human_confirmations (
  request_id VARCHAR(128) PRIMARY KEY,
  task_id VARCHAR(64) NOT NULL,
  plan_hash VARCHAR(64) NOT NULL,
  confirmer_id VARCHAR(128) NOT NULL,
  confirmer_role VARCHAR(64) NOT NULL,
  hospital_id VARCHAR(64) NOT NULL,
  department_id VARCHAR(64) NOT NULL DEFAULT '',
  decision VARCHAR(32) NOT NULL,
  reason VARCHAR(1000) NOT NULL,
  evidence_hash VARCHAR(64) NOT NULL,
  authority_version VARCHAR(128) NOT NULL,
  authority_checked_at_ms BIGINT NOT NULL,
  confirmed_at_ms BIGINT NOT NULL,
  UNIQUE KEY uk_agent_human_confirmation_plan (task_id,plan_hash,request_id),
  KEY idx_agent_human_confirmation_task (task_id,plan_hash,confirmed_at_ms DESC),
  CHECK (decision IN ('CONFIRMED','REJECTED'))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;
