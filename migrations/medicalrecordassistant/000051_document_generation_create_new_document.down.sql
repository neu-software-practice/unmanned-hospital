SET @drop_generation_create_new_document = (
    SELECT IF(
        COUNT(*) > 0,
        'ALTER TABLE document_generation_tasks DROP COLUMN create_new_document',
        'SELECT 1'
    )
    FROM information_schema.COLUMNS
    WHERE TABLE_SCHEMA = DATABASE()
      AND TABLE_NAME = 'document_generation_tasks'
      AND COLUMN_NAME = 'create_new_document'
);
PREPARE drop_generation_create_new_document FROM @drop_generation_create_new_document;
EXECUTE drop_generation_create_new_document;
DEALLOCATE PREPARE drop_generation_create_new_document;
