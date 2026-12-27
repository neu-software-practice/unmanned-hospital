SET @add_bed_nurse_station_column = (
    SELECT IF(
        COUNT(*) = 0,
        'ALTER TABLE beds ADD COLUMN nurse_station_id VARCHAR(64) NOT NULL DEFAULT '''' AFTER ward_id',
        'SELECT 1'
    )
    FROM information_schema.COLUMNS
    WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='beds' AND COLUMN_NAME='nurse_station_id'
);
PREPARE add_bed_nurse_station_column FROM @add_bed_nurse_station_column;
EXECUTE add_bed_nurse_station_column;
DEALLOCATE PREPARE add_bed_nurse_station_column;

SET @add_bed_nurse_station_index = (
    SELECT IF(
        COUNT(*) = 0,
        'ALTER TABLE beds ADD KEY idx_beds_nurse_station_status (nurse_station_id, status)',
        'SELECT 1'
    )
    FROM information_schema.STATISTICS
    WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='beds'
      AND INDEX_NAME='idx_beds_nurse_station_status'
);
PREPARE add_bed_nurse_station_index FROM @add_bed_nurse_station_index;
EXECUTE add_bed_nurse_station_index;
DEALLOCATE PREPARE add_bed_nurse_station_index;

CREATE TABLE IF NOT EXISTS nurse_stations (
    nurse_station_id VARCHAR(64) PRIMARY KEY,
    ward_id VARCHAR(64) NOT NULL,
    name VARCHAR(128) NOT NULL,
    enabled TINYINT NOT NULL DEFAULT 1,
    demo TINYINT NOT NULL DEFAULT 0,
    request_id VARCHAR(128) NOT NULL,
    created_at_ms BIGINT NOT NULL,
    updated_at_ms BIGINT NOT NULL,
    UNIQUE KEY uk_nurse_station_request (request_id),
    UNIQUE KEY uk_nurse_station_ward_name (ward_id, name),
    INDEX idx_nurse_stations_ward (ward_id, enabled),
    CHECK (enabled IN (0, 1)),
    CHECK (demo IN (0, 1))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS inpatient_staff_credentials (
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
    INDEX idx_staff_credentials_lookup (staff_id, staff_kind, status, valid_until_ms),
    CHECK (staff_kind IN ('DOCTOR','NURSE','PHARMACIST','REGISTRAR','CASHIER','INFECTION_CONTROL','QUALITY','ARCHIVER','STATISTICIAN','OTHER')),
    CHECK (status IN ('ACTIVE','ON_LEAVE','DISABLED','OUT_FOR_TRAINING','ROTATION','TEMPORARY_SUPPORT')),
    CHECK (credential_version >= 1)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS ward_standards (
    standard_id VARCHAR(64) PRIMARY KEY,
    ward_id VARCHAR(64) NOT NULL,
    standard_version BIGINT NOT NULL,
    ward_type VARCHAR(64) NOT NULL,
    status VARCHAR(32) NOT NULL,
    supported_care_levels_json JSON NOT NULL,
    config_json JSON NOT NULL,
    effective_from_ms BIGINT NOT NULL,
    effective_until_ms BIGINT NOT NULL DEFAULT 0,
    published_by VARCHAR(64) NOT NULL DEFAULT '',
    published_at_ms BIGINT NOT NULL DEFAULT 0,
    retired_at_ms BIGINT NOT NULL DEFAULT 0,
    row_version BIGINT NOT NULL DEFAULT 1,
    active_ward_slot TINYINT NULL,
    reason VARCHAR(500) NOT NULL,
    actor_id VARCHAR(64) NOT NULL,
    request_id VARCHAR(128) NOT NULL,
    created_at_ms BIGINT NOT NULL,
    updated_at_ms BIGINT NOT NULL,
    UNIQUE KEY uk_ward_standard_request (request_id),
    UNIQUE KEY uk_ward_standard_version (ward_id, standard_version),
    UNIQUE KEY uk_ward_standard_active (ward_id, active_ward_slot),
    INDEX idx_ward_standards_lookup (ward_id, status, effective_from_ms),
    CHECK (status IN ('DRAFT','PUBLISHED','RETIRED')),
    CHECK (row_version >= 1)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS patient_nursing_levels (
    level_order_id VARCHAR(64) PRIMARY KEY,
    encounter_no VARCHAR(64) NOT NULL,
    patient_id VARCHAR(64) NOT NULL,
    ward_id VARCHAR(64) NOT NULL,
    nursing_level VARCHAR(32) NOT NULL,
    basis VARCHAR(1000) NOT NULL,
    effective_from_ms BIGINT NOT NULL,
    effective_until_ms BIGINT NOT NULL DEFAULT 0,
    standard_id VARCHAR(64) NOT NULL,
    ordered_by VARCHAR(64) NOT NULL,
    ended_by VARCHAR(64) NOT NULL DEFAULT '',
    reason VARCHAR(500) NOT NULL DEFAULT '',
    row_version BIGINT NOT NULL DEFAULT 1,
    active_encounter_slot TINYINT NULL,
    request_id VARCHAR(128) NOT NULL,
    created_at_ms BIGINT NOT NULL,
    UNIQUE KEY uk_nursing_level_request (request_id),
    UNIQUE KEY uk_nursing_level_active (encounter_no, active_encounter_slot),
    INDEX idx_nursing_level_history (encounter_no, effective_from_ms DESC),
    CHECK (row_version >= 1)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS nursing_tasks (
    task_id VARCHAR(64) PRIMARY KEY,
    encounter_no VARCHAR(64) NOT NULL,
    patient_id VARCHAR(64) NOT NULL,
    ward_id VARCHAR(64) NOT NULL,
    nurse_station_id VARCHAR(64) NOT NULL,
    task_type VARCHAR(64) NOT NULL,
    title VARCHAR(200) NOT NULL,
    requirements VARCHAR(2000) NOT NULL DEFAULT '',
    priority VARCHAR(16) NOT NULL,
    planned_at_ms BIGINT NOT NULL,
    due_at_ms BIGINT NOT NULL,
    assigned_staff_id VARCHAR(64) NOT NULL DEFAULT '',
    status VARCHAR(32) NOT NULL,
    result_json JSON NOT NULL,
    abnormal TINYINT NOT NULL DEFAULT 0,
    double_check_required TINYINT NOT NULL DEFAULT 0,
    primary_staff_id VARCHAR(64) NOT NULL DEFAULT '',
    checker_staff_id VARCHAR(64) NOT NULL DEFAULT '',
    started_at_ms BIGINT NOT NULL DEFAULT 0,
    completed_at_ms BIGINT NOT NULL DEFAULT 0,
    row_version BIGINT NOT NULL DEFAULT 1,
    demo TINYINT NOT NULL DEFAULT 0,
    request_id VARCHAR(128) NOT NULL,
    created_by VARCHAR(64) NOT NULL,
    created_at_ms BIGINT NOT NULL,
    updated_at_ms BIGINT NOT NULL,
    UNIQUE KEY uk_nursing_task_request (request_id),
    INDEX idx_nursing_tasks_board (nurse_station_id, status, due_at_ms),
    INDEX idx_nursing_tasks_assignment (assigned_staff_id, status, due_at_ms),
    CHECK (priority IN ('NORMAL','URGENT','EMERGENT','RESCUE')),
    CHECK (status IN ('PENDING','IN_PROGRESS','COMPLETED','SKIPPED','REFUSED','CANCELLED')),
    CHECK (abnormal IN (0, 1)),
    CHECK (double_check_required IN (0, 1)),
    CHECK (demo IN (0, 1)),
    CHECK (row_version >= 1)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS clinical_handovers (
    handover_id VARCHAR(64) PRIMARY KEY,
    encounter_no VARCHAR(64) NOT NULL,
    patient_id VARCHAR(64) NOT NULL,
    ward_id VARCHAR(64) NOT NULL,
    nurse_station_id VARCHAR(64) NOT NULL,
    shift_code VARCHAR(64) NOT NULL,
    from_staff_id VARCHAR(64) NOT NULL,
    to_staff_id VARCHAR(64) NOT NULL,
    status VARCHAR(32) NOT NULL,
    snapshot_json JSON NOT NULL,
    handover_note VARCHAR(2000) NOT NULL DEFAULT '',
    acknowledged_at_ms BIGINT NOT NULL DEFAULT 0,
    row_version BIGINT NOT NULL DEFAULT 1,
    request_id VARCHAR(128) NOT NULL,
    created_at_ms BIGINT NOT NULL,
    updated_at_ms BIGINT NOT NULL,
    UNIQUE KEY uk_handover_request (request_id),
    INDEX idx_handover_queue (nurse_station_id, to_staff_id, status, created_at_ms DESC),
    CHECK (status IN ('PENDING','ACKNOWLEDGED','CANCELLED')),
    CHECK (from_staff_id <> to_staff_id),
    CHECK (row_version >= 1)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS ward_shift_schedules (
    shift_id VARCHAR(64) PRIMARY KEY,
    ward_id VARCHAR(64) NOT NULL,
    shift_type VARCHAR(32) NOT NULL,
    coverage_scope VARCHAR(1000) NOT NULL,
    primary_staff_id VARCHAR(64) NOT NULL,
    backup_staff_id VARCHAR(64) NOT NULL DEFAULT '',
    escalation_staff_id VARCHAR(64) NOT NULL DEFAULT '',
    starts_at_ms BIGINT NOT NULL,
    ends_at_ms BIGINT NOT NULL,
    status VARCHAR(32) NOT NULL,
    published_by VARCHAR(64) NOT NULL DEFAULT '',
    published_at_ms BIGINT NOT NULL DEFAULT 0,
    row_version BIGINT NOT NULL DEFAULT 1,
    reason VARCHAR(500) NOT NULL,
    request_id VARCHAR(128) NOT NULL,
    created_by VARCHAR(64) NOT NULL,
    created_at_ms BIGINT NOT NULL,
    updated_at_ms BIGINT NOT NULL,
    UNIQUE KEY uk_shift_request (request_id),
    INDEX idx_shift_cover (ward_id, status, starts_at_ms, ends_at_ms),
    CHECK (shift_type IN ('DAY','NIGHT','HOLIDAY','ON_CALL','MULTI_WARD')),
    CHECK (status IN ('DRAFT','PUBLISHED','CANCELLED')),
    CHECK (ends_at_ms > starts_at_ms),
    CHECK (row_version >= 1)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS temporary_coverage_assignments (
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
    UNIQUE KEY uk_coverage_active (staff_id, ward_id, nurse_station_id, coverage_role, active_slot),
    INDEX idx_coverage_lookup (staff_id, ward_id, status, valid_from_ms, valid_until_ms),
    CHECK (staff_kind IN ('DOCTOR','NURSE','OTHER')),
    CHECK (status IN ('ACTIVE','CANCELLED','EXPIRED')),
    CHECK (valid_until_ms > valid_from_ms),
    CHECK (row_version >= 1)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS attending_doctor_changes (
    change_id VARCHAR(64) PRIMARY KEY,
    encounter_no VARCHAR(64) NOT NULL,
    patient_id VARCHAR(64) NOT NULL,
    ward_id VARCHAR(64) NOT NULL,
    from_doctor_id VARCHAR(64) NOT NULL,
    to_doctor_id VARCHAR(64) NOT NULL,
    effective_at_ms BIGINT NOT NULL,
    reason VARCHAR(500) NOT NULL,
    pending_items_json JSON NOT NULL,
    status VARCHAR(32) NOT NULL,
    accepted_at_ms BIGINT NOT NULL DEFAULT 0,
    row_version BIGINT NOT NULL DEFAULT 1,
    request_id VARCHAR(128) NOT NULL,
    created_by VARCHAR(64) NOT NULL,
    created_at_ms BIGINT NOT NULL,
    UNIQUE KEY uk_attending_change_request (request_id),
    INDEX idx_attending_change_encounter (encounter_no, effective_at_ms DESC),
    CHECK (from_doctor_id <> to_doctor_id),
    CHECK (status IN ('PENDING','ACCEPTED','COMPLETED','CANCELLED')),
    CHECK (row_version >= 1)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;
