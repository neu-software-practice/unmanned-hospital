SET @ddl = IF(
  (SELECT COUNT(*) FROM information_schema.COLUMNS
   WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'nursing_tasks'
     AND COLUMN_NAME = 'source_type') = 0,
  'ALTER TABLE nursing_tasks ADD COLUMN source_type VARCHAR(64) NOT NULL DEFAULT '''' AFTER demo',
  'DO 0'
);
PREPARE caseassistant_stmt FROM @ddl;
EXECUTE caseassistant_stmt;
DEALLOCATE PREPARE caseassistant_stmt;

SET @ddl = IF(
  (SELECT COUNT(*) FROM information_schema.COLUMNS
   WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'nursing_tasks'
     AND COLUMN_NAME = 'source_id') = 0,
  'ALTER TABLE nursing_tasks ADD COLUMN source_id VARCHAR(64) NOT NULL DEFAULT '''' AFTER source_type',
  'DO 0'
);
PREPARE caseassistant_stmt FROM @ddl;
EXECUTE caseassistant_stmt;
DEALLOCATE PREPARE caseassistant_stmt;

SET @ddl = IF(
  (SELECT COUNT(*) FROM information_schema.COLUMNS
   WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'nursing_tasks'
     AND COLUMN_NAME = 'source_version') = 0,
  'ALTER TABLE nursing_tasks ADD COLUMN source_version BIGINT NOT NULL DEFAULT 0 AFTER source_id',
  'DO 0'
);
PREPARE caseassistant_stmt FROM @ddl;
EXECUTE caseassistant_stmt;
DEALLOCATE PREPARE caseassistant_stmt;
