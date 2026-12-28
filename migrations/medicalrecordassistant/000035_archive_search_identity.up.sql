SET @ddl = IF(
  (SELECT COUNT(*) FROM information_schema.COLUMNS
   WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'archive_search_index'
     AND COLUMN_NAME = 'patient_name') = 0,
  'ALTER TABLE archive_search_index ADD COLUMN patient_name VARCHAR(128) NOT NULL DEFAULT '''' AFTER patient_id',
  'DO 0'
);
PREPARE medicalrecordassistant_stmt FROM @ddl;
EXECUTE medicalrecordassistant_stmt;
DEALLOCATE PREPARE medicalrecordassistant_stmt;

SET @ddl = IF(
  (SELECT COUNT(*) FROM information_schema.COLUMNS
   WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'archive_search_index'
     AND COLUMN_NAME = 'ward_id') = 0,
  'ALTER TABLE archive_search_index ADD COLUMN ward_id VARCHAR(64) NOT NULL DEFAULT '''' AFTER department',
  'DO 0'
);
PREPARE medicalrecordassistant_stmt FROM @ddl;
EXECUTE medicalrecordassistant_stmt;
DEALLOCATE PREPARE medicalrecordassistant_stmt;

SET @ddl = IF(
  (SELECT COUNT(*) FROM information_schema.COLUMNS
   WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'archive_search_index'
     AND COLUMN_NAME = 'ward_name') = 0,
  'ALTER TABLE archive_search_index ADD COLUMN ward_name VARCHAR(128) NOT NULL DEFAULT '''' AFTER ward_id',
  'DO 0'
);
PREPARE medicalrecordassistant_stmt FROM @ddl;
EXECUTE medicalrecordassistant_stmt;
DEALLOCATE PREPARE medicalrecordassistant_stmt;

SET @ddl = IF(
  (SELECT COUNT(*) FROM information_schema.STATISTICS
   WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'archive_search_index'
     AND INDEX_NAME = 'ft_archive_identity') = 0,
  'ALTER TABLE archive_search_index ADD FULLTEXT KEY ft_archive_identity (patient_name,department,ward_name) WITH PARSER ngram',
  'DO 0'
);
PREPARE medicalrecordassistant_stmt FROM @ddl;
EXECUTE medicalrecordassistant_stmt;
DEALLOCATE PREPARE medicalrecordassistant_stmt;

SET @ddl = IF(
  (SELECT COUNT(*) FROM information_schema.STATISTICS
   WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'archive_search_index'
     AND INDEX_NAME = 'idx_archive_search_ward') = 0,
  'ALTER TABLE archive_search_index ADD INDEX idx_archive_search_ward (ward_id,archived_at_ms DESC)',
  'DO 0'
);
PREPARE medicalrecordassistant_stmt FROM @ddl;
EXECUTE medicalrecordassistant_stmt;
DEALLOCATE PREPARE medicalrecordassistant_stmt;
