SET @add_archive_content = (
    SELECT IF(
        COUNT(*) = 0,
        'ALTER TABLE export_tasks ADD COLUMN archive_content MEDIUMTEXT NULL',
        'SELECT 1'
    )
    FROM information_schema.COLUMNS
    WHERE TABLE_SCHEMA=DATABASE()
      AND TABLE_NAME='export_tasks'
      AND COLUMN_NAME='archive_content'
);
PREPARE add_archive_content FROM @add_archive_content;
EXECUTE add_archive_content;
DEALLOCATE PREPARE add_archive_content;

SET @add_archive_manifest = (
    SELECT IF(
        COUNT(*) = 0,
        'ALTER TABLE export_tasks ADD COLUMN archive_manifest_json JSON NULL',
        'SELECT 1'
    )
    FROM information_schema.COLUMNS
    WHERE TABLE_SCHEMA=DATABASE()
      AND TABLE_NAME='export_tasks'
      AND COLUMN_NAME='archive_manifest_json'
);
PREPARE add_archive_manifest FROM @add_archive_manifest;
EXECUTE add_archive_manifest;
DEALLOCATE PREPARE add_archive_manifest;

CREATE TABLE IF NOT EXISTS export_blobs (
    task_id VARCHAR(64) PRIMARY KEY,
    content LONGBLOB NOT NULL,
    created_at_ms BIGINT NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;
