CREATE TABLE IF NOT EXISTS ai_triage_weekly_schedules (
    week_start DATE NOT NULL,
    department VARCHAR(100) NOT NULL,
    revision INT NOT NULL,
    body MEDIUMTEXT NOT NULL,
    updated_by VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    published_at_ms BIGINT,
    PRIMARY KEY (week_start, department)
) DEFAULT CHARACTER SET utf8mb4;
