CREATE TABLE IF NOT EXISTS ai_triage_previsit_summaries (
    appointment_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin PRIMARY KEY,
    summary TEXT NOT NULL,
    confirmed_at_ms BIGINT NOT NULL,
    version BIGINT NOT NULL,
    FOREIGN KEY (appointment_id) REFERENCES ai_triage_appointments (appointment_id)
) DEFAULT CHARACTER SET utf8mb4;
