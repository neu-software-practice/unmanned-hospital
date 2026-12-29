CREATE TABLE IF NOT EXISTS pre_admissions (
    pre_admission_no VARCHAR(64) PRIMARY KEY,
    case_no VARCHAR(64) NOT NULL,
    patient_id VARCHAR(64) NOT NULL,
    source VARCHAR(32) NOT NULL,
    source_encounter_id VARCHAR(64) NULL,
    department VARCHAR(128) NOT NULL,
    preferred_ward_id VARCHAR(64) NOT NULL DEFAULT '',
    preferred_bed_id VARCHAR(64) NOT NULL DEFAULT '',
    admission_reason VARCHAR(1000) NOT NULL,
    preliminary_diagnosis VARCHAR(1000) NOT NULL DEFAULT '',
    expected_admitted_at_ms BIGINT NOT NULL DEFAULT 0,
    priority VARCHAR(16) NOT NULL DEFAULT 'NORMAL',
    attention VARCHAR(1000) NOT NULL DEFAULT '',
    status VARCHAR(32) NOT NULL,
    encounter_no VARCHAR(64) NOT NULL DEFAULT '',
    cancellation_reason VARCHAR(500) NOT NULL DEFAULT '',
    cancelled_at_ms BIGINT NOT NULL DEFAULT 0,
    version BIGINT NOT NULL DEFAULT 1,
    demo TINYINT NOT NULL DEFAULT 0,
    request_id VARCHAR(128) NOT NULL,
    active_patient_slot TINYINT NULL,
    encounter_slot TINYINT NULL,
    created_at_ms BIGINT NOT NULL,
    updated_at_ms BIGINT NOT NULL,
    UNIQUE KEY uk_pre_admission_request (request_id),
    UNIQUE KEY uk_pre_admission_active_patient (patient_id, active_patient_slot),
    UNIQUE KEY uk_pre_admission_encounter (encounter_no, encounter_slot),
    UNIQUE KEY uk_pre_admission_source_encounter (source_encounter_id),
    INDEX idx_pre_admission_ward_status (preferred_ward_id, status, expected_admitted_at_ms),
    INDEX idx_pre_admission_patient (patient_id, created_at_ms DESC)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

INSERT IGNORE INTO pre_admissions
 (pre_admission_no,case_no,patient_id,source,source_encounter_id,department,
  preferred_ward_id,preferred_bed_id,admission_reason,preliminary_diagnosis,
  expected_admitted_at_ms,priority,attention,status,encounter_no,
  cancellation_reason,cancelled_at_ms,version,demo,request_id,
  active_patient_slot,encounter_slot,created_at_ms,updated_at_ms)
SELECT pre_admission_no,case_no,patient_id,source,source_encounter_id,department,
       preferred_ward_id,preferred_bed_id,admission_reason,preliminary_diagnosis,
       expected_admitted_at_ms,priority,attention,pre_status,
       CASE WHEN pre_status='ADMITTED' THEN encounter_no ELSE '' END,
       cancellation_reason,cancelled_at_ms,version,demo,request_id,
       CASE WHEN pre_status IN ('PENDING','WAITING','RESERVED') THEN 1 ELSE NULL END,
       CASE WHEN pre_status='ADMITTED' THEN 1 ELSE NULL END,created_at_ms,updated_at_ms
FROM inpatient_encounters WHERE pre_status IS NOT NULL;

ALTER TABLE inpatient_encounters
    DROP COLUMN cancelled_at_ms,
    DROP COLUMN cancellation_reason,
    DROP COLUMN attention,
    DROP COLUMN priority,
    DROP COLUMN expected_admitted_at_ms,
    DROP COLUMN preliminary_diagnosis,
    DROP COLUMN admission_reason,
    DROP COLUMN preferred_bed_id,
    DROP COLUMN preferred_ward_id,
    DROP COLUMN source_encounter_id,
    DROP COLUMN source,
    DROP COLUMN pre_status;
ALTER TABLE inpatient_encounters DROP COLUMN pre_admission_no;
