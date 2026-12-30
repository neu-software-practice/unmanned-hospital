SET @add_signature_columns = (
    SELECT IF(
        COUNT(*) = 0,
        'ALTER TABLE document_versions ADD COLUMN signed TINYINT NOT NULL DEFAULT 0, ADD COLUMN signature_id VARCHAR(64) NOT NULL DEFAULT '''', ADD COLUMN signer_id VARCHAR(64) NOT NULL DEFAULT '''', ADD COLUMN signature_statement VARCHAR(500) NOT NULL DEFAULT '''', ADD COLUMN signature_content_hash CHAR(64) NOT NULL DEFAULT '''', ADD COLUMN signed_at_ms BIGINT NOT NULL DEFAULT 0, ADD COLUMN signature_request_id VARCHAR(128) NOT NULL DEFAULT ''''',
        'SELECT 1'
    )
    FROM information_schema.COLUMNS
    WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='document_versions'
      AND COLUMN_NAME='signed'
);
PREPARE add_signature_columns FROM @add_signature_columns;
EXECUTE add_signature_columns;
DEALLOCATE PREPARE add_signature_columns;

SET @copy_document_signatures = (
    SELECT IF(
        COUNT(*) > 0,
        'UPDATE document_versions v JOIN document_signatures s ON s.version_id=v.version_id SET v.signed=1,v.signature_id=s.signature_id,v.signer_id=s.signer_id,v.signature_statement=s.statement,v.signature_content_hash=s.content_hash,v.signed_at_ms=s.signed_at_ms,v.signature_request_id=s.request_id',
        'SELECT 1'
    )
    FROM information_schema.TABLES
    WHERE TABLE_SCHEMA=DATABASE()
      AND TABLE_NAME='document_signatures'
);
PREPARE copy_document_signatures FROM @copy_document_signatures;
EXECUTE copy_document_signatures;
DEALLOCATE PREPARE copy_document_signatures;

DROP TABLE IF EXISTS document_signatures;
