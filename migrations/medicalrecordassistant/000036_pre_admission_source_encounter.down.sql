SET @drop_source_encounter_index = (
    SELECT IF(
        COUNT(*) > 0,
        'ALTER TABLE pre_admissions DROP INDEX uk_pre_admission_source_encounter',
        'SELECT 1'
    )
    FROM information_schema.STATISTICS
    WHERE TABLE_SCHEMA = DATABASE()
      AND TABLE_NAME = 'pre_admissions'
      AND INDEX_NAME = 'uk_pre_admission_source_encounter'
);
PREPARE drop_source_encounter_index FROM @drop_source_encounter_index;
EXECUTE drop_source_encounter_index;
DEALLOCATE PREPARE drop_source_encounter_index;

SET @drop_source_encounter = (
    SELECT IF(
        COUNT(*) > 0,
        'ALTER TABLE pre_admissions DROP COLUMN source_encounter_id',
        'SELECT 1'
    )
    FROM information_schema.COLUMNS
    WHERE TABLE_SCHEMA = DATABASE()
      AND TABLE_NAME = 'pre_admissions'
      AND COLUMN_NAME = 'source_encounter_id'
);
PREPARE drop_source_encounter FROM @drop_source_encounter;
EXECUTE drop_source_encounter;
DEALLOCATE PREPARE drop_source_encounter;
