DROP VIEW IF EXISTS inpatient_staff_patient_grants;
DROP VIEW IF EXISTS inpatient_staff_ward_assignments;
DROP VIEW IF EXISTS inpatient_staff;

CREATE TABLE IF NOT EXISTS inpatient_staff (
    credential_id VARCHAR(64) PRIMARY KEY,
    staff_id VARCHAR(64) NOT NULL,
    staff_kind VARCHAR(32) NOT NULL,
    job_role VARCHAR(64) NOT NULL,
    professional_title VARCHAR(64) NOT NULL DEFAULT '',
    nursing_level VARCHAR(32) NOT NULL DEFAULT '',
    status VARCHAR(32) NOT NULL,
    valid_from_ms BIGINT NOT NULL DEFAULT 0,
    valid_until_ms BIGINT NOT NULL DEFAULT 0,
    credential_version BIGINT NOT NULL,
    active_staff_slot TINYINT NULL,
    reason VARCHAR(500) NOT NULL,
    actor_id VARCHAR(64) NOT NULL,
    request_id VARCHAR(128) NOT NULL,
    created_at_ms BIGINT NOT NULL,
    updated_at_ms BIGINT NOT NULL,
    UNIQUE KEY uk_inpatient_staff_request (request_id),
    UNIQUE KEY uk_inpatient_staff_active (staff_id, active_staff_slot),
    INDEX idx_inpatient_staff_lookup (staff_id, staff_kind, status, valid_until_ms)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

INSERT IGNORE INTO inpatient_staff
 (credential_id,staff_id,staff_kind,job_role,professional_title,nursing_level,
  status,valid_from_ms,valid_until_ms,credential_version,active_staff_slot,reason,
  actor_id,request_id,created_at_ms,updated_at_ms)
SELECT credential_id,staff_id,staff_kind,job_role,professional_title,nursing_level,
       status,valid_from_ms,valid_until_ms,credential_version,active_staff_slot,reason,
       actor_id,request_id,created_at_ms,created_at_ms
FROM inpatient_staff_credentials;

CREATE TABLE IF NOT EXISTS inpatient_staff_ward_assignments (
    assignment_id VARCHAR(64) PRIMARY KEY,
    staff_id VARCHAR(64) NOT NULL,
    staff_kind VARCHAR(32) NOT NULL,
    ward_id VARCHAR(64) NOT NULL,
    nurse_station_id VARCHAR(64) NOT NULL DEFAULT '',
    assignment_role VARCHAR(64) NOT NULL,
    scopes_json JSON NOT NULL,
    active TINYINT NOT NULL DEFAULT 1,
    valid_from_ms BIGINT NOT NULL DEFAULT 0,
    valid_until_ms BIGINT NOT NULL DEFAULT 0,
    source_kind VARCHAR(32) NOT NULL,
    status VARCHAR(32) NOT NULL DEFAULT 'ACTIVE',
    reason VARCHAR(500) NOT NULL DEFAULT '',
    created_by VARCHAR(64) NOT NULL,
    request_id VARCHAR(128) NOT NULL,
    created_at_ms BIGINT NOT NULL,
    updated_at_ms BIGINT NOT NULL,
    row_version BIGINT NOT NULL DEFAULT 1,
    scope_key VARCHAR(255) NOT NULL,
    active_slot TINYINT NULL,
    UNIQUE KEY uk_staff_assignment_request (request_id),
    UNIQUE KEY uk_staff_assignment_active (scope_key, active_slot),
    INDEX idx_staff_assignment_scope (staff_id, ward_id, active, valid_until_ms),
    INDEX idx_staff_assignment_coverage (source_kind, status, ward_id, valid_until_ms)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

INSERT IGNORE INTO inpatient_staff_ward_assignments
 (assignment_id,staff_id,staff_kind,ward_id,nurse_station_id,assignment_role,
  scopes_json,active,valid_from_ms,valid_until_ms,source_kind,status,reason,
  created_by,request_id,created_at_ms,updated_at_ms,row_version,scope_key,active_slot)
SELECT assignment_id,doctor_id,'DOCTOR',ward_id,'',assignment_role,JSON_ARRAY(),active,
       valid_from_ms,valid_until_ms,'DOCTOR_WARD',
       CASE WHEN active=1 THEN 'ACTIVE' ELSE 'DISABLED' END,reason,created_by,request_id,
       created_at_ms,updated_at_ms,1,CONCAT('DOCTOR:',doctor_id,':',ward_id),
       CASE WHEN active=1 THEN 1 ELSE NULL END
FROM doctor_ward_assignments;

INSERT IGNORE INTO inpatient_staff_ward_assignments
 (assignment_id,staff_id,staff_kind,ward_id,nurse_station_id,assignment_role,
  scopes_json,active,valid_from_ms,valid_until_ms,source_kind,status,reason,
  created_by,request_id,created_at_ms,updated_at_ms,row_version,scope_key,active_slot)
SELECT coverage_id,staff_id,staff_kind,ward_id,nurse_station_id,coverage_role,scopes_json,
       CASE WHEN status='ACTIVE' THEN 1 ELSE 0 END,valid_from_ms,valid_until_ms,
       'TEMPORARY_COVERAGE',status,reason,actor_id,request_id,created_at_ms,updated_at_ms,
       row_version,
       CONCAT('COVER:',staff_id,':',ward_id,':',nurse_station_id,':',coverage_role),
       active_slot
FROM temporary_coverage_assignments;

CREATE TABLE IF NOT EXISTS inpatient_staff_patient_grants (
    grant_id VARCHAR(64) PRIMARY KEY,
    staff_id VARCHAR(64) NOT NULL,
    patient_id VARCHAR(64) NOT NULL,
    active TINYINT NOT NULL DEFAULT 1,
    valid_until_ms BIGINT NOT NULL DEFAULT 0,
    reason VARCHAR(500) NOT NULL DEFAULT '',
    created_by VARCHAR(64) NOT NULL,
    request_id VARCHAR(128) NOT NULL,
    created_at_ms BIGINT NOT NULL,
    updated_at_ms BIGINT NOT NULL,
    UNIQUE KEY uk_inpatient_patient_grant (staff_id, patient_id),
    UNIQUE KEY uk_inpatient_patient_grant_request (request_id),
    INDEX idx_inpatient_patient_grant_scope (patient_id, active, valid_until_ms, staff_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

INSERT IGNORE INTO inpatient_staff_patient_grants
 (grant_id,staff_id,patient_id,active,valid_until_ms,reason,created_by,
  request_id,created_at_ms,updated_at_ms)
SELECT grant_id,doctor_id,patient_id,active,valid_until_ms,reason,created_by,
       request_id,created_at_ms,updated_at_ms
FROM doctor_patient_grants;

DROP TABLE IF EXISTS inpatient_staff_credentials;
DROP TABLE IF EXISTS temporary_coverage_assignments;
DROP TABLE IF EXISTS doctor_ward_assignments;
DROP TABLE IF EXISTS doctor_patient_grants;
