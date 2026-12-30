CREATE TABLE IF NOT EXISTS case_revisions (
    revision_id VARCHAR(64) PRIMARY KEY,
    case_no VARCHAR(64) NOT NULL,
    version BIGINT NOT NULL,
    source_type VARCHAR(32) NOT NULL,
    actor_id VARCHAR(64) NOT NULL,
    reason VARCHAR(500) NOT NULL DEFAULT '',
    changed_fields_json JSON NOT NULL,
    before_json JSON NOT NULL,
    after_json JSON NOT NULL,
    request_id VARCHAR(128) NOT NULL DEFAULT '',
    created_at_ms BIGINT NOT NULL,
    UNIQUE KEY uk_case_revision_version (case_no, version),
    INDEX idx_case_revisions_case (case_no, version DESC)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

INSERT IGNORE INTO case_revisions
 (revision_id,case_no,version,source_type,actor_id,reason,changed_fields_json,
  before_json,after_json,request_id,created_at_ms)
SELECT
 r.revision_id,c.case_no,r.version,r.source_type,r.actor_id,r.reason,
 r.changed_fields_json,r.before_json,r.after_json,r.request_id,r.created_at_ms
FROM inpatient_cases c
JOIN JSON_TABLE(
    COALESCE(c.revisions_json, JSON_ARRAY()),
    '$[*]' COLUMNS (
        revision_id VARCHAR(64) PATH '$.revision_id',
        version BIGINT PATH '$.version',
        source_type VARCHAR(32) PATH '$.source_type',
        actor_id VARCHAR(64) PATH '$.actor_id',
        reason VARCHAR(500) PATH '$.reason',
        changed_fields_json TEXT PATH '$.changed_fields_json',
        before_json TEXT PATH '$.before_json',
        after_json TEXT PATH '$.after_json',
        request_id VARCHAR(128) PATH '$.request_id',
        created_at_ms BIGINT PATH '$.created_at_ms'
    )
) r;

CREATE TABLE IF NOT EXISTS icd_mapping_revisions (
    revision_id VARCHAR(64) PRIMARY KEY,
    mapping_id VARCHAR(64) NOT NULL,
    encounter_no VARCHAR(64) NOT NULL,
    before_code VARCHAR(64) NOT NULL,
    after_code VARCHAR(64) NOT NULL,
    before_catalog_version VARCHAR(64) NOT NULL,
    after_catalog_version VARCHAR(64) NOT NULL,
    before_status VARCHAR(32) NOT NULL,
    after_status VARCHAR(32) NOT NULL,
    actor_id VARCHAR(64) NOT NULL,
    reason VARCHAR(500) NOT NULL,
    request_id VARCHAR(128) NOT NULL,
    created_at_ms BIGINT NOT NULL,
    INDEX idx_icd_mapping_revisions (mapping_id, created_at_ms DESC)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

INSERT IGNORE INTO icd_mapping_revisions
 (revision_id,mapping_id,encounter_no,before_code,after_code,
  before_catalog_version,after_catalog_version,before_status,after_status,
  actor_id,reason,request_id,created_at_ms)
SELECT
 r.revision_id,m.mapping_id,m.encounter_no,r.before_code,r.after_code,
 r.before_catalog_version,r.after_catalog_version,r.before_status,r.after_status,
 r.actor_id,r.reason,r.request_id,r.created_at_ms
FROM icd_mappings m
JOIN JSON_TABLE(
    COALESCE(m.revisions_json, JSON_ARRAY()),
    '$[*]' COLUMNS (
        revision_id VARCHAR(64) PATH '$.revision_id',
        before_code VARCHAR(64) PATH '$.before_code',
        after_code VARCHAR(64) PATH '$.after_code',
        before_catalog_version VARCHAR(64) PATH '$.before_catalog_version',
        after_catalog_version VARCHAR(64) PATH '$.after_catalog_version',
        before_status VARCHAR(32) PATH '$.before_status',
        after_status VARCHAR(32) PATH '$.after_status',
        actor_id VARCHAR(64) PATH '$.actor_id',
        reason VARCHAR(500) PATH '$.reason',
        request_id VARCHAR(128) PATH '$.request_id',
        created_at_ms BIGINT PATH '$.created_at_ms'
    )
) r;

SET @drop_case_revisions = (
    SELECT IF(
        COUNT(*) > 0,
        'ALTER TABLE inpatient_cases DROP COLUMN revisions_json',
        'SELECT 1'
    )
    FROM information_schema.COLUMNS
    WHERE TABLE_SCHEMA=DATABASE()
      AND TABLE_NAME='inpatient_cases'
      AND COLUMN_NAME='revisions_json'
);
PREPARE drop_case_revisions FROM @drop_case_revisions;
EXECUTE drop_case_revisions;
DEALLOCATE PREPARE drop_case_revisions;

SET @drop_icd_revisions = (
    SELECT IF(
        COUNT(*) > 0,
        'ALTER TABLE icd_mappings DROP COLUMN revisions_json',
        'SELECT 1'
    )
    FROM information_schema.COLUMNS
    WHERE TABLE_SCHEMA=DATABASE()
      AND TABLE_NAME='icd_mappings'
      AND COLUMN_NAME='revisions_json'
);
PREPARE drop_icd_revisions FROM @drop_icd_revisions;
EXECUTE drop_icd_revisions;
DEALLOCATE PREPARE drop_icd_revisions;
