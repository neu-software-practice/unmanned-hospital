SET SESSION group_concat_max_len = 1048576;
USE hospital_medicalrecordassistant;
DROP PROCEDURE IF EXISTS migrate_legacy_medicalrecordassistant_database;

DELIMITER //
CREATE PROCEDURE migrate_legacy_medicalrecordassistant_database()
BEGIN
  DECLARE source_tables INT DEFAULT 0;
  DECLARE target_tables INT DEFAULT 0;
  DECLARE rename_list LONGTEXT;

  SELECT COUNT(*) INTO source_tables
  FROM information_schema.tables
  WHERE table_schema = 'hospital_caseassistant' AND table_type = 'BASE TABLE';

  IF source_tables > 0 THEN
    SELECT COUNT(*) INTO target_tables
    FROM information_schema.tables
    WHERE table_schema = 'hospital_medicalrecordassistant' AND table_type = 'BASE TABLE';

    IF target_tables > 0 THEN
      SIGNAL SQLSTATE '45000'
        SET MESSAGE_TEXT = 'refusing to merge hospital_caseassistant into non-empty hospital_medicalrecordassistant';
    END IF;

    SELECT GROUP_CONCAT(
      CONCAT('`hospital_caseassistant`.`', REPLACE(table_name, '`', '``'), '` TO `hospital_medicalrecordassistant`.`', REPLACE(table_name, '`', '``'), '`')
      ORDER BY table_name SEPARATOR ', '
    ) INTO rename_list
    FROM information_schema.tables
    WHERE table_schema = 'hospital_caseassistant' AND table_type = 'BASE TABLE';

    IF rename_list IS NULL THEN
      SIGNAL SQLSTATE '45000'
        SET MESSAGE_TEXT = 'legacy hospital_caseassistant database contains no tables to migrate';
    END IF;

    SET @migration_sql = CONCAT('RENAME TABLE ', rename_list);
    PREPARE migration_statement FROM @migration_sql;
    EXECUTE migration_statement;
    DEALLOCATE PREPARE migration_statement;
  END IF;
END//
DELIMITER ;

CALL migrate_legacy_medicalrecordassistant_database();
DROP PROCEDURE migrate_legacy_medicalrecordassistant_database;
