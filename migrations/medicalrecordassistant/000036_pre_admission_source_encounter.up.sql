SET @add_source_encounter = (
    SELECT IF(
        COUNT(*) = 0,
        'ALTER TABLE pre_admissions ADD COLUMN source_encounter_id VARCHAR(64) NULL AFTER source',
        'SELECT 1'
    )
    FROM information_schema.COLUMNS
    WHERE TABLE_SCHEMA = DATABASE()
      AND TABLE_NAME = 'pre_admissions'
      AND COLUMN_NAME = 'source_encounter_id'
);
PREPARE add_source_encounter FROM @add_source_encounter;
EXECUTE add_source_encounter;
DEALLOCATE PREPARE add_source_encounter;

SET @add_source_encounter_index = (
    SELECT IF(
        COUNT(*) = 0,
        'ALTER TABLE pre_admissions ADD UNIQUE INDEX uk_pre_admission_source_encounter (source_encounter_id)',
        'SELECT 1'
    )
    FROM information_schema.STATISTICS
    WHERE TABLE_SCHEMA = DATABASE()
      AND TABLE_NAME = 'pre_admissions'
      AND INDEX_NAME = 'uk_pre_admission_source_encounter'
);
PREPARE add_source_encounter_index FROM @add_source_encounter_index;
EXECUTE add_source_encounter_index;
DEALLOCATE PREPARE add_source_encounter_index;
