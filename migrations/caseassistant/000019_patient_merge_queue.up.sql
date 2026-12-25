CREATE TABLE IF NOT EXISTS patient_merge_candidates (
    candidate_id VARCHAR(64) PRIMARY KEY,
    source_patient_id VARCHAR(64) NOT NULL,
    target_patient_id VARCHAR(64) NOT NULL,
    reason VARCHAR(1000) NOT NULL,
    evidence_json JSON NOT NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'PENDING',
    row_version BIGINT NOT NULL DEFAULT 1,
    decision_reason VARCHAR(1000) NOT NULL DEFAULT '',
    secondary_actor_id VARCHAR(64) NOT NULL DEFAULT '',
    decided_by VARCHAR(64) NOT NULL DEFAULT '',
    decided_at_ms BIGINT NOT NULL DEFAULT 0,
    request_id VARCHAR(128) NOT NULL,
    created_by VARCHAR(64) NOT NULL,
    created_at_ms BIGINT NOT NULL,
    active_slot TINYINT GENERATED ALWAYS AS (CASE WHEN status='PENDING' THEN 1 ELSE NULL END) STORED,
    UNIQUE KEY uk_patient_merge_request (request_id),
    UNIQUE KEY uk_patient_merge_pending (source_patient_id, target_patient_id, active_slot),
    INDEX idx_patient_merge_status (status, created_at_ms DESC),
    CHECK (source_patient_id <> target_patient_id),
    CHECK (status IN ('PENDING','APPROVED','REJECTED')),
    CHECK (row_version >= 1)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS patient_merge_aliases (
    source_patient_id VARCHAR(64) PRIMARY KEY,
    target_patient_id VARCHAR(64) NOT NULL,
    candidate_id VARCHAR(64) NOT NULL,
    approved_by VARCHAR(64) NOT NULL,
    secondary_actor_id VARCHAR(64) NOT NULL,
    approved_at_ms BIGINT NOT NULL,
    UNIQUE KEY uk_patient_merge_alias_candidate (candidate_id),
    INDEX idx_patient_merge_alias_target (target_patient_id),
    CHECK (source_patient_id <> target_patient_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;
