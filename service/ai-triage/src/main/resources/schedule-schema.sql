CREATE TABLE IF NOT EXISTS ai_triage_weekly_schedules (
    week_start DATE NOT NULL,
    department VARCHAR(100) NOT NULL,
    revision INT NOT NULL,
    body MEDIUMTEXT NOT NULL,
    updated_by VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    published_at_ms BIGINT,
    PRIMARY KEY (week_start, department)
) DEFAULT CHARACTER SET utf8mb4;

CREATE TABLE IF NOT EXISTS ai_triage_weekly_schedule_revisions (
    week_start DATE NOT NULL,
    department VARCHAR(100) NOT NULL,
    revision INT NOT NULL,
    body MEDIUMTEXT NOT NULL,
    created_by VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    created_at_ms BIGINT NOT NULL,
    published_at_ms BIGINT,
    PRIMARY KEY (week_start, department, revision)
) DEFAULT CHARACTER SET utf8mb4;

INSERT INTO ai_triage_weekly_schedule_revisions
    (week_start, department, revision, body, created_by, created_at_ms, published_at_ms)
SELECT schedule_row.week_start, schedule_row.department, schedule_row.revision, schedule_row.body, schedule_row.updated_by,
       COALESCE(schedule_row.published_at_ms, 0), schedule_row.published_at_ms
  FROM ai_triage_weekly_schedules schedule_row
 WHERE NOT EXISTS (
       SELECT 1 FROM ai_triage_weekly_schedule_revisions history
        WHERE history.week_start = schedule_row.week_start
          AND history.department = schedule_row.department
          AND history.revision = schedule_row.revision
 );
