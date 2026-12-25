CREATE TABLE IF NOT EXISTS document_templates (
    template_id VARCHAR(64) PRIMARY KEY,
    doc_type VARCHAR(64) NOT NULL,
    name VARCHAR(128) NOT NULL,
    standard_profile VARCHAR(64) NOT NULL,
    version INT NOT NULL,
    sections_json JSON NOT NULL,
    due_minutes INT NOT NULL DEFAULT 0,
    published TINYINT NOT NULL DEFAULT 1,
    request_id VARCHAR(128) NOT NULL,
    created_at_ms BIGINT NOT NULL,
    UNIQUE KEY uk_document_template_type_version (doc_type, version),
    UNIQUE KEY uk_document_template_request (request_id),
    INDEX idx_document_template_lookup (doc_type, published, version DESC),
    CHECK (version >= 1),
    CHECK (due_minutes >= 0),
    CHECK (published IN (0, 1))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS inpatient_documents (
    document_id VARCHAR(64) PRIMARY KEY,
    encounter_no VARCHAR(64) NOT NULL,
    case_no VARCHAR(64) NOT NULL,
    patient_id VARCHAR(64) NOT NULL,
    doc_type VARCHAR(64) NOT NULL,
    title VARCHAR(128) NOT NULL,
    template_id VARCHAR(64) NOT NULL,
    template_version INT NOT NULL,
    current_version INT NOT NULL DEFAULT 1,
    status VARCHAR(32) NOT NULL,
    created_by VARCHAR(64) NOT NULL,
    request_id VARCHAR(128) NOT NULL,
    created_at_ms BIGINT NOT NULL,
    updated_at_ms BIGINT NOT NULL,
    UNIQUE KEY uk_document_encounter_type (encounter_no, doc_type),
    UNIQUE KEY uk_document_request (request_id),
    INDEX idx_documents_case (case_no, updated_at_ms DESC),
    INDEX idx_documents_encounter (encounter_no, doc_type),
    CHECK (current_version >= 1),
    CHECK (status IN ('DRAFT', 'GENERATED', 'SUBMITTED', 'SIGNED', 'REVISED', 'ARCHIVED'))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS document_versions (
    version_id VARCHAR(64) PRIMARY KEY,
    document_id VARCHAR(64) NOT NULL,
    version_no INT NOT NULL,
    sections_json JSON NOT NULL,
    narrative TEXT NOT NULL,
    source_type VARCHAR(32) NOT NULL,
    author_id VARCHAR(64) NOT NULL,
    model_provider VARCHAR(64) NOT NULL DEFAULT '',
    model_name VARCHAR(128) NOT NULL DEFAULT '',
    prompt_version VARCHAR(128) NOT NULL DEFAULT '',
    generation_task_id VARCHAR(64) NOT NULL DEFAULT '',
    revision_of_version INT NOT NULL DEFAULT 0,
    reason VARCHAR(500) NOT NULL DEFAULT '',
    citations_json JSON NOT NULL,
    created_at_ms BIGINT NOT NULL,
    UNIQUE KEY uk_document_version (document_id, version_no),
    INDEX idx_document_versions (document_id, version_no DESC),
    CHECK (version_no >= 1),
    CHECK (source_type IN ('MANUAL', 'AI', 'IMPORT', 'SYSTEM'))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS document_signatures (
    signature_id VARCHAR(64) PRIMARY KEY,
    document_id VARCHAR(64) NOT NULL,
    version_id VARCHAR(64) NOT NULL,
    signer_id VARCHAR(64) NOT NULL,
    statement VARCHAR(500) NOT NULL,
    content_hash CHAR(64) NOT NULL,
    signed_at_ms BIGINT NOT NULL,
    request_id VARCHAR(128) NOT NULL,
    UNIQUE KEY uk_signature_version (version_id),
    UNIQUE KEY uk_signature_request (request_id),
    INDEX idx_signatures_document (document_id, signed_at_ms DESC)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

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

CREATE TABLE IF NOT EXISTS document_generation_tasks (
    task_id VARCHAR(64) PRIMARY KEY,
    encounter_no VARCHAR(64) NOT NULL,
    document_id VARCHAR(64) NOT NULL DEFAULT '',
    base_document_version INT NOT NULL DEFAULT 0,
    doc_type VARCHAR(64) NOT NULL,
    template_id VARCHAR(64) NOT NULL,
    template_version INT NOT NULL,
    clinician_notes MEDIUMTEXT NOT NULL,
    prompt_version VARCHAR(128) NOT NULL,
    status VARCHAR(32) NOT NULL DEFAULT 'PENDING',
    requested_by VARCHAR(64) NOT NULL,
    request_id VARCHAR(128) NOT NULL,
    model_provider VARCHAR(64) NOT NULL DEFAULT '',
    model_name VARCHAR(128) NOT NULL DEFAULT '',
    output_json JSON NULL,
    error_code VARCHAR(64) NOT NULL DEFAULT '',
    error_message VARCHAR(500) NOT NULL DEFAULT '',
    result_document_id VARCHAR(64) NOT NULL DEFAULT '',
    result_version_id VARCHAR(64) NOT NULL DEFAULT '',
    attempts INT NOT NULL DEFAULT 0,
    created_at_ms BIGINT NOT NULL,
    started_at_ms BIGINT NOT NULL DEFAULT 0,
    completed_at_ms BIGINT NOT NULL DEFAULT 0,
    updated_at_ms BIGINT NOT NULL,
    UNIQUE KEY uk_generation_request (request_id),
    INDEX idx_generation_queue (status, created_at_ms, task_id),
    INDEX idx_generation_encounter (encounter_no, created_at_ms DESC),
    CHECK (status IN ('PENDING', 'PROCESSING', 'READY', 'FAILED')),
    CHECK (attempts >= 0)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

INSERT IGNORE INTO document_templates
 (template_id,doc_type,name,standard_profile,version,sections_json,due_minutes,published,created_at_ms,request_id)
VALUES
 ('TPL_ADMISSION_RECORD_V1','ADMISSION_RECORD','入院记录模板','DEMO_CASE_V1',1,
  JSON_ARRAY('chief_complaint','present_illness','past_history','personal_history','family_history','physical_exam','preliminary_diagnosis','plan'),
  1440,1,UNIX_TIMESTAMP()*1000,'SEED_TEMPLATE_ADMISSION_V1'),
 ('TPL_FIRST_PROGRESS_NOTE_V1','FIRST_PROGRESS_NOTE','首次病程模板','DEMO_CASE_V1',1,
  JSON_ARRAY('condition_summary','assessment','plan'),
  480,1,UNIX_TIMESTAMP()*1000,'SEED_TEMPLATE_PROGRESS_V1');

-- Backfill pending deadlines for encounters admitted before this migration.
INSERT IGNORE INTO document_deadlines
 (deadline_id,encounter_no,doc_type,template_id,template_version,due_at_ms,status,created_at_ms)
SELECT
 CONCAT('DL_',LEFT(SHA2(CONCAT(e.encounter_no,'|',t.doc_type),256),32)),
 e.encounter_no,
 t.doc_type,
 t.template_id,
 t.version,
 LEAST(IF(e.admitted_at_ms>0,e.admitted_at_ms,e.recorded_at_ms),e.recorded_at_ms)
   + t.due_minutes*60000,
 'PENDING',
 e.recorded_at_ms
FROM inpatient_encounters e
JOIN document_templates t
  ON t.doc_type IN ('ADMISSION_RECORD','FIRST_PROGRESS_NOTE')
 AND t.published=1
 AND t.version=(
   SELECT MAX(t2.version) FROM document_templates t2
   WHERE t2.doc_type=t.doc_type AND t2.published=1
 )
WHERE e.status IN ('ADMITTED','IN_HOSPITAL','DISCHARGE_PENDING','DISCHARGED');
