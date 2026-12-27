SET @ddl = IF(
  (SELECT COUNT(*) FROM information_schema.COLUMNS
   WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'beds'
     AND COLUMN_NAME = 'bed_class') = 0,
  'ALTER TABLE beds ADD COLUMN bed_class VARCHAR(64) NOT NULL DEFAULT ''STANDARD'' AFTER isolation_kind',
  'DO 0'
);
PREPARE medicalrecordassistant_stmt FROM @ddl;
EXECUTE medicalrecordassistant_stmt;
DEALLOCATE PREPARE medicalrecordassistant_stmt;
