CREATE TABLE IF NOT EXISTS hospital_campuses (
    campus_id VARCHAR(64) PRIMARY KEY,
    name VARCHAR(128) NOT NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'ACTIVE',
    row_version BIGINT NOT NULL DEFAULT 1,
    request_id VARCHAR(128) NOT NULL,
    created_by VARCHAR(64) NOT NULL,
    created_at_ms BIGINT NOT NULL,
    updated_at_ms BIGINT NOT NULL,
    UNIQUE KEY uk_campus_request (request_id),
    UNIQUE KEY uk_campus_name (name),
    CHECK (status IN ('ACTIVE','DISABLED')),
    CHECK (row_version >= 1)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS hospital_departments (
    department_id VARCHAR(64) PRIMARY KEY,
    campus_id VARCHAR(64) NOT NULL,
    name VARCHAR(128) NOT NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'ACTIVE',
    row_version BIGINT NOT NULL DEFAULT 1,
    request_id VARCHAR(128) NOT NULL,
    created_by VARCHAR(64) NOT NULL,
    created_at_ms BIGINT NOT NULL,
    updated_at_ms BIGINT NOT NULL,
    UNIQUE KEY uk_department_request (request_id),
    UNIQUE KEY uk_department_name (campus_id, name),
    INDEX idx_department_campus (campus_id, status),
    CHECK (status IN ('ACTIVE','DISABLED')),
    CHECK (row_version >= 1)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

SET @ddl = IF(
  (SELECT COUNT(*) FROM information_schema.COLUMNS
   WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='wards' AND COLUMN_NAME='campus_id')=0,
  'ALTER TABLE wards ADD COLUMN campus_id VARCHAR(64) NOT NULL DEFAULT '''' AFTER department',
  'DO 0'
);
PREPARE medicalrecordassistant_stmt FROM @ddl;
EXECUTE medicalrecordassistant_stmt;
DEALLOCATE PREPARE medicalrecordassistant_stmt;

SET @ddl = IF(
  (SELECT COUNT(*) FROM information_schema.COLUMNS
   WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='wards' AND COLUMN_NAME='department_id')=0,
  'ALTER TABLE wards ADD COLUMN department_id VARCHAR(64) NOT NULL DEFAULT '''' AFTER campus_id',
  'DO 0'
);
PREPARE medicalrecordassistant_stmt FROM @ddl;
EXECUTE medicalrecordassistant_stmt;
DEALLOCATE PREPARE medicalrecordassistant_stmt;

SET @ddl = IF(
  (SELECT COUNT(*) FROM information_schema.STATISTICS
   WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='wards'
     AND INDEX_NAME='idx_wards_master_scope')=0,
  'ALTER TABLE wards ADD INDEX idx_wards_master_scope (campus_id, department_id, enabled)',
  'DO 0'
);
PREPARE medicalrecordassistant_stmt FROM @ddl;
EXECUTE medicalrecordassistant_stmt;
DEALLOCATE PREPARE medicalrecordassistant_stmt;
