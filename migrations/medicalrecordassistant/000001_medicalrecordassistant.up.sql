CREATE TABLE IF NOT EXISTS inpatient_cases (
    case_no VARCHAR(64) PRIMARY KEY,
    patient_id VARCHAR(64) NOT NULL UNIQUE,
    profile_json JSON NOT NULL,
    field_states_json JSON NOT NULL,
    version BIGINT NOT NULL DEFAULT 1,
    demo TINYINT NOT NULL DEFAULT 0,
    created_at_ms BIGINT NOT NULL,
    updated_at_ms BIGINT NOT NULL,
    INDEX idx_cases_updated (updated_at_ms DESC, case_no),
    CHECK (version >= 1),
    CHECK (demo IN (0, 1))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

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

CREATE TABLE IF NOT EXISTS case_import_candidates (
    candidate_id VARCHAR(64) PRIMARY KEY,
    patient_id VARCHAR(64) NOT NULL,
    case_no VARCHAR(64) NOT NULL DEFAULT '',
    source_snapshot_id VARCHAR(128) NOT NULL DEFAULT '',
    source_version VARCHAR(128) NOT NULL DEFAULT '',
    fetched_at_ms BIGINT NOT NULL,
    profile_json JSON NOT NULL,
    field_states_json JSON NOT NULL,
    current_values_json JSON NOT NULL,
    diff_fields_json JSON NOT NULL,
    status VARCHAR(32) NOT NULL,
    request_id VARCHAR(128) NOT NULL,
    created_at_ms BIGINT NOT NULL,
    accepted_at_ms BIGINT NOT NULL DEFAULT 0,
    UNIQUE KEY uk_candidate_request (request_id),
    INDEX idx_candidates_patient (patient_id, created_at_ms DESC),
    INDEX idx_candidates_case (case_no, created_at_ms DESC),
    CHECK (status IN ('PENDING', 'NO_CHANGES', 'IMPORT_FAILED', 'ACCEPTED', 'DISCARDED'))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS wards (
    ward_id VARCHAR(64) PRIMARY KEY,
    name VARCHAR(128) NOT NULL,
    department VARCHAR(128) NOT NULL,
    enabled TINYINT NOT NULL DEFAULT 1,
    demo TINYINT NOT NULL DEFAULT 0,
    request_id VARCHAR(128) NOT NULL,
    created_at_ms BIGINT NOT NULL,
    UNIQUE KEY uk_ward_request (request_id),
    INDEX idx_wards_department (department, enabled),
    CHECK (enabled IN (0, 1)),
    CHECK (demo IN (0, 1))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS beds (
    bed_id VARCHAR(64) PRIMARY KEY,
    ward_id VARCHAR(64) NOT NULL,
    room_no VARCHAR(64) NOT NULL,
    bed_no VARCHAR(64) NOT NULL,
    status VARCHAR(32) NOT NULL,
    allowed_gender VARCHAR(16) NOT NULL DEFAULT 'ANY',
    isolation_kind VARCHAR(64) NOT NULL DEFAULT '',
    version BIGINT NOT NULL DEFAULT 1,
    demo TINYINT NOT NULL DEFAULT 0,
    request_id VARCHAR(128) NOT NULL,
    created_at_ms BIGINT NOT NULL,
    updated_at_ms BIGINT NOT NULL,
    UNIQUE KEY uk_bed_position (ward_id, room_no, bed_no),
    UNIQUE KEY uk_bed_request (request_id),
    INDEX idx_beds_ward_status (ward_id, status),
    CHECK (status IN ('AVAILABLE', 'OCCUPIED', 'CLEANING', 'DISABLED', 'MAINTENANCE')),
    CHECK (allowed_gender IN ('ANY', 'MALE', 'FEMALE')),
    CHECK (version >= 1),
    CHECK (demo IN (0, 1))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS inpatient_encounters (
    encounter_no VARCHAR(64) PRIMARY KEY,
    case_no VARCHAR(64) NOT NULL,
    patient_id VARCHAR(64) NOT NULL,
    department VARCHAR(128) NOT NULL DEFAULT '',
    ward_id VARCHAR(64) NOT NULL,
    bed_id VARCHAR(64) NOT NULL,
    attending_doctor_id VARCHAR(64) NOT NULL,
    responsible_nursing_resource VARCHAR(128) NOT NULL DEFAULT '',
    nursing_level VARCHAR(32) NOT NULL,
    condition_level VARCHAR(32) NOT NULL,
    chief_complaint VARCHAR(2000) NOT NULL,
    admission_diagnosis VARCHAR(1000) NOT NULL,
    status VARCHAR(32) NOT NULL,
    admitted_at_ms BIGINT NOT NULL,
    discharged_at_ms BIGINT NOT NULL DEFAULT 0,
    recorded_at_ms BIGINT NOT NULL,
    version BIGINT NOT NULL DEFAULT 1,
    demo TINYINT NOT NULL DEFAULT 0,
    request_id VARCHAR(128) NOT NULL,
    active_bed_slot TINYINT NULL,
    active_case_slot TINYINT NULL,
    created_at_ms BIGINT NOT NULL,
    updated_at_ms BIGINT NOT NULL,
    UNIQUE KEY uk_encounter_bed_active (bed_id, active_bed_slot),
    UNIQUE KEY uk_encounter_case_active (case_no, active_case_slot),
    UNIQUE KEY uk_encounter_request (request_id),
    INDEX idx_encounters_patient (patient_id, admitted_at_ms DESC),
    INDEX idx_encounters_ward_status (ward_id, status),
    CHECK (status IN ('PRE_ADMISSION', 'ADMITTED', 'IN_HOSPITAL', 'DISCHARGE_PENDING', 'DISCHARGED', 'ARCHIVED')),
    CHECK (version >= 1),
    CHECK (demo IN (0, 1))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS bed_occupancy_history (
    occupancy_id VARCHAR(64) PRIMARY KEY,
    encounter_no VARCHAR(64) NOT NULL,
    bed_id VARCHAR(64) NOT NULL,
    started_at_ms BIGINT NOT NULL,
    ended_at_ms BIGINT NOT NULL DEFAULT 0,
    reason VARCHAR(500) NOT NULL DEFAULT '',
    actor_id VARCHAR(64) NOT NULL,
    request_id VARCHAR(128) NOT NULL,
    INDEX idx_occupancy_encounter (encounter_no, started_at_ms DESC),
    INDEX idx_occupancy_bed (bed_id, started_at_ms DESC)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS encounter_events (
    event_id VARCHAR(64) PRIMARY KEY,
    encounter_no VARCHAR(64) NOT NULL,
    event_type VARCHAR(64) NOT NULL,
    payload_json JSON NOT NULL,
    effective_at_ms BIGINT NOT NULL,
    recorded_at_ms BIGINT NOT NULL,
    actor_id VARCHAR(64) NOT NULL,
    request_id VARCHAR(128) NOT NULL,
    idempotency_key VARCHAR(192) NOT NULL,
    UNIQUE KEY uk_encounter_event_idempotency (idempotency_key),
    INDEX idx_encounter_events (encounter_no, effective_at_ms DESC, event_id DESC)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS care_sources (
    source_id VARCHAR(64) PRIMARY KEY,
    name VARCHAR(128) NOT NULL,
    source_type VARCHAR(32) NOT NULL,
    ward_id VARCHAR(64) NOT NULL,
    task_categories_json JSON NOT NULL,
    enabled TINYINT NOT NULL DEFAULT 1,
    demo TINYINT NOT NULL DEFAULT 0,
    request_id VARCHAR(128) NOT NULL,
    created_at_ms BIGINT NOT NULL,
    UNIQUE KEY uk_care_source_request (request_id),
    INDEX idx_care_sources_ward (ward_id, enabled, source_id),
    CHECK (source_type IN ('SIM_NURSE', 'ROBOT', 'DEVICE', 'WARD_DOCTOR')),
    CHECK (enabled IN (0, 1)),
    CHECK (demo IN (0, 1))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS care_tasks (
    task_id VARCHAR(64) PRIMARY KEY,
    encounter_no VARCHAR(64) NOT NULL,
    task_name VARCHAR(128) NOT NULL,
    requirements VARCHAR(2000) NOT NULL DEFAULT '',
    task_kind VARCHAR(64) NOT NULL,
    priority VARCHAR(16) NOT NULL,
    due_at_ms BIGINT NOT NULL,
    source_id VARCHAR(64) NOT NULL,
    status VARCHAR(32) NOT NULL,
    dispatched_by VARCHAR(64) NOT NULL,
    dispatched_at_ms BIGINT NOT NULL,
    completed_by VARCHAR(64) NOT NULL DEFAULT '',
    completed_at_ms BIGINT NOT NULL DEFAULT 0,
    demo TINYINT NOT NULL DEFAULT 0,
    version BIGINT NOT NULL DEFAULT 1,
    request_id VARCHAR(128) NOT NULL,
    created_at_ms BIGINT NOT NULL,
    updated_at_ms BIGINT NOT NULL,
    UNIQUE KEY uk_care_task_request (request_id),
    INDEX idx_care_tasks_encounter (encounter_no, status, dispatched_at_ms DESC),
    INDEX idx_care_tasks_source (source_id, status),
    CHECK (status IN ('DISPATCHED', 'COMPLETED')),
    CHECK (priority IN ('LOW', 'NORMAL', 'HIGH')),
    CHECK (version >= 1),
    CHECK (demo IN (0, 1))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS audit_events (
    audit_id VARCHAR(64) PRIMARY KEY,
    actor_id VARCHAR(64) NOT NULL,
    action VARCHAR(64) NOT NULL,
    resource_type VARCHAR(64) NOT NULL,
    resource_id VARCHAR(64) NOT NULL,
    request_id VARCHAR(128) NOT NULL,
    details_json JSON NOT NULL,
    created_at_ms BIGINT NOT NULL,
    UNIQUE KEY uk_audit_operation (request_id, action, resource_id),
    INDEX idx_audit_resource (resource_type, resource_id, created_at_ms DESC),
    INDEX idx_audit_request (request_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;
