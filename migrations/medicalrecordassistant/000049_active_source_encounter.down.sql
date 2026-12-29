SET @drop_active_source_index = (
    SELECT IF(
        COUNT(*) > 0,
        'ALTER TABLE inpatient_encounters DROP INDEX uk_inpatient_active_source_encounter',
        'SELECT 1'
    )
    FROM information_schema.STATISTICS
    WHERE TABLE_SCHEMA = DATABASE()
      AND TABLE_NAME = 'inpatient_encounters'
      AND INDEX_NAME = 'uk_inpatient_active_source_encounter'
);
PREPARE drop_active_source_index FROM @drop_active_source_index;
EXECUTE drop_active_source_index;
DEALLOCATE PREPARE drop_active_source_index;

SET @drop_active_source_slot = (
    SELECT IF(
        COUNT(*) > 0,
        'ALTER TABLE inpatient_encounters DROP COLUMN active_source_encounter_slot',
        'SELECT 1'
    )
    FROM information_schema.COLUMNS
    WHERE TABLE_SCHEMA = DATABASE()
      AND TABLE_NAME = 'inpatient_encounters'
      AND COLUMN_NAME = 'active_source_encounter_slot'
);
PREPARE drop_active_source_slot FROM @drop_active_source_slot;
EXECUTE drop_active_source_slot;
DEALLOCATE PREPARE drop_active_source_slot;
