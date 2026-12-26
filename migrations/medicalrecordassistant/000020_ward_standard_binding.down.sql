SET @ddl = IF(
  (SELECT COUNT(*) FROM information_schema.STATISTICS
   WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='inpatient_encounters'
     AND INDEX_NAME='idx_encounters_standard')>0,
  'ALTER TABLE inpatient_encounters DROP INDEX idx_encounters_standard',
  'DO 0'
);
PREPARE medicalrecordassistant_stmt FROM @ddl;
EXECUTE medicalrecordassistant_stmt;
DEALLOCATE PREPARE medicalrecordassistant_stmt;

SET @ddl = IF(
  (SELECT COUNT(*) FROM information_schema.COLUMNS
   WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='inpatient_encounters'
     AND COLUMN_NAME='standard_id')>0,
  'ALTER TABLE inpatient_encounters DROP COLUMN standard_id',
  'DO 0'
);
PREPARE medicalrecordassistant_stmt FROM @ddl;
EXECUTE medicalrecordassistant_stmt;
DEALLOCATE PREPARE medicalrecordassistant_stmt;
