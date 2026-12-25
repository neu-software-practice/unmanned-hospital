CREATE TABLE IF NOT EXISTS ai_triage_registration_rates (
    rate_code VARCHAR(16) CHARACTER SET ascii COLLATE ascii_bin PRIMARY KEY,
    fee_cents INT NOT NULL CHECK (fee_cents >= 0)
) DEFAULT CHARACTER SET utf8mb4;

CREATE TABLE IF NOT EXISTS ai_triage_slots (
    slot_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin PRIMARY KEY,
    doctor_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    doctor_name VARCHAR(100) NOT NULL,
    department VARCHAR(100) NOT NULL,
    visit_date DATE NOT NULL,
    time_slot VARCHAR(2) NOT NULL,
    capacity INT NOT NULL CHECK (capacity > 0),
    published BOOLEAN NOT NULL DEFAULT FALSE,
    CONSTRAINT ai_triage_slot_period CHECK (time_slot IN ('AM', 'PM')),
    UNIQUE (doctor_id, visit_date, time_slot)
) DEFAULT CHARACTER SET utf8mb4;

CREATE TABLE IF NOT EXISTS ai_triage_appointments (
    appointment_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin PRIMARY KEY,
    patient_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    slot_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    status VARCHAR(10) NOT NULL,
    created_at_ms BIGINT NOT NULL,
    CONSTRAINT ai_triage_appointment_slot FOREIGN KEY (slot_id) REFERENCES ai_triage_slots (slot_id),
    CONSTRAINT ai_triage_appointment_status CHECK (status IN ('BOOKED', 'CANCELLED')),
    INDEX ai_triage_slot_appointments (slot_id, status),
    INDEX ai_triage_patient_appointments (patient_id, created_at_ms, appointment_id)
) DEFAULT CHARACTER SET utf8mb4;

CREATE TABLE IF NOT EXISTS ai_triage_booking_requests (
    patient_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    request_id VARCHAR(135) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    slot_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    appointment_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    PRIMARY KEY (patient_id, request_id)
) DEFAULT CHARACTER SET utf8mb4;

CREATE TABLE IF NOT EXISTS ai_triage_appointment_visits (
    appointment_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin PRIMARY KEY,
    status VARCHAR(16),
    checked_in_at_ms BIGINT,
    CONSTRAINT ai_triage_visit_appointment FOREIGN KEY (appointment_id) REFERENCES ai_triage_appointments (appointment_id),
    CONSTRAINT ai_triage_visit_status CHECK (status IN ('IN_PROGRESS', 'COMPLETED'))
) DEFAULT CHARACTER SET utf8mb4;

CREATE TABLE IF NOT EXISTS ai_triage_health_chat (
    id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin PRIMARY KEY,
    patient_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    session_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    question VARCHAR(1200) NOT NULL,
    answer TEXT NOT NULL,
    feedback VARCHAR(8),
    created_at_ms BIGINT NOT NULL,
    INDEX ai_triage_health_chat_patient (patient_id, session_id, created_at_ms, id),
    CONSTRAINT ai_triage_health_chat_feedback CHECK (feedback IN ('GOOD', 'BAD'))
) DEFAULT CHARACTER SET utf8mb4;

CREATE TABLE IF NOT EXISTS ai_triage_patient_contact_profiles (
    patient_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin PRIMARY KEY,
    display_name VARCHAR(64) NOT NULL,
    phone VARCHAR(32) NOT NULL,
    avatar_media_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL
) DEFAULT CHARACTER SET utf8mb4;

CREATE TABLE IF NOT EXISTS ai_triage_patient_wechat (
    app_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    open_id VARCHAR(128) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    patient_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    PRIMARY KEY (app_id, open_id),
    UNIQUE (app_id, patient_id)
) DEFAULT CHARACTER SET utf8mb4;

CREATE TABLE IF NOT EXISTS ai_triage_appointment_summaries (
    appointment_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin PRIMARY KEY,
    triage_summary TEXT NOT NULL
) DEFAULT CHARACTER SET utf8mb4;

CREATE TABLE IF NOT EXISTS ai_triage_encounters (
    encounter_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin PRIMARY KEY,
    appointment_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL UNIQUE,
    doctor_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    doctor_name VARCHAR(100) NOT NULL,
    department VARCHAR(100) NOT NULL,
    started_at_ms BIGINT NOT NULL,
    signed_at_ms BIGINT,
    version BIGINT NOT NULL DEFAULT 0,
    chief_complaint TEXT NOT NULL,
    present_illness TEXT NOT NULL,
    past_history TEXT NOT NULL,
    physical_examination TEXT NOT NULL,
    diagnosis TEXT NOT NULL,
    treatment TEXT NOT NULL,
    CONSTRAINT ai_triage_encounter_appointment FOREIGN KEY (appointment_id) REFERENCES ai_triage_appointments (appointment_id)
) DEFAULT CHARACTER SET utf8mb4;

-- One row per signed prescription. Only delivery metadata changes after signature.
CREATE TABLE IF NOT EXISTS ai_triage_prescription_outbox (
    prescription_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin PRIMARY KEY,
    encounter_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL UNIQUE,
    total_amount_cents BIGINT NOT NULL CHECK (total_amount_cents > 0),
    items MEDIUMTEXT NOT NULL,
    status VARCHAR(16) NOT NULL DEFAULT 'PENDING',
    order_no VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin,
    error_message VARCHAR(500),
    available_at_ms BIGINT NOT NULL,
    attempts INT NOT NULL DEFAULT 0,
    lease_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin,
    INDEX prescription_due (status, available_at_ms, prescription_id),
    CONSTRAINT prescription_encounter FOREIGN KEY (encounter_id) REFERENCES ai_triage_encounters (encounter_id),
    CONSTRAINT prescription_status CHECK (status IN ('PENDING', 'ORDERED', 'FAILED'))
) DEFAULT CHARACTER SET utf8mb4;

-- Draft items are editable and never consumed by the settlement worker.
CREATE TABLE IF NOT EXISTS ai_triage_prescription_drafts (
    encounter_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin PRIMARY KEY,
    items MEDIUMTEXT NOT NULL,
    FOREIGN KEY (encounter_id) REFERENCES ai_triage_encounters (encounter_id)
) DEFAULT CHARACTER SET utf8mb4;

-- Withdrawing a terminal task archives the last effective prescription before freeing its unique slot.
CREATE TABLE IF NOT EXISTS ai_triage_prescription_history (
    prescription_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin PRIMARY KEY,
    encounter_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    version BIGINT NOT NULL,
    withdrawn_at_ms BIGINT NOT NULL,
    reason VARCHAR(200) NOT NULL,
    order_status VARCHAR(24) NOT NULL,
    snapshot MEDIUMTEXT NOT NULL,
    UNIQUE (encounter_id, version),
    FOREIGN KEY (encounter_id) REFERENCES ai_triage_encounters (encounter_id)
) DEFAULT CHARACTER SET utf8mb4;

-- Outpatient call queue. A lock row serializes lazy queue generation and calling per doctor-day.
CREATE TABLE IF NOT EXISTS ai_triage_call_queue_locks (
    doctor_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    visit_date DATE NOT NULL,
    PRIMARY KEY (doctor_id, visit_date)
) DEFAULT CHARACTER SET utf8mb4;

-- One stable queue row per checked-in appointment. IN_PROGRESS/COMPLETED are derived from visits.
CREATE TABLE IF NOT EXISTS ai_triage_call_queue_entries (
    appointment_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin PRIMARY KEY,
    doctor_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    visit_date DATE NOT NULL,
    time_slot VARCHAR(2) NOT NULL,
    queue_no VARCHAR(16) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    queue_order BIGINT NOT NULL,
    status VARCHAR(16) NOT NULL DEFAULT 'WAITING',
    called_at_ms BIGINT,
    skipped_at_ms BIGINT,
    updated_at_ms BIGINT NOT NULL,
    UNIQUE (doctor_id, visit_date, time_slot, queue_no),
    UNIQUE (doctor_id, visit_date, time_slot, queue_order),
    INDEX ai_triage_call_queue_scan (doctor_id, visit_date, time_slot, queue_order),
    CONSTRAINT ai_triage_call_queue_appointment FOREIGN KEY (appointment_id) REFERENCES ai_triage_appointments (appointment_id),
    CONSTRAINT ai_triage_call_queue_status CHECK (status IN ('WAITING', 'CALLED', 'SKIPPED'))
) DEFAULT CHARACTER SET utf8mb4;

-- Doctor call-next retries with the same X-Request-ID replay the first called appointment.
CREATE TABLE IF NOT EXISTS ai_triage_call_next_requests (
    doctor_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    request_id VARCHAR(128) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    appointment_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    created_at_ms BIGINT NOT NULL,
    PRIMARY KEY (doctor_id, request_id),
    CONSTRAINT ai_triage_call_next_appointment FOREIGN KEY (appointment_id) REFERENCES ai_triage_appointments (appointment_id)
) DEFAULT CHARACTER SET utf8mb4;
