UPDATE inpatient_encounters SET status='IN_HOSPITAL'
WHERE status='DISCHARGE_PENDING';

SET @drop_discharge_pending_check = (
    SELECT IF(
        COUNT(*) > 0,
        'ALTER TABLE inpatient_encounters DROP CHECK chk_correction_encounter_status',
        'SELECT 1'
    )
    FROM information_schema.TABLE_CONSTRAINTS
    WHERE CONSTRAINT_SCHEMA=DATABASE()
      AND TABLE_NAME='inpatient_encounters'
      AND CONSTRAINT_NAME='chk_correction_encounter_status'
      AND CONSTRAINT_TYPE='CHECK'
);
PREPARE drop_discharge_pending_check FROM @drop_discharge_pending_check;
EXECUTE drop_discharge_pending_check;
DEALLOCATE PREPARE drop_discharge_pending_check;

SET @add_active_encounter_status_check = (
    SELECT IF(
        COUNT(*) = 0,
        'ALTER TABLE inpatient_encounters ADD CONSTRAINT chk_correction_encounter_status CHECK (status IN (''PRE_ADMISSION'',''ADMITTED'',''IN_HOSPITAL'',''DISCHARGED'',''ARCHIVED'',''DECEASED'',''TRANSFERRED'',''LEFT_AGAINST_ADVICE'',''CANCELLED_ADMISSION''))',
        'SELECT 1'
    )
    FROM information_schema.TABLE_CONSTRAINTS
    WHERE CONSTRAINT_SCHEMA=DATABASE()
      AND TABLE_NAME='inpatient_encounters'
      AND CONSTRAINT_NAME='chk_correction_encounter_status'
      AND CONSTRAINT_TYPE='CHECK'
);
PREPARE add_active_encounter_status_check FROM @add_active_encounter_status_check;
EXECUTE add_active_encounter_status_check;
DEALLOCATE PREPARE add_active_encounter_status_check;
