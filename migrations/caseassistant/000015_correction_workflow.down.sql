UPDATE inpatient_encounters SET status='DISCHARGED' WHERE status='CANCELLED_ADMISSION';
SET @drop_correction_encounter_status_check = (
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
PREPARE drop_correction_encounter_status_check FROM @drop_correction_encounter_status_check;
EXECUTE drop_correction_encounter_status_check;
DEALLOCATE PREPARE drop_correction_encounter_status_check;

SET @restore_terminal_encounter_status_check = (
    SELECT IF(
        COUNT(*) = 0,
        'ALTER TABLE inpatient_encounters ADD CONSTRAINT chk_inpatient_encounter_status CHECK (status IN (''PRE_ADMISSION'',''ADMITTED'',''IN_HOSPITAL'',''DISCHARGE_PENDING'',''DISCHARGED'',''ARCHIVED'',''DECEASED'',''TRANSFERRED'',''LEFT_AGAINST_ADVICE''))',
        'SELECT 1'
    )
    FROM information_schema.TABLE_CONSTRAINTS
    WHERE CONSTRAINT_SCHEMA=DATABASE()
      AND TABLE_NAME='inpatient_encounters'
      AND CONSTRAINT_NAME='chk_inpatient_encounter_status'
      AND CONSTRAINT_TYPE='CHECK'
);
PREPARE restore_terminal_encounter_status_check FROM @restore_terminal_encounter_status_check;
EXECUTE restore_terminal_encounter_status_check;
DEALLOCATE PREPARE restore_terminal_encounter_status_check;
