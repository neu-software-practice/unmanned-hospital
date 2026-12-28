SET @ddl = IF(
  (SELECT COUNT(*) FROM information_schema.STATISTICS
   WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'archive_search_index'
     AND INDEX_NAME = 'idx_archive_search_ward') > 0,
  'ALTER TABLE archive_search_index DROP INDEX idx_archive_search_ward',
  'DO 0'
);
PREPARE medicalrecordassistant_stmt FROM @ddl;
EXECUTE medicalrecordassistant_stmt;
DEALLOCATE PREPARE medicalrecordassistant_stmt;

SET @ddl = IF(
  (SELECT COUNT(*) FROM information_schema.STATISTICS
   WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'archive_search_index'
     AND INDEX_NAME = 'ft_archive_identity') > 0,
  'ALTER TABLE archive_search_index DROP INDEX ft_archive_identity',
  'DO 0'
);
PREPARE medicalrecordassistant_stmt FROM @ddl;
EXECUTE medicalrecordassistant_stmt;
DEALLOCATE PREPARE medicalrecordassistant_stmt;

SET @ddl = IF(
  (SELECT COUNT(*) FROM information_schema.COLUMNS
   WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'archive_search_index'
     AND COLUMN_NAME = 'ward_name') > 0,
  'ALTER TABLE archive_search_index DROP COLUMN ward_name',
  'DO 0'
);
PREPARE medicalrecordassistant_stmt FROM @ddl;
EXECUTE medicalrecordassistant_stmt;
DEALLOCATE PREPARE medicalrecordassistant_stmt;

SET @ddl = IF(
  (SELECT COUNT(*) FROM information_schema.COLUMNS
   WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'archive_search_index'
     AND COLUMN_NAME = 'ward_id') > 0,
  'ALTER TABLE archive_search_index DROP COLUMN ward_id',
  'DO 0'
);
PREPARE medicalrecordassistant_stmt FROM @ddl;
EXECUTE medicalrecordassistant_stmt;
DEALLOCATE PREPARE medicalrecordassistant_stmt;

SET @ddl = IF(
  (SELECT COUNT(*) FROM information_schema.COLUMNS
   WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'archive_search_index'
     AND COLUMN_NAME = 'patient_name') > 0,
  'ALTER TABLE archive_search_index DROP COLUMN patient_name',
  'DO 0'
);
PREPARE medicalrecordassistant_stmt FROM @ddl;
EXECUTE medicalrecordassistant_stmt;
DEALLOCATE PREPARE medicalrecordassistant_stmt;
