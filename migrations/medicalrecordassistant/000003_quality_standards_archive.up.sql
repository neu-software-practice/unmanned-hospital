SET @drop_old_document_status_check = (
    SELECT IF(
        COUNT(*) > 0,
        'ALTER TABLE inpatient_documents DROP CHECK inpatient_documents_chk_2',
        'SELECT 1'
    )
    FROM information_schema.TABLE_CONSTRAINTS
    WHERE CONSTRAINT_SCHEMA=DATABASE()
      AND TABLE_NAME='inpatient_documents'
      AND CONSTRAINT_NAME='inpatient_documents_chk_2'
      AND CONSTRAINT_TYPE='CHECK'
);
PREPARE drop_old_document_status_check FROM @drop_old_document_status_check;
EXECUTE drop_old_document_status_check;
DEALLOCATE PREPARE drop_old_document_status_check;

SET @add_document_status_check = (
    SELECT IF(
        COUNT(*) = 0,
        'ALTER TABLE inpatient_documents ADD CONSTRAINT chk_inpatient_document_status CHECK (status IN (''DRAFT'',''GENERATED'',''QC_BLOCKED'',''READY_TO_SUBMIT'',''SUBMITTED'',''SIGNED'',''REVISED'',''ARCHIVED''))',
        'SELECT 1'
    )
    FROM information_schema.TABLE_CONSTRAINTS
    WHERE CONSTRAINT_SCHEMA=DATABASE()
      AND TABLE_NAME='inpatient_documents'
      AND CONSTRAINT_NAME='chk_inpatient_document_status'
      AND CONSTRAINT_TYPE='CHECK'
);
PREPARE add_document_status_check FROM @add_document_status_check;
EXECUTE add_document_status_check;
DEALLOCATE PREPARE add_document_status_check;

CREATE TABLE IF NOT EXISTS quality_rules (
    rule_id VARCHAR(64) PRIMARY KEY,
    rule_code VARCHAR(64) NOT NULL,
    version INT NOT NULL,
    standard_profile VARCHAR(64) NOT NULL,
    category VARCHAR(64) NOT NULL,
    title VARCHAR(128) NOT NULL,
    description VARCHAR(1000) NOT NULL,
    severity VARCHAR(16) NOT NULL,
    blocking TINYINT NOT NULL DEFAULT 1,
    enabled TINYINT NOT NULL DEFAULT 1,
    config_json JSON NOT NULL,
    demo TINYINT NOT NULL DEFAULT 0,
    created_at_ms BIGINT NOT NULL,
    UNIQUE KEY uk_quality_rule_version (rule_code, version),
    INDEX idx_quality_rules_enabled (standard_profile, enabled, category),
    CHECK (version >= 1),
    CHECK (severity IN ('BLOCKER', 'WARNING', 'INFO')),
    CHECK (blocking IN (0, 1)),
    CHECK (enabled IN (0, 1)),
    CHECK (demo IN (0, 1))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS quality_runs (
    run_id VARCHAR(64) PRIMARY KEY,
    encounter_no VARCHAR(64) NOT NULL,
    document_id VARCHAR(64) NOT NULL DEFAULT '',
    document_version_id VARCHAR(64) NOT NULL DEFAULT '',
    document_version INT NOT NULL DEFAULT 0,
    status VARCHAR(32) NOT NULL,
    deterministic_status VARCHAR(16) NOT NULL,
    ai_status VARCHAR(32) NOT NULL,
    ai_task_id VARCHAR(64) NOT NULL DEFAULT '',
    blocker_count INT NOT NULL DEFAULT 0,
    defect_count INT NOT NULL DEFAULT 0,
    requested_by VARCHAR(64) NOT NULL,
    request_id VARCHAR(128) NOT NULL,
    created_at_ms BIGINT NOT NULL,
    completed_at_ms BIGINT NOT NULL DEFAULT 0,
    UNIQUE KEY uk_quality_run_request (request_id),
    INDEX idx_quality_runs_encounter (encounter_no, created_at_ms DESC),
    INDEX idx_quality_runs_document (document_id, document_version, created_at_ms DESC)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS quality_defects (
    defect_id VARCHAR(64) PRIMARY KEY,
    run_id VARCHAR(64) NOT NULL,
    encounter_no VARCHAR(64) NOT NULL,
    document_id VARCHAR(64) NOT NULL DEFAULT '',
    document_version_id VARCHAR(64) NOT NULL DEFAULT '',
    rule_code VARCHAR(64) NOT NULL,
    rule_version INT NOT NULL,
    source VARCHAR(32) NOT NULL,
    category VARCHAR(64) NOT NULL,
    location VARCHAR(128) NOT NULL,
    severity VARCHAR(16) NOT NULL,
    status VARCHAR(32) NOT NULL,
    blocking TINYINT NOT NULL DEFAULT 1,
    message VARCHAR(1000) NOT NULL,
    suggestion VARCHAR(1000) NOT NULL DEFAULT '',
    evidence_json JSON NOT NULL,
    assigned_to VARCHAR(64) NOT NULL DEFAULT '',
    due_at_ms BIGINT NOT NULL DEFAULT 0,
    closure_evidence VARCHAR(2000) NOT NULL DEFAULT '',
    doctor_decision VARCHAR(32) NOT NULL DEFAULT '',
    doctor_reason VARCHAR(1000) NOT NULL DEFAULT '',
    decided_by VARCHAR(64) NOT NULL DEFAULT '',
    decided_at_ms BIGINT NOT NULL DEFAULT 0,
    created_at_ms BIGINT NOT NULL,
    closed_at_ms BIGINT NOT NULL DEFAULT 0,
    INDEX idx_quality_defects_encounter (encounter_no, status, severity, created_at_ms DESC),
    INDEX idx_quality_defects_document (document_id, document_version_id, status),
    INDEX idx_quality_defects_rule (rule_code, location, status),
    CHECK (source IN ('DETERMINISTIC', 'AI')),
    CHECK (severity IN ('BLOCKER', 'WARNING', 'INFO')),
    CHECK (status IN ('OPEN', 'NEEDS_DOCTOR_DECISION', 'REMEDIATION_SUBMITTED', 'RESOLVED', 'DISMISSED', 'WAIVED')),
    CHECK (blocking IN (0, 1))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS quality_ai_tasks (
    task_id VARCHAR(64) PRIMARY KEY,
    run_id VARCHAR(64) NOT NULL,
    encounter_no VARCHAR(64) NOT NULL,
    document_id VARCHAR(64) NOT NULL,
    document_version_id VARCHAR(64) NOT NULL,
    actor_id VARCHAR(64) NOT NULL DEFAULT 'AI_QC',
    status VARCHAR(32) NOT NULL,
    prompt_version VARCHAR(128) NOT NULL,
    model_provider VARCHAR(64) NOT NULL DEFAULT '',
    model_name VARCHAR(128) NOT NULL DEFAULT '',
    source_generation_task_id VARCHAR(64) NOT NULL DEFAULT '',
    error_code VARCHAR(64) NOT NULL DEFAULT '',
    error_message VARCHAR(500) NOT NULL DEFAULT '',
    attempts INT NOT NULL DEFAULT 0,
    created_at_ms BIGINT NOT NULL,
    started_at_ms BIGINT NOT NULL DEFAULT 0,
    completed_at_ms BIGINT NOT NULL DEFAULT 0,
    updated_at_ms BIGINT NOT NULL,
    UNIQUE KEY uk_quality_ai_run (run_id),
    INDEX idx_quality_ai_queue (status, created_at_ms, task_id),
    CHECK (status IN ('PENDING', 'PROCESSING', 'READY', 'FAILED')),
    CHECK (attempts >= 0)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS case_homepages (
    encounter_no VARCHAR(64) PRIMARY KEY,
    version INT NOT NULL DEFAULT 1,
    status VARCHAR(32) NOT NULL,
    fields_json JSON NOT NULL,
    field_states_json JSON NOT NULL,
    field_updated_at_json JSON NULL,
    diagnoses_json JSON NOT NULL,
    primary_diagnosis VARCHAR(1000) NOT NULL DEFAULT '',
    confirmed_by VARCHAR(64) NOT NULL DEFAULT '',
    confirmed_at_ms BIGINT NOT NULL DEFAULT 0,
    generated_at_ms BIGINT NOT NULL,
    updated_at_ms BIGINT NOT NULL,
    request_id VARCHAR(128) NOT NULL,
    UNIQUE KEY uk_homepage_request (request_id),
    CHECK (version >= 1),
    CHECK (status IN ('DRAFT', 'CONFIRMED', 'STALE'))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

SET @add_homepage_field_timestamps = (
    SELECT IF(
        COUNT(*) = 0,
        'ALTER TABLE case_homepages ADD COLUMN field_updated_at_json JSON NULL AFTER field_states_json',
        'SELECT 1'
    )
    FROM information_schema.COLUMNS
    WHERE TABLE_SCHEMA=DATABASE()
      AND TABLE_NAME='case_homepages'
      AND COLUMN_NAME='field_updated_at_json'
);
PREPARE add_homepage_field_timestamps FROM @add_homepage_field_timestamps;
EXECUTE add_homepage_field_timestamps;
DEALLOCATE PREPARE add_homepage_field_timestamps;

CREATE TABLE IF NOT EXISTS homepage_revisions (
    revision_id VARCHAR(64) PRIMARY KEY,
    encounter_no VARCHAR(64) NOT NULL,
    version INT NOT NULL,
    actor_id VARCHAR(64) NOT NULL,
    reason VARCHAR(500) NOT NULL,
    before_json JSON NOT NULL,
    after_json JSON NOT NULL,
    request_id VARCHAR(128) NOT NULL,
    created_at_ms BIGINT NOT NULL,
    INDEX idx_homepage_revisions (encounter_no, version DESC)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS standard_packages (
    package_id VARCHAR(64) PRIMARY KEY,
    package_kind VARCHAR(32) NOT NULL,
    name VARCHAR(128) NOT NULL,
    version VARCHAR(64) NOT NULL,
    standard_profile VARCHAR(64) NOT NULL,
    source VARCHAR(256) NOT NULL,
    content_json JSON NOT NULL,
    status VARCHAR(32) NOT NULL DEFAULT 'ACTIVE',
    demo TINYINT NOT NULL DEFAULT 0,
    created_by VARCHAR(64) NOT NULL,
    request_id VARCHAR(128) NOT NULL,
    created_at_ms BIGINT NOT NULL,
    UNIQUE KEY uk_standard_package_version (package_kind, version),
    UNIQUE KEY uk_standard_package_request (request_id),
    INDEX idx_standard_packages_lookup (package_kind, status, created_at_ms DESC),
    CHECK (package_kind IN ('ICD10', 'TERMINOLOGY', 'TEMPLATE', 'QC_RULE', 'CLINICAL_RULE')),
    CHECK (status IN ('ACTIVE', 'DISABLED')),
    CHECK (demo IN (0, 1))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS standard_catalog_items (
    package_id VARCHAR(64) NOT NULL,
    item_code VARCHAR(64) NOT NULL,
    term VARCHAR(256) NOT NULL,
    synonyms_json JSON NOT NULL,
    active TINYINT NOT NULL DEFAULT 1,
    PRIMARY KEY (package_id, item_code),
    INDEX idx_catalog_term (term),
    CHECK (active IN (0, 1))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS icd_mappings (
    mapping_id VARCHAR(64) PRIMARY KEY,
    encounter_no VARCHAR(64) NOT NULL,
    diagnosis VARCHAR(1000) NOT NULL,
    diagnosis_role VARCHAR(16) NOT NULL,
    code VARCHAR(64) NOT NULL DEFAULT '',
    catalog_version VARCHAR(64) NOT NULL,
    confidence DOUBLE NOT NULL DEFAULT 0,
    source VARCHAR(32) NOT NULL,
    status VARCHAR(32) NOT NULL,
    evidence VARCHAR(1000) NOT NULL DEFAULT '',
    confirmed_by VARCHAR(64) NOT NULL DEFAULT '',
    confirmed_at_ms BIGINT NOT NULL DEFAULT 0,
    request_id VARCHAR(128) NOT NULL,
    created_at_ms BIGINT NOT NULL,
    UNIQUE KEY uk_icd_mapping_request (request_id),
    INDEX idx_icd_mapping_encounter (encounter_no, diagnosis_role, status),
    INDEX idx_icd_mapping_version (catalog_version, code),
    CHECK (diagnosis_role IN ('PRIMARY', 'OTHER')),
    CHECK (source IN ('DETERMINISTIC', 'AI', 'DOCTOR')),
    CHECK (status IN ('SUGGESTED', 'CONFIRMED', 'UNMAPPED')),
    CHECK (confidence >= 0 AND confidence <= 1)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS case_archives (
    archive_id VARCHAR(64) PRIMARY KEY,
    encounter_no VARCHAR(64) NOT NULL,
    case_no VARCHAR(64) NOT NULL,
    snapshot_json MEDIUMTEXT NOT NULL,
    snapshot_hash CHAR(64) NOT NULL,
    snapshot_version INT NOT NULL DEFAULT 1,
    status VARCHAR(32) NOT NULL,
    manifest_json JSON NOT NULL,
    created_by VARCHAR(64) NOT NULL,
    request_id VARCHAR(128) NOT NULL,
    created_at_ms BIGINT NOT NULL,
    UNIQUE KEY uk_archive_encounter (encounter_no, snapshot_version),
    UNIQUE KEY uk_archive_request (request_id),
    INDEX idx_archive_case (case_no, created_at_ms DESC),
    CHECK (snapshot_version >= 1),
    CHECK (status IN ('READY', 'SUPERSEDED'))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS archive_search_index (
    archive_id VARCHAR(64) PRIMARY KEY,
    encounter_no VARCHAR(64) NOT NULL,
    case_no VARCHAR(64) NOT NULL,
    patient_id VARCHAR(64) NOT NULL,
    department VARCHAR(128) NOT NULL,
    attending_doctor_id VARCHAR(64) NOT NULL,
    doc_types_json JSON NOT NULL,
    diagnosis_text MEDIUMTEXT NOT NULL,
    document_text MEDIUMTEXT NOT NULL,
    archived_at_ms BIGINT NOT NULL,
    snapshot_hash CHAR(64) NOT NULL,
    FULLTEXT KEY ft_archive_documents (diagnosis_text, document_text) WITH PARSER ngram,
    INDEX idx_archive_search_acl (attending_doctor_id, archived_at_ms DESC),
    INDEX idx_archive_search_department (department, archived_at_ms DESC)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS export_tasks (
    task_id VARCHAR(64) PRIMARY KEY,
    archive_id VARCHAR(64) NOT NULL,
    export_kind VARCHAR(32) NOT NULL,
    status VARCHAR(32) NOT NULL DEFAULT 'PENDING',
    file_name VARCHAR(256) NOT NULL DEFAULT '',
    content_type VARCHAR(128) NOT NULL DEFAULT '',
    content_hash CHAR(64) NOT NULL DEFAULT '',
    content_size BIGINT NOT NULL DEFAULT 0,
    error_code VARCHAR(64) NOT NULL DEFAULT '',
    requested_by VARCHAR(64) NOT NULL,
    request_id VARCHAR(128) NOT NULL,
    archive_content MEDIUMTEXT NOT NULL,
    archive_manifest_json JSON NOT NULL,
    created_at_ms BIGINT NOT NULL,
    started_at_ms BIGINT NOT NULL DEFAULT 0,
    completed_at_ms BIGINT NOT NULL DEFAULT 0,
    updated_at_ms BIGINT NOT NULL,
    UNIQUE KEY uk_export_task_request (request_id),
    INDEX idx_export_queue (status, created_at_ms, task_id),
    INDEX idx_export_archive (archive_id, created_at_ms DESC),
    CHECK (export_kind IN ('PDF', 'PRINT', 'STANDARD_PACKAGE', 'EXPORT_MANIFEST')),
    CHECK (status IN ('PENDING', 'PROCESSING', 'READY', 'FAILED'))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS export_blobs (
    task_id VARCHAR(64) PRIMARY KEY,
    content LONGBLOB NOT NULL,
    created_at_ms BIGINT NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

INSERT IGNORE INTO document_templates
 (template_id,doc_type,name,standard_profile,version,sections_json,due_minutes,published,created_at_ms,request_id)
VALUES
 ('TPL_DISCHARGE_SUMMARY_V1','DISCHARGE_SUMMARY','出院小结模板','DEMO_CASE_V1',1,
  JSON_ARRAY('admission_condition','diagnosis','treatment','discharge_condition','discharge_plan'),
  1440,1,UNIX_TIMESTAMP()*1000,'SEED_TEMPLATE_DISCHARGE_V1'),
 ('TPL_NURSING_RECORD_V1','NURSING_RECORD','护理记录模板','DEMO_CASE_V1',1,
  JSON_ARRAY('observation','nursing_measures','patient_response'),
  480,1,UNIX_TIMESTAMP()*1000,'SEED_TEMPLATE_NURSING_V1');

INSERT IGNORE INTO quality_rules
 (rule_id,rule_code,version,standard_profile,category,title,description,severity,blocking,enabled,config_json,demo,created_at_ms)
VALUES
 ('QR_REQUIRED_SECTIONS_V1','REQUIRED_SECTIONS',1,'DEMO_CASE_V1','COMPLETENESS',
  '文书必填段落','模板要求的全部段落必须有内容。','BLOCKER',1,1,JSON_OBJECT('mode','ALL_SECTIONS'),0,UNIX_TIMESTAMP()*1000),
 ('QR_REQUIRED_FIELDS_V1','REQUIRED_FIELDS',1,'DEMO_CASE_V1','COMPLETENESS',
  '文书必填字段','关键临床字段必须有明确内容。','BLOCKER',1,1,
  JSON_OBJECT('document_fields',JSON_OBJECT(
    'ADMISSION_RECORD',JSON_ARRAY('chief_complaint','preliminary_diagnosis'),
    'FIRST_PROGRESS_NOTE',JSON_ARRAY('assessment','plan'),
    'DISCHARGE_SUMMARY',JSON_ARRAY('diagnosis','discharge_plan'),
    'NURSING_RECORD',JSON_ARRAY('observation','nursing_measures')
  )),0,UNIX_TIMESTAMP()*1000),
 ('QR_REQUIRED_DOCUMENTS_V1','REQUIRED_DOCUMENTS',1,'DEMO_CASE_V1','DISCHARGE_COMPLETENESS',
  '出院必需文书','出院归档前必须存在入院记录、首次病程和出院小结。','BLOCKER',1,1,
  JSON_OBJECT('doc_types',JSON_ARRAY('ADMISSION_RECORD','FIRST_PROGRESS_NOTE','DISCHARGE_SUMMARY')),0,UNIX_TIMESTAMP()*1000),
 ('QR_DOCUMENT_DEADLINE_V1','DOCUMENT_DEADLINE',1,'DEMO_CASE_V1','TIMELINESS',
  '文书书写时限','未按服务器时限完成入院记录或首次病程。','BLOCKER',1,1,
  JSON_OBJECT('statuses',JSON_ARRAY('OVERDUE')),0,UNIX_TIMESTAMP()*1000),
 ('QR_DOCUMENT_SIGNED_V1','DOCUMENT_SIGNED',1,'DEMO_CASE_V1','SIGNATURE',
  '必需文书签署','出院前必需文书必须由医生完成签署。','BLOCKER',1,1,
  JSON_OBJECT('doc_types',JSON_ARRAY('ADMISSION_RECORD','FIRST_PROGRESS_NOTE','DISCHARGE_SUMMARY')),0,UNIX_TIMESTAMP()*1000),
 ('QR_HOMEPAGE_CONFIRMED_V1','HOMEPAGE_CONFIRMED',1,'DEMO_CASE_V1','HOMEPAGE',
  '病案首页确认','归档前病案首页必须经医生确认主要诊断和出院诊断。','BLOCKER',1,1,
  JSON_OBJECT('status','CONFIRMED'),0,UNIX_TIMESTAMP()*1000),
 ('QR_DISCHARGE_DATE_ORDER_V1','DISCHARGE_DATE_ORDER',1,'DEMO_CASE_V1','LOGIC',
  '出院时间逻辑','出院时间不得早于入院时间。','BLOCKER',1,1,JSON_OBJECT(),0,UNIX_TIMESTAMP()*1000);

INSERT IGNORE INTO standard_packages
 (package_id,package_kind,name,version,standard_profile,source,content_json,status,demo,created_by,request_id,created_at_ms)
VALUES
 ('PKG_DEMO_ICD10_V1','ICD10','演示用 ICD-10 精简词表','DEMO_ICD10_2026_01','DEMO_CASE_V1',
  'bundled-demo','{"notice":"演示数据，不可用于正式编码","items":[{"code":"I10","term":"高血压","synonyms":["原发性高血压"]},{"code":"E11.9","term":"2型糖尿病","synonyms":["II型糖尿病"]},{"code":"J18.9","term":"肺炎","synonyms":["肺部感染"]}]}',
  'ACTIVE',1,'SYSTEM','SEED_STANDARD_ICD_V1',UNIX_TIMESTAMP()*1000),
 ('PKG_DEMO_QUALITY_RULES_V1','QC_RULE','演示用最小质控规则包','DEMO_QC_2026_01','DEMO_CASE_V1',
  'bundled-demo','{"rules":[{"code":"REQUIRED_SECTIONS","version":1},{"code":"REQUIRED_FIELDS","version":1},{"code":"REQUIRED_DOCUMENTS","version":1},{"code":"DOCUMENT_DEADLINE","version":1},{"code":"DOCUMENT_SIGNED","version":1},{"code":"HOMEPAGE_CONFIRMED","version":1},{"code":"DISCHARGE_DATE_ORDER","version":1}]}',
  'ACTIVE',1,'SYSTEM','SEED_STANDARD_QC_V1',UNIX_TIMESTAMP()*1000);

INSERT IGNORE INTO standard_catalog_items(package_id,item_code,term,synonyms_json,active)
VALUES
 ('PKG_DEMO_ICD10_V1','I10','高血压',JSON_ARRAY('原发性高血压'),1),
 ('PKG_DEMO_ICD10_V1','E11.9','2型糖尿病',JSON_ARRAY('II型糖尿病'),1),
 ('PKG_DEMO_ICD10_V1','J18.9','肺炎',JSON_ARRAY('肺部感染'),1);
