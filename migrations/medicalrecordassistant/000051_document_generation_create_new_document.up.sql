SET @add_generation_create_new_document = (
    SELECT IF(
        COUNT(*) = 0,
        'ALTER TABLE document_generation_tasks ADD COLUMN create_new_document TINYINT(1) NOT NULL DEFAULT 0 AFTER document_id',
        'SELECT 1'
    )
    FROM information_schema.COLUMNS
    WHERE TABLE_SCHEMA = DATABASE()
      AND TABLE_NAME = 'document_generation_tasks'
      AND COLUMN_NAME = 'create_new_document'
);
PREPARE add_generation_create_new_document FROM @add_generation_create_new_document;
EXECUTE add_generation_create_new_document;
DEALLOCATE PREPARE add_generation_create_new_document;
