SET @ddl = IF(
  (SELECT COUNT(*) FROM information_schema.COLUMNS
   WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'nursing_tasks'
     AND COLUMN_NAME = 'source_version') > 0,
  'ALTER TABLE nursing_tasks DROP COLUMN source_version',
  'DO 0'
);
PREPARE medicalrecordassistant_stmt FROM @ddl;
EXECUTE medicalrecordassistant_stmt;
DEALLOCATE PREPARE medicalrecordassistant_stmt;

SET @ddl = IF(
  (SELECT COUNT(*) FROM information_schema.COLUMNS
   WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'nursing_tasks'
     AND COLUMN_NAME = 'source_id') > 0,
  'ALTER TABLE nursing_tasks DROP COLUMN source_id',
  'DO 0'
);
PREPARE medicalrecordassistant_stmt FROM @ddl;
EXECUTE medicalrecordassistant_stmt;
DEALLOCATE PREPARE medicalrecordassistant_stmt;

SET @ddl = IF(
  (SELECT COUNT(*) FROM information_schema.COLUMNS
   WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'nursing_tasks'
     AND COLUMN_NAME = 'source_type') > 0,
  'ALTER TABLE nursing_tasks DROP COLUMN source_type',
  'DO 0'
);
PREPARE medicalrecordassistant_stmt FROM @ddl;
EXECUTE medicalrecordassistant_stmt;
DEALLOCATE PREPARE medicalrecordassistant_stmt;
