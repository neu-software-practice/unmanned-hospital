SET @ddl = IF(
  (SELECT COUNT(*) FROM information_schema.STATISTICS
   WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='wards'
     AND INDEX_NAME='idx_wards_master_scope')>0,
  'ALTER TABLE wards DROP INDEX idx_wards_master_scope',
  'DO 0'
);
PREPARE medicalrecordassistant_stmt FROM @ddl;
EXECUTE medicalrecordassistant_stmt;
DEALLOCATE PREPARE medicalrecordassistant_stmt;

SET @ddl = IF(
  (SELECT COUNT(*) FROM information_schema.COLUMNS
   WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='wards' AND COLUMN_NAME='department_id')>0,
  'ALTER TABLE wards DROP COLUMN department_id',
  'DO 0'
);
PREPARE medicalrecordassistant_stmt FROM @ddl;
EXECUTE medicalrecordassistant_stmt;
DEALLOCATE PREPARE medicalrecordassistant_stmt;

SET @ddl = IF(
  (SELECT COUNT(*) FROM information_schema.COLUMNS
   WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='wards' AND COLUMN_NAME='campus_id')>0,
  'ALTER TABLE wards DROP COLUMN campus_id',
  'DO 0'
);
PREPARE medicalrecordassistant_stmt FROM @ddl;
EXECUTE medicalrecordassistant_stmt;
DEALLOCATE PREPARE medicalrecordassistant_stmt;

DROP TABLE IF EXISTS hospital_departments;
DROP TABLE IF EXISTS hospital_campuses;
