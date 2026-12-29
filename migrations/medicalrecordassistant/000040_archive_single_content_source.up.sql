DROP TABLE IF EXISTS export_blobs;

SET @drop_archive_content = (
    SELECT IF(
        COUNT(*) > 0,
        'ALTER TABLE export_tasks DROP COLUMN archive_content',
        'SELECT 1'
    )
    FROM information_schema.COLUMNS
    WHERE TABLE_SCHEMA=DATABASE()
      AND TABLE_NAME='export_tasks'
      AND COLUMN_NAME='archive_content'
);
PREPARE drop_archive_content FROM @drop_archive_content;
EXECUTE drop_archive_content;
DEALLOCATE PREPARE drop_archive_content;

SET @drop_archive_manifest = (
    SELECT IF(
        COUNT(*) > 0,
        'ALTER TABLE export_tasks DROP COLUMN archive_manifest_json',
        'SELECT 1'
    )
    FROM information_schema.COLUMNS
    WHERE TABLE_SCHEMA=DATABASE()
      AND TABLE_NAME='export_tasks'
      AND COLUMN_NAME='archive_manifest_json'
);
PREPARE drop_archive_manifest FROM @drop_archive_manifest;
EXECUTE drop_archive_manifest;
DEALLOCATE PREPARE drop_archive_manifest;
