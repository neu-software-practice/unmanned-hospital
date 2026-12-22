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
