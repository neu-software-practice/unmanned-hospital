SET @drop_old_bed_status_check = (
    SELECT IF(
        COUNT(*) > 0,
        'ALTER TABLE beds DROP CHECK beds_chk_1',
        'SELECT 1'
    )
    FROM information_schema.TABLE_CONSTRAINTS
    WHERE CONSTRAINT_SCHEMA=DATABASE()
      AND TABLE_NAME='beds'
      AND CONSTRAINT_NAME='beds_chk_1'
      AND CONSTRAINT_TYPE='CHECK'
);
PREPARE drop_old_bed_status_check FROM @drop_old_bed_status_check;
EXECUTE drop_old_bed_status_check;
DEALLOCATE PREPARE drop_old_bed_status_check;

SET @add_bed_status_check = (
    SELECT IF(
        COUNT(*) = 0,
        'ALTER TABLE beds ADD CONSTRAINT chk_bed_status CHECK (status IN (''AVAILABLE'',''RESERVED'',''OCCUPIED'',''CLEANING'',''DISABLED'',''MAINTENANCE''))',
        'SELECT 1'
    )
    FROM information_schema.TABLE_CONSTRAINTS
    WHERE CONSTRAINT_SCHEMA=DATABASE()
      AND TABLE_NAME='beds'
      AND CONSTRAINT_NAME='chk_bed_status'
      AND CONSTRAINT_TYPE='CHECK'
);
PREPARE add_bed_status_check FROM @add_bed_status_check;
EXECUTE add_bed_status_check;
DEALLOCATE PREPARE add_bed_status_check;

CREATE TABLE IF NOT EXISTS pre_admissions (
    pre_admission_no VARCHAR(64) PRIMARY KEY,
    case_no VARCHAR(64) NOT NULL,
    patient_id VARCHAR(64) NOT NULL,
    source VARCHAR(32) NOT NULL,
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
    INDEX idx_pre_admission_ward_status (preferred_ward_id, status, expected_admitted_at_ms),
    INDEX idx_pre_admission_patient (patient_id, created_at_ms DESC),
    CHECK (source IN ('OUTPATIENT','EMERGENCY','INTERNAL_TRANSFER','EXTERNAL_TRANSFER','DIRECT')),
    CHECK (priority IN ('NORMAL','URGENT','EMERGENT','RESCUE')),
    CHECK (status IN ('PENDING','WAITING','RESERVED','ADMITTED','CANCELLED','EXPIRED')),
    CHECK (version >= 1),
    CHECK (demo IN (0, 1))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS bed_reservations (
    reservation_no VARCHAR(64) PRIMARY KEY,
    pre_admission_no VARCHAR(64) NOT NULL,
    patient_id VARCHAR(64) NOT NULL,
    ward_id VARCHAR(64) NOT NULL,
    bed_id VARCHAR(64) NOT NULL,
    status VARCHAR(32) NOT NULL,
    reserved_at_ms BIGINT NOT NULL,
    expires_at_ms BIGINT NOT NULL,
    ended_at_ms BIGINT NOT NULL DEFAULT 0,
    reason VARCHAR(500) NOT NULL DEFAULT '',
    actor_id VARCHAR(64) NOT NULL,
    request_id VARCHAR(128) NOT NULL,
    active_bed_slot TINYINT NULL,
    active_pre_admission_slot TINYINT NULL,
    UNIQUE KEY uk_reservation_request (request_id),
    UNIQUE KEY uk_reservation_active_bed (bed_id, active_bed_slot),
    UNIQUE KEY uk_reservation_active_pre_admission (pre_admission_no, active_pre_admission_slot),
    INDEX idx_reservation_expiry (status, expires_at_ms),
    INDEX idx_reservation_patient (patient_id, reserved_at_ms DESC),
    CHECK (status IN ('ACTIVE','CONSUMED','CANCELLED','EXPIRED')),
    CHECK (expires_at_ms > reserved_at_ms)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS bed_waitlist_entries (
    waitlist_id VARCHAR(64) PRIMARY KEY,
    pre_admission_no VARCHAR(64) NOT NULL,
    patient_id VARCHAR(64) NOT NULL,
    ward_id VARCHAR(64) NOT NULL,
    priority VARCHAR(16) NOT NULL,
    status VARCHAR(32) NOT NULL,
    enqueued_at_ms BIGINT NOT NULL,
    expires_at_ms BIGINT NOT NULL DEFAULT 0,
    ended_at_ms BIGINT NOT NULL DEFAULT 0,
    request_id VARCHAR(128) NOT NULL,
    active_pre_admission_slot TINYINT NULL,
    UNIQUE KEY uk_waitlist_request (request_id),
    UNIQUE KEY uk_waitlist_active_pre_admission (pre_admission_no, active_pre_admission_slot),
    INDEX idx_waitlist_queue (ward_id, status, priority, enqueued_at_ms),
    CHECK (priority IN ('NORMAL','URGENT','EMERGENT','RESCUE')),
    CHECK (status IN ('WAITING','ALLOCATED','CANCELLED','EXPIRED'))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS bed_cleaning_tasks (
    task_id VARCHAR(64) PRIMARY KEY,
    bed_id VARCHAR(64) NOT NULL,
    ward_id VARCHAR(64) NOT NULL,
    encounter_no VARCHAR(64) NOT NULL DEFAULT '',
    status VARCHAR(32) NOT NULL,
    priority VARCHAR(16) NOT NULL DEFAULT 'NORMAL',
    reason VARCHAR(500) NOT NULL,
    requested_at_ms BIGINT NOT NULL,
    due_at_ms BIGINT NOT NULL,
    started_by VARCHAR(64) NOT NULL DEFAULT '',
    started_at_ms BIGINT NOT NULL DEFAULT 0,
    completed_by VARCHAR(64) NOT NULL DEFAULT '',
    completed_at_ms BIGINT NOT NULL DEFAULT 0,
    version BIGINT NOT NULL DEFAULT 1,
    actor_id VARCHAR(64) NOT NULL,
    request_id VARCHAR(128) NOT NULL,
    active_bed_slot TINYINT NULL,
    UNIQUE KEY uk_cleaning_request (request_id),
    UNIQUE KEY uk_cleaning_active_bed (bed_id, active_bed_slot),
    INDEX idx_cleaning_ward_status (ward_id, status, due_at_ms),
    CHECK (status IN ('PENDING','IN_PROGRESS','COMPLETED','CANCELLED')),
    CHECK (priority IN ('NORMAL','URGENT')),
    CHECK (version >= 1)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS inpatient_lifecycle_events (
    event_id VARCHAR(64) PRIMARY KEY,
    aggregate_type VARCHAR(32) NOT NULL,
    aggregate_id VARCHAR(64) NOT NULL,
    event_type VARCHAR(64) NOT NULL,
    payload_json JSON NOT NULL,
    effective_at_ms BIGINT NOT NULL,
    recorded_at_ms BIGINT NOT NULL,
    actor_id VARCHAR(64) NOT NULL,
    request_id VARCHAR(128) NOT NULL,
    idempotency_key VARCHAR(192) NOT NULL,
    UNIQUE KEY uk_lifecycle_event_idempotency (idempotency_key),
    INDEX idx_lifecycle_aggregate (aggregate_type, aggregate_id, effective_at_ms DESC)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;
