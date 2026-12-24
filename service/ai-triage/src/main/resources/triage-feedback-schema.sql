CREATE TABLE IF NOT EXISTS ai_triage_recommendations (
    recommendation_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin PRIMARY KEY,
    patient_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    department VARCHAR(100) NOT NULL,
    created_at_ms BIGINT NOT NULL,
    appointment_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin UNIQUE,
    CONSTRAINT ai_triage_recommendation_appointment FOREIGN KEY (appointment_id)
        REFERENCES ai_triage_appointments (appointment_id) ON DELETE SET NULL
) DEFAULT CHARACTER SET utf8mb4;

CREATE TABLE IF NOT EXISTS ai_triage_recommendation_feedback (
    recommendation_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    actor_role VARCHAR(10) NOT NULL CHECK (actor_role IN ('PATIENT', 'DOCTOR')),
    suitable BOOLEAN NOT NULL,
    reason VARCHAR(300),
    updated_at_ms BIGINT NOT NULL,
    PRIMARY KEY (recommendation_id, actor_role),
    CONSTRAINT ai_triage_feedback_recommendation FOREIGN KEY (recommendation_id)
        REFERENCES ai_triage_recommendations (recommendation_id) ON DELETE CASCADE
) DEFAULT CHARACTER SET utf8mb4;
