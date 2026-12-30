-- Online consultations have no appointment. Preserve the encounter FK and
-- bind each doctor-approved advice turn to its authenticated patient.
CREATE TABLE IF NOT EXISTS ai_triage_online_exam_visits (
    encounter_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin PRIMARY KEY,
    session_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    turn_no INT NOT NULL,
    patient_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    UNIQUE (session_id, turn_no),
    FOREIGN KEY (encounter_id) REFERENCES ai_triage_encounters(encounter_id)
) DEFAULT CHARACTER SET utf8mb4;

CREATE TABLE IF NOT EXISTS ai_triage_exam_orders (
    exam_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin PRIMARY KEY,
    encounter_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    request_id VARCHAR(128) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    code VARCHAR(32) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    name VARCHAR(100) NOT NULL,
    price_cents BIGINT NOT NULL CHECK (price_cents > 0),
    note TEXT NOT NULL,
    status VARCHAR(16) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    created_at_ms BIGINT NOT NULL,
    receipt_no VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin UNIQUE,
    paid_at_ms BIGINT,
    accepted_at_ms BIGINT,
    published_at_ms BIGINT,
    reviewed_at_ms BIGINT,
    cancelled_at_ms BIGINT,
    lab_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin,
    summary TEXT,
    report_text TEXT,
    UNIQUE (encounter_id, request_id),
    INDEX exam_status_queue (status, created_at_ms, exam_id),
    INDEX exam_operator_queue (lab_id, status, created_at_ms),
    CONSTRAINT exam_encounter FOREIGN KEY (encounter_id) REFERENCES ai_triage_encounters (encounter_id),
    CONSTRAINT exam_status CHECK (status IN ('UNPAID', 'PAID', 'ACCEPTED', 'PUBLISHED', 'REVIEWED', 'CANCELLED'))
) DEFAULT CHARACTER SET utf8mb4;

-- Additive lab state. Keeping call/sampling timestamps in a companion table lets
-- existing installations run this schema repeatedly without an ALTER migration.
CREATE TABLE IF NOT EXISTS ai_triage_lab_states (
    exam_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin PRIMARY KEY,
    called_at_ms BIGINT,
    performed_at_ms BIGINT,
    CONSTRAINT lab_state_exam FOREIGN KEY (exam_id) REFERENCES ai_triage_exam_orders (exam_id)
) DEFAULT CHARACTER SET utf8mb4;

-- One durable settlement task per examination order. The examination row keeps
-- its clinical state; billing state and the current intent live here so older
-- installations can add the workflow without rewriting existing orders.
CREATE TABLE IF NOT EXISTS ai_triage_exam_settlements (
    exam_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin PRIMARY KEY,
    order_no VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin,
    billing_status VARCHAR(16) CHARACTER SET ascii COLLATE ascii_bin,
    action VARCHAR(16) CHARACTER SET ascii COLLATE ascii_bin,
    auto_pay_eligible BOOLEAN NOT NULL DEFAULT FALSE,
    refund_requested BOOLEAN NOT NULL DEFAULT FALSE,
    cancel_requested BOOLEAN NOT NULL DEFAULT FALSE,
    terminal BOOLEAN NOT NULL DEFAULT FALSE,
    lease_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin,
    lease_until_ms BIGINT,
    attempts INT NOT NULL DEFAULT 0,
    available_at_ms BIGINT NOT NULL,
    paid_at_ms BIGINT,
    created_at_ms BIGINT NOT NULL,
    updated_at_ms BIGINT NOT NULL,
    UNIQUE KEY exam_settlement_order (order_no),
    INDEX exam_settlement_due (terminal, available_at_ms, lease_until_ms, exam_id),
    CONSTRAINT exam_settlement_exam FOREIGN KEY (exam_id)
        REFERENCES ai_triage_exam_orders (exam_id),
    CONSTRAINT exam_settlement_billing_status CHECK
        (billing_status IS NULL OR billing_status IN
         ('UNPAID', 'FAILED', 'PAYING', 'PAID', 'REFUNDING', 'REFUNDED', 'CANCELLED')),
    CONSTRAINT exam_settlement_action CHECK
        (action IS NULL OR action IN ('SYNC', 'REFUND', 'CANCEL'))
) DEFAULT CHARACTER SET utf8mb4;

-- One ordered event per lab order. A later state is never delivered before every
-- earlier event for the same order has been acknowledged by exam-scheduling.
CREATE TABLE IF NOT EXISTS ai_triage_lab_outbox (
    event_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin PRIMARY KEY,
    exam_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    event_seq INT NOT NULL,
    event_type VARCHAR(24) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    payload MEDIUMTEXT NOT NULL,
    status VARCHAR(16) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT 'PENDING',
    attempts INT NOT NULL DEFAULT 0,
    available_at_ms BIGINT NOT NULL,
    lease_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin,
    lease_until_ms BIGINT,
    last_error VARCHAR(500),
    created_at_ms BIGINT NOT NULL,
    sent_at_ms BIGINT,
    UNIQUE KEY lab_outbox_order_seq (exam_id, event_seq),
    INDEX lab_outbox_due (status, available_at_ms, created_at_ms, event_id),
    CONSTRAINT lab_outbox_exam FOREIGN KEY (exam_id) REFERENCES ai_triage_exam_orders (exam_id),
    CONSTRAINT lab_outbox_type CHECK (event_type IN ('TASK_SYNC', 'QUEUE_UPDATE')),
    CONSTRAINT lab_outbox_state CHECK (status IN ('PENDING', 'PROCESSING', 'RETRY', 'SENT'))
) DEFAULT CHARACTER SET utf8mb4;
