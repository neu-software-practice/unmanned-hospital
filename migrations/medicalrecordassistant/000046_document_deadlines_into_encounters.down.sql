CREATE TABLE IF NOT EXISTS document_deadlines (
    deadline_id VARCHAR(64) PRIMARY KEY,
    encounter_no VARCHAR(64) NOT NULL,
    doc_type VARCHAR(64) NOT NULL,
    template_id VARCHAR(64) NOT NULL,
    template_version INT NOT NULL,
    due_at_ms BIGINT NOT NULL,
    status VARCHAR(32) NOT NULL DEFAULT 'PENDING',
    completed_at_ms BIGINT NOT NULL DEFAULT 0,
    completed_document_id VARCHAR(64) NOT NULL DEFAULT '',
    completed_version INT NOT NULL DEFAULT 0,
    created_at_ms BIGINT NOT NULL,
    UNIQUE KEY uk_deadline_encounter_template (encounter_no, template_id, template_version),
    INDEX idx_deadlines_encounter (encounter_no, status, due_at_ms),
    CHECK (status IN ('PENDING', 'COMPLETED'))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

INSERT IGNORE INTO document_deadlines
 (deadline_id,encounter_no,doc_type,template_id,template_version,due_at_ms,status,
  completed_at_ms,completed_document_id,completed_version,created_at_ms)
SELECT
 d.deadline_id,d.encounter_no,d.doc_type,d.template_id,d.template_version,
 d.due_at_ms,d.status,d.completed_at_ms,d.completed_document_id,
 d.completed_version,d.created_at_ms
FROM inpatient_encounters e
JOIN JSON_TABLE(
    COALESCE(e.document_deadlines_json, JSON_ARRAY()),
    '$[*]' COLUMNS (
        deadline_id VARCHAR(64) PATH '$.deadline_id',
        encounter_no VARCHAR(64) PATH '$.encounter_no',
        doc_type VARCHAR(64) PATH '$.doc_type',
        template_id VARCHAR(64) PATH '$.template_id',
        template_version INT PATH '$.template_version',
        due_at_ms BIGINT PATH '$.due_at_ms',
        status VARCHAR(32) PATH '$.status',
        completed_at_ms BIGINT PATH '$.completed_at_ms',
        completed_document_id VARCHAR(64) PATH '$.completed_document_id',
        completed_version INT PATH '$.completed_version',
        created_at_ms BIGINT PATH '$.created_at_ms'
    )
) d;

SET @drop_document_deadlines = (
    SELECT IF(
        COUNT(*) > 0,
        'ALTER TABLE inpatient_encounters DROP COLUMN document_deadlines_json',
        'SELECT 1'
    )
    FROM information_schema.COLUMNS
    WHERE TABLE_SCHEMA=DATABASE()
      AND TABLE_NAME='inpatient_encounters'
      AND COLUMN_NAME='document_deadlines_json'
);
PREPARE drop_document_deadlines FROM @drop_document_deadlines;
EXECUTE drop_document_deadlines;
DEALLOCATE PREPARE drop_document_deadlines;
