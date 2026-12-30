SET @add_active_source_slot = (
    SELECT IF(
        COUNT(*) = 0,
        'ALTER TABLE inpatient_encounters ADD COLUMN active_source_encounter_slot VARCHAR(64) GENERATED ALWAYS AS (CASE WHEN source_encounter_id IS NOT NULL AND source_encounter_id <> '''' AND (pre_status IS NULL OR pre_status NOT IN (''CANCELLED'',''EXPIRED'')) THEN source_encounter_id ELSE NULL END) STORED',
        'SELECT 1'
    )
    FROM information_schema.COLUMNS
    WHERE TABLE_SCHEMA = DATABASE()
      AND TABLE_NAME = 'inpatient_encounters'
      AND COLUMN_NAME = 'active_source_encounter_slot'
);
PREPARE add_active_source_slot FROM @add_active_source_slot;
EXECUTE add_active_source_slot;
DEALLOCATE PREPARE add_active_source_slot;

SET @add_active_source_index = (
    SELECT IF(
        COUNT(*) = 0,
        'ALTER TABLE inpatient_encounters ADD UNIQUE INDEX uk_inpatient_active_source_encounter (active_source_encounter_slot)',
        'SELECT 1'
    )
    FROM information_schema.STATISTICS
    WHERE TABLE_SCHEMA = DATABASE()
      AND TABLE_NAME = 'inpatient_encounters'
      AND INDEX_NAME = 'uk_inpatient_active_source_encounter'
);
PREPARE add_active_source_index FROM @add_active_source_index;
EXECUTE add_active_source_index;
DEALLOCATE PREPARE add_active_source_index;
