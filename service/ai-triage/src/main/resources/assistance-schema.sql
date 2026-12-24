CREATE TABLE IF NOT EXISTS ai_triage_patient_assistance_requests (
    patient_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    request_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    question VARCHAR(2000) NOT NULL,
    conversation_summary TEXT,
    status VARCHAR(24) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    created_at_ms BIGINT NOT NULL,
    updated_at_ms BIGINT NOT NULL,
    demo BOOLEAN NOT NULL DEFAULT FALSE,
    PRIMARY KEY (patient_id, request_id),
    INDEX patient_assistance_order (patient_id, created_at_ms, request_id)
) DEFAULT CHARACTER SET utf8mb4;
