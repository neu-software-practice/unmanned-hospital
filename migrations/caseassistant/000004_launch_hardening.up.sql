CREATE TABLE IF NOT EXISTS doctor_ward_assignments (
    assignment_id VARCHAR(64) PRIMARY KEY,
    doctor_id VARCHAR(64) NOT NULL,
    ward_id VARCHAR(64) NOT NULL,
    assignment_role VARCHAR(32) NOT NULL DEFAULT 'ATTENDING',
    active TINYINT NOT NULL DEFAULT 1,
    valid_from_ms BIGINT NOT NULL DEFAULT 0,
    valid_until_ms BIGINT NOT NULL DEFAULT 0,
    reason VARCHAR(500) NOT NULL DEFAULT '',
    created_by VARCHAR(64) NOT NULL,
    request_id VARCHAR(128) NOT NULL,
    created_at_ms BIGINT NOT NULL,
    updated_at_ms BIGINT NOT NULL,
    UNIQUE KEY uk_doctor_ward_assignment (doctor_id, ward_id),
    INDEX idx_doctor_ward_scope (ward_id, active, valid_until_ms, doctor_id),
    CHECK (assignment_role IN ('ATTENDING', 'COVERING', 'CONSULTANT')),
    CHECK (active IN (0, 1))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS doctor_patient_grants (
    grant_id VARCHAR(64) PRIMARY KEY,
    doctor_id VARCHAR(64) NOT NULL,
    patient_id VARCHAR(64) NOT NULL,
    active TINYINT NOT NULL DEFAULT 1,
    valid_until_ms BIGINT NOT NULL DEFAULT 0,
    reason VARCHAR(500) NOT NULL DEFAULT '',
    created_by VARCHAR(64) NOT NULL,
    request_id VARCHAR(128) NOT NULL,
    created_at_ms BIGINT NOT NULL,
    updated_at_ms BIGINT NOT NULL,
    UNIQUE KEY uk_doctor_patient_grant (doctor_id, patient_id),
    INDEX idx_doctor_patient_scope (patient_id, active, valid_until_ms, doctor_id),
    CHECK (active IN (0, 1))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS case_past_visits (
    past_visit_id VARCHAR(64) PRIMARY KEY,
    case_no VARCHAR(64) NOT NULL,
    patient_id VARCHAR(64) NOT NULL,
    session_id VARCHAR(128) NOT NULL,
    consult_mode VARCHAR(32) NOT NULL DEFAULT '',
    doctor_name VARCHAR(128) NOT NULL DEFAULT '',
    chief_complaint VARCHAR(2000) NOT NULL DEFAULT '',
    diagnosis VARCHAR(1000) NOT NULL DEFAULT '',
    advice VARCHAR(2000) NOT NULL DEFAULT '',
    created_at_ms BIGINT NOT NULL DEFAULT 0,
    source_snapshot_id VARCHAR(128) NOT NULL DEFAULT '',
    source_version VARCHAR(128) NOT NULL DEFAULT '',
    request_id VARCHAR(128) NOT NULL,
    indexed_at_ms BIGINT NOT NULL,
    UNIQUE KEY uk_case_past_visit_session (case_no, session_id),
    INDEX idx_case_past_visits_case (case_no, created_at_ms DESC)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS work_dead_letters (
    dead_letter_id VARCHAR(64) PRIMARY KEY,
    task_kind VARCHAR(32) NOT NULL,
    task_id VARCHAR(64) NOT NULL,
    error_code VARCHAR(64) NOT NULL,
    error_message VARCHAR(500) NOT NULL,
    payload_json JSON NOT NULL,
    created_at_ms BIGINT NOT NULL,
    UNIQUE KEY uk_work_dead_letter (task_kind, task_id),
    INDEX idx_work_dead_letters_created (task_kind, created_at_ms DESC),
    CHECK (task_kind IN ('DOCUMENT_GENERATION', 'QUALITY_AI', 'EXPORT'))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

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

SET @add_candidate_past_visits = (
    SELECT IF(
        COUNT(*) = 0,
        'ALTER TABLE case_import_candidates ADD COLUMN past_visits_json JSON NULL AFTER profile_json',
        'SELECT 1'
    )
    FROM information_schema.COLUMNS
    WHERE TABLE_SCHEMA=DATABASE()
      AND TABLE_NAME='case_import_candidates'
      AND COLUMN_NAME='past_visits_json'
);
PREPARE add_candidate_past_visits FROM @add_candidate_past_visits;
EXECUTE add_candidate_past_visits;
DEALLOCATE PREPARE add_candidate_past_visits;

SET @drop_document_type_unique = (
    SELECT IF(
        COUNT(*) > 0,
        'ALTER TABLE inpatient_documents DROP INDEX uk_document_encounter_type',
        'SELECT 1'
    )
    FROM information_schema.STATISTICS
    WHERE TABLE_SCHEMA=DATABASE()
      AND TABLE_NAME='inpatient_documents'
      AND INDEX_NAME='uk_document_encounter_type'
);
PREPARE drop_document_type_unique FROM @drop_document_type_unique;
EXECUTE drop_document_type_unique;
DEALLOCATE PREPARE drop_document_type_unique;

SET @add_document_sequence = (
    SELECT IF(
        COUNT(*) = 0,
        'ALTER TABLE inpatient_documents ADD COLUMN sequence_no INT NOT NULL DEFAULT 1 AFTER doc_type, ADD COLUMN occurred_at_ms BIGINT NOT NULL DEFAULT 0 AFTER sequence_no',
        'SELECT 1'
    )
    FROM information_schema.COLUMNS
    WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='inpatient_documents' AND COLUMN_NAME='sequence_no'
);
PREPARE add_document_sequence FROM @add_document_sequence;
EXECUTE add_document_sequence;
DEALLOCATE PREPARE add_document_sequence;

SET @add_document_occurrence_unique = (
    SELECT IF(
        COUNT(*) = 0,
        'ALTER TABLE inpatient_documents ADD UNIQUE KEY uk_document_occurrence (encounter_no, doc_type, sequence_no)',
        'SELECT 1'
    )
    FROM information_schema.STATISTICS
    WHERE TABLE_SCHEMA=DATABASE()
      AND TABLE_NAME='inpatient_documents'
      AND INDEX_NAME='uk_document_occurrence'
);
PREPARE add_document_occurrence_unique FROM @add_document_occurrence_unique;
EXECUTE add_document_occurrence_unique;
DEALLOCATE PREPARE add_document_occurrence_unique;

SET @add_case_owner = (
    SELECT IF(
        COUNT(*) = 0,
        'ALTER TABLE inpatient_cases ADD COLUMN owner_doctor_id VARCHAR(64) NOT NULL DEFAULT '''' AFTER patient_id',
        'SELECT 1'
    )
    FROM information_schema.COLUMNS
    WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='inpatient_cases' AND COLUMN_NAME='owner_doctor_id'
);
PREPARE add_case_owner FROM @add_case_owner;
EXECUTE add_case_owner;
DEALLOCATE PREPARE add_case_owner;

UPDATE inpatient_cases c
SET c.owner_doctor_id = COALESCE(
    NULLIF(c.owner_doctor_id, ''),
    (SELECT e.attending_doctor_id FROM inpatient_encounters e
     WHERE e.case_no=c.case_no ORDER BY e.created_at_ms LIMIT 1),
    ''
);

INSERT IGNORE INTO doctor_patient_grants
 (grant_id,doctor_id,patient_id,active,valid_until_ms,reason,created_by,request_id,created_at_ms,updated_at_ms)
SELECT
 CONCAT('DPG_',LEFT(SHA2(CONCAT(owner_doctor_id,'|',patient_id),256),32)),
 owner_doctor_id,patient_id,1,0,'backfill case owner','SYSTEM',
 CONCAT('MIGRATION_000004_PATIENT_',LEFT(SHA2(CONCAT(owner_doctor_id,'|',patient_id),256),32)),
 UNIX_TIMESTAMP()*1000,UNIX_TIMESTAMP()*1000
FROM inpatient_cases
WHERE owner_doctor_id<>'';

INSERT IGNORE INTO doctor_ward_assignments
 (assignment_id,doctor_id,ward_id,assignment_role,active,valid_from_ms,valid_until_ms,
  reason,created_by,request_id,created_at_ms,updated_at_ms)
SELECT
 CONCAT('DWA_',LEFT(SHA2(CONCAT(attending_doctor_id,'|',ward_id),256),32)),
 attending_doctor_id,ward_id,'ATTENDING',1,0,0,'backfill attending ward','SYSTEM',
 CONCAT('MIGRATION_000004_WARD_',LEFT(SHA2(CONCAT(attending_doctor_id,'|',ward_id),256),32)),
 UNIX_TIMESTAMP()*1000,UNIX_TIMESTAMP()*1000
FROM inpatient_encounters
WHERE attending_doctor_id<>'' AND ward_id<>'';

SET @add_quality_waiver_expiry = (
    SELECT IF(
        COUNT(*) = 0,
        'ALTER TABLE quality_defects ADD COLUMN waiver_expires_at_ms BIGINT NOT NULL DEFAULT 0 AFTER decided_at_ms',
        'SELECT 1'
    )
    FROM information_schema.COLUMNS
    WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='quality_defects' AND COLUMN_NAME='waiver_expires_at_ms'
);
PREPARE add_quality_waiver_expiry FROM @add_quality_waiver_expiry;
EXECUTE add_quality_waiver_expiry;
DEALLOCATE PREPARE add_quality_waiver_expiry;

SET @add_generation_lease = (
    SELECT IF(
        COUNT(*) = 0,
        'ALTER TABLE document_generation_tasks ADD COLUMN lease_expires_at_ms BIGINT NOT NULL DEFAULT 0 AFTER updated_at_ms, ADD COLUMN max_attempts INT NOT NULL DEFAULT 3 AFTER attempts',
        'SELECT 1'
    )
    FROM information_schema.COLUMNS
    WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='document_generation_tasks' AND COLUMN_NAME='lease_expires_at_ms'
);
PREPARE add_generation_lease FROM @add_generation_lease;
EXECUTE add_generation_lease;
DEALLOCATE PREPARE add_generation_lease;

SET @add_quality_task_lease = (
    SELECT IF(
        COUNT(*) = 0,
        'ALTER TABLE quality_ai_tasks ADD COLUMN lease_expires_at_ms BIGINT NOT NULL DEFAULT 0 AFTER updated_at_ms, ADD COLUMN max_attempts INT NOT NULL DEFAULT 3 AFTER attempts',
        'SELECT 1'
    )
    FROM information_schema.COLUMNS
    WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='quality_ai_tasks' AND COLUMN_NAME='lease_expires_at_ms'
);
PREPARE add_quality_task_lease FROM @add_quality_task_lease;
EXECUTE add_quality_task_lease;
DEALLOCATE PREPARE add_quality_task_lease;

SET @add_export_lease = (
    SELECT IF(
        COUNT(*) = 0,
        'ALTER TABLE export_tasks ADD COLUMN attempts INT NOT NULL DEFAULT 0 AFTER updated_at_ms, ADD COLUMN max_attempts INT NOT NULL DEFAULT 3 AFTER attempts, ADD COLUMN lease_expires_at_ms BIGINT NOT NULL DEFAULT 0 AFTER max_attempts',
        'SELECT 1'
    )
    FROM information_schema.COLUMNS
    WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='export_tasks' AND COLUMN_NAME='lease_expires_at_ms'
);
PREPARE add_export_lease FROM @add_export_lease;
EXECUTE add_export_lease;
DEALLOCATE PREPARE add_export_lease;

SET @add_archive_executor = (
    SELECT IF(
        COUNT(*) = 0,
        'ALTER TABLE case_archives ADD COLUMN requested_by VARCHAR(64) NOT NULL DEFAULT '''' AFTER created_by, ADD COLUMN archive_actor VARCHAR(64) NOT NULL DEFAULT ''ARCHIVER'' AFTER requested_by',
        'SELECT 1'
    )
    FROM information_schema.COLUMNS
    WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='case_archives' AND COLUMN_NAME='archive_actor'
);
PREPARE add_archive_executor FROM @add_archive_executor;
EXECUTE add_archive_executor;
DEALLOCATE PREPARE add_archive_executor;

SET @add_template_scope = (
    SELECT IF(
        COUNT(*) = 0,
        'ALTER TABLE document_templates ADD COLUMN department_name VARCHAR(128) NOT NULL DEFAULT '''' AFTER name, ADD COLUMN disease_code VARCHAR(64) NOT NULL DEFAULT '''' AFTER department_name, ADD COLUMN default_sections_json JSON NULL AFTER sections_json, ADD COLUMN data_sources_json JSON NULL AFTER default_sections_json, ADD COLUMN ai_sections_json JSON NULL AFTER data_sources_json, ADD COLUMN allowed_roles_json JSON NULL AFTER ai_sections_json, ADD COLUMN bound_rule_codes_json JSON NULL AFTER allowed_roles_json',
        'SELECT 1'
    )
    FROM information_schema.COLUMNS
    WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='document_templates' AND COLUMN_NAME='department_name'
);
PREPARE add_template_scope FROM @add_template_scope;
EXECUTE add_template_scope;
DEALLOCATE PREPARE add_template_scope;

INSERT IGNORE INTO document_templates
 (template_id,doc_type,name,department_name,disease_code,standard_profile,version,
  sections_json,due_minutes,published,request_id,created_at_ms)
VALUES
 ('TPL_DAILY_PROGRESS_V1','DAILY_PROGRESS_NOTE','日常病程模板','','','DEMO_CASE_V1',1,
  JSON_ARRAY('condition','assessment','plan'),1440,1,'SEED_TEMPLATE_DAILY_V1',UNIX_TIMESTAMP()*1000),
 ('TPL_HANDOVER_V1','HANDOVER_RECORD','交接班记录模板','','','DEMO_CASE_V1',1,
  JSON_ARRAY('current_condition','pending_items','handover_notes'),480,1,'SEED_TEMPLATE_HANDOVER_V1',UNIX_TIMESTAMP()*1000),
 ('TPL_RESCUE_V1','RESCUE_RECORD','抢救记录模板','','','DEMO_CASE_V1',1,
  JSON_ARRAY('event_time','findings','interventions','response','participants'),240,1,'SEED_TEMPLATE_RESCUE_V1',UNIX_TIMESTAMP()*1000);

INSERT IGNORE INTO document_deadlines
 (deadline_id,encounter_no,doc_type,template_id,template_version,due_at_ms,status,created_at_ms)
SELECT
 CONCAT('DL_',LEFT(SHA2(CONCAT(e.encounter_no,'|',t.template_id,'|',t.version),256),32)),
 e.encounter_no,t.doc_type,t.template_id,t.version,
 LEAST(IF(e.admitted_at_ms>0,e.admitted_at_ms,e.recorded_at_ms),e.recorded_at_ms)
   + t.due_minutes*60000,
 'PENDING',e.recorded_at_ms
FROM inpatient_encounters e
JOIN document_templates t
 ON t.published=1 AND t.due_minutes>0
 AND t.version=(
   SELECT MAX(t2.version) FROM document_templates t2
   WHERE t2.doc_type=t.doc_type AND t2.published=1 AND t2.due_minutes>0
 )
WHERE e.status IN ('ADMITTED','IN_HOSPITAL','DISCHARGE_PENDING','DISCHARGED');
