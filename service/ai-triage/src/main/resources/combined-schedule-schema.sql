CREATE TABLE IF NOT EXISTS ai_triage_combined_weekly_schedules (
    week_start DATE NOT NULL,
    plan_revision INT NOT NULL,
    body MEDIUMTEXT NOT NULL,
    updated_by VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    published_at_ms BIGINT,
    PRIMARY KEY (week_start)
) DEFAULT CHARACTER SET utf8mb4;

CREATE TABLE IF NOT EXISTS ai_triage_combined_weekly_schedule_revisions (
    week_start DATE NOT NULL,
    plan_revision INT NOT NULL,
    body MEDIUMTEXT NOT NULL,
    created_by VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    created_at_ms BIGINT NOT NULL,
    published_at_ms BIGINT,
    PRIMARY KEY (week_start, plan_revision)
) DEFAULT CHARACTER SET utf8mb4;

INSERT INTO ai_triage_combined_weekly_schedule_revisions
    (week_start, plan_revision, body, created_by, created_at_ms, published_at_ms)
SELECT combined.week_start, combined.plan_revision, combined.body, combined.updated_by,
       COALESCE(combined.published_at_ms, 0), combined.published_at_ms
  FROM ai_triage_combined_weekly_schedules combined
 WHERE NOT EXISTS (
       SELECT 1 FROM ai_triage_combined_weekly_schedule_revisions history
        WHERE history.week_start = combined.week_start
          AND history.plan_revision = combined.plan_revision
 );
