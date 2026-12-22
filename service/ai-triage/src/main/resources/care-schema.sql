CREATE TABLE IF NOT EXISTS ai_triage_care_documents (
    patient_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    kind VARCHAR(24) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    document_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    status VARCHAR(24) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    created_at_ms BIGINT NOT NULL,
    demo BOOLEAN NOT NULL DEFAULT FALSE,
    body JSON NOT NULL,
    PRIMARY KEY (patient_id, kind, document_id),
    INDEX patient_document_order (patient_id, kind, created_at_ms, document_id)
) DEFAULT CHARACTER SET utf8mb4;

CREATE TABLE IF NOT EXISTS ai_triage_guide_prints (
    patient_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    prescription_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    print_count INT NOT NULL,
    PRIMARY KEY (patient_id, prescription_id)
) DEFAULT CHARACTER SET utf8mb4;

CREATE TABLE IF NOT EXISTS ai_triage_followup_plans (
    patient_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    disease VARCHAR(150) NOT NULL,
    plan_type VARCHAR(80) NOT NULL,
    created_at_ms BIGINT NOT NULL,
    demo BOOLEAN NOT NULL DEFAULT FALSE,
    PRIMARY KEY (patient_id, id)
) DEFAULT CHARACTER SET utf8mb4;

CREATE TABLE IF NOT EXISTS ai_triage_followup_tasks (
    patient_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    plan_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    due_at_ms BIGINT NOT NULL,
    created_at_ms BIGINT NOT NULL,
    submitted_at_ms BIGINT,
    answers JSON,
    PRIMARY KEY (patient_id, id),
    FOREIGN KEY (patient_id, plan_id) REFERENCES ai_triage_followup_plans (patient_id, id),
    INDEX patient_followup_order (patient_id, submitted_at_ms, due_at_ms, id)
) DEFAULT CHARACTER SET utf8mb4;
