CREATE TABLE IF NOT EXISTS document_signatures (
    signature_id VARCHAR(64) PRIMARY KEY,
    document_id VARCHAR(64) NOT NULL,
    version_id VARCHAR(64) NOT NULL,
    signer_id VARCHAR(64) NOT NULL,
    statement VARCHAR(500) NOT NULL,
    content_hash CHAR(64) NOT NULL,
    signed_at_ms BIGINT NOT NULL,
    request_id VARCHAR(128) NOT NULL,
    UNIQUE KEY uk_signature_version (version_id),
    UNIQUE KEY uk_signature_request (request_id),
    INDEX idx_signatures_document (document_id, signed_at_ms DESC)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

INSERT IGNORE INTO document_signatures
 (signature_id,document_id,version_id,signer_id,statement,content_hash,signed_at_ms,request_id)
SELECT signature_id,document_id,version_id,signer_id,signature_statement,
       signature_content_hash,signed_at_ms,signature_request_id
FROM document_versions WHERE signed=1;

ALTER TABLE document_versions
    DROP COLUMN signature_request_id,
    DROP COLUMN signed_at_ms,
    DROP COLUMN signature_content_hash,
    DROP COLUMN signature_statement,
    DROP COLUMN signer_id,
    DROP COLUMN signature_id,
    DROP COLUMN signed;
