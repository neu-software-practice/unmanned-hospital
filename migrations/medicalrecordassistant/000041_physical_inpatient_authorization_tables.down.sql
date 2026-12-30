CREATE TABLE inpatient_staff_credentials (
    credential_id VARCHAR(64) PRIMARY KEY,
    staff_id VARCHAR(64) NOT NULL,
    staff_kind VARCHAR(32) NOT NULL,
    job_role VARCHAR(64) NOT NULL,
    professional_title VARCHAR(64) NOT NULL DEFAULT '',
    nursing_level VARCHAR(32) NOT NULL DEFAULT '',
    status VARCHAR(32) NOT NULL,
    permissions_json JSON NOT NULL,
    valid_from_ms BIGINT NOT NULL DEFAULT 0,
    valid_until_ms BIGINT NOT NULL DEFAULT 0,
    credential_version BIGINT NOT NULL,
    active_staff_slot TINYINT NULL,
    reason VARCHAR(500) NOT NULL,
    actor_id VARCHAR(64) NOT NULL,
    request_id VARCHAR(128) NOT NULL,
    created_at_ms BIGINT NOT NULL,
    UNIQUE KEY uk_staff_credential_request (request_id),
    UNIQUE KEY uk_staff_credential_active (staff_id, active_staff_slot),
    INDEX idx_staff_credentials_lookup (staff_id, staff_kind, status, valid_until_ms)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

INSERT INTO inpatient_staff_credentials
 (credential_id,staff_id,staff_kind,job_role,professional_title,nursing_level,status,
  permissions_json,valid_from_ms,valid_until_ms,credential_version,active_staff_slot,
  reason,actor_id,request_id,created_at_ms)
SELECT credential_id,staff_id,staff_kind,job_role,professional_title,nursing_level,status,
       COALESCE((
           SELECT JSON_EXTRACT(a.details_json,'$.permissions')
           FROM audit_events a
           WHERE a.action='LEGACY_STAFF_PERMISSIONS_IMPORT'
             AND a.resource_id=inpatient_staff.credential_id
           LIMIT 1
       ),JSON_ARRAY()),
       valid_from_ms,valid_until_ms,credential_version,active_staff_slot,
       reason,actor_id,request_id,created_at_ms
FROM inpatient_staff;

CREATE TABLE doctor_ward_assignments (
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
    INDEX idx_doctor_ward_scope (ward_id, active, valid_until_ms, doctor_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

INSERT INTO doctor_ward_assignments
 (assignment_id,doctor_id,ward_id,assignment_role,active,valid_from_ms,valid_until_ms,
  reason,created_by,request_id,created_at_ms,updated_at_ms)
SELECT assignment_id,staff_id,ward_id,assignment_role,active,valid_from_ms,valid_until_ms,
       reason,created_by,request_id,created_at_ms,updated_at_ms
FROM inpatient_staff_ward_assignments WHERE source_kind='DOCTOR_WARD';

CREATE TABLE temporary_coverage_assignments (
    coverage_id VARCHAR(64) PRIMARY KEY,
    staff_id VARCHAR(64) NOT NULL,
    staff_kind VARCHAR(32) NOT NULL,
    ward_id VARCHAR(64) NOT NULL,
    nurse_station_id VARCHAR(64) NOT NULL DEFAULT '',
    coverage_role VARCHAR(64) NOT NULL,
    scopes_json JSON NOT NULL,
    valid_from_ms BIGINT NOT NULL,
    valid_until_ms BIGINT NOT NULL,
    status VARCHAR(32) NOT NULL,
    reason VARCHAR(500) NOT NULL,
    row_version BIGINT NOT NULL DEFAULT 1,
    active_slot TINYINT NULL,
    actor_id VARCHAR(64) NOT NULL,
    request_id VARCHAR(128) NOT NULL,
    created_at_ms BIGINT NOT NULL,
    updated_at_ms BIGINT NOT NULL,
    UNIQUE KEY uk_coverage_request (request_id),
    UNIQUE KEY uk_coverage_active
      (staff_id,ward_id,nurse_station_id,coverage_role,active_slot),
    INDEX idx_coverage_lookup (staff_id,ward_id,status,valid_from_ms,valid_until_ms)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

INSERT INTO temporary_coverage_assignments
 (coverage_id,staff_id,staff_kind,ward_id,nurse_station_id,coverage_role,scopes_json,
  valid_from_ms,valid_until_ms,status,reason,row_version,active_slot,actor_id,request_id,
  created_at_ms,updated_at_ms)
SELECT assignment_id,staff_id,staff_kind,ward_id,nurse_station_id,assignment_role,scopes_json,
       valid_from_ms,valid_until_ms,status,reason,row_version,active_slot,created_by,request_id,
       created_at_ms,updated_at_ms
FROM inpatient_staff_ward_assignments WHERE source_kind='TEMPORARY_COVERAGE';

CREATE TABLE doctor_patient_grants (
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
    INDEX idx_doctor_patient_scope (patient_id, active, valid_until_ms, doctor_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

INSERT INTO doctor_patient_grants
 (grant_id,doctor_id,patient_id,active,valid_until_ms,reason,created_by,
  request_id,created_at_ms,updated_at_ms)
SELECT grant_id,staff_id,patient_id,active,valid_until_ms,reason,created_by,
       request_id,created_at_ms,updated_at_ms
FROM inpatient_staff_patient_grants;

DROP TABLE inpatient_staff_patient_grants;
DROP TABLE inpatient_staff_ward_assignments;
DROP TABLE inpatient_staff;
DELETE FROM audit_events WHERE action='LEGACY_STAFF_PERMISSIONS_IMPORT';

CREATE OR REPLACE VIEW inpatient_staff AS
SELECT credential_id,staff_id,staff_kind,job_role,professional_title,nursing_level,
       status,permissions_json,valid_from_ms,valid_until_ms,credential_version,
       reason,created_at_ms
FROM inpatient_staff_credentials WHERE active_staff_slot=1;

CREATE OR REPLACE VIEW inpatient_staff_ward_assignments AS
SELECT assignment_id,doctor_id AS staff_id,'DOCTOR' AS staff_kind,ward_id,
       '' AS nurse_station_id,assignment_role,JSON_ARRAY() AS scopes_json,active,
       valid_from_ms,valid_until_ms,'DOCTOR_WARD' AS source_kind,assignment_id AS source_id
FROM doctor_ward_assignments
UNION ALL
SELECT coverage_id AS assignment_id,staff_id,staff_kind,ward_id,nurse_station_id,
       coverage_role AS assignment_role,scopes_json,
       CASE WHEN status='ACTIVE' THEN 1 ELSE 0 END AS active,valid_from_ms,valid_until_ms,
       'TEMPORARY_COVERAGE' AS source_kind,coverage_id AS source_id
FROM temporary_coverage_assignments;

CREATE OR REPLACE VIEW inpatient_staff_patient_grants AS
SELECT grant_id,doctor_id AS staff_id,patient_id,active,valid_until_ms,reason,
       created_at_ms,updated_at_ms
FROM doctor_patient_grants;
