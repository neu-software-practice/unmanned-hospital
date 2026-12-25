SET @ddl = IF(
  (SELECT COUNT(*) FROM information_schema.COLUMNS
   WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'beds'
     AND COLUMN_NAME = 'bed_class') = 0,
  'ALTER TABLE beds ADD COLUMN bed_class VARCHAR(64) NOT NULL DEFAULT ''STANDARD'' AFTER isolation_kind',
  'DO 0'
);
PREPARE caseassistant_stmt FROM @ddl;
EXECUTE caseassistant_stmt;
DEALLOCATE PREPARE caseassistant_stmt;
