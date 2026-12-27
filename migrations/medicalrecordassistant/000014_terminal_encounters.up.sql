SET @drop_old_encounter_status_check = (
    SELECT IF(
        COUNT(*) > 0,
        'ALTER TABLE inpatient_encounters DROP CHECK inpatient_encounters_chk_1',
        'SELECT 1'
    )
    FROM information_schema.TABLE_CONSTRAINTS
    WHERE CONSTRAINT_SCHEMA=DATABASE()
      AND TABLE_NAME='inpatient_encounters'
      AND CONSTRAINT_NAME='inpatient_encounters_chk_1'
      AND CONSTRAINT_TYPE='CHECK'
);
PREPARE drop_old_encounter_status_check FROM @drop_old_encounter_status_check;
EXECUTE drop_old_encounter_status_check;
DEALLOCATE PREPARE drop_old_encounter_status_check;

SET @add_terminal_encounter_status_check = (
    SELECT IF(
        (SELECT COUNT(*) FROM information_schema.TABLE_CONSTRAINTS
         WHERE CONSTRAINT_SCHEMA=DATABASE()
           AND TABLE_NAME='inpatient_encounters'
           AND CONSTRAINT_NAME='chk_inpatient_encounter_status'
           AND CONSTRAINT_TYPE='CHECK') = 0
        AND
        (SELECT COUNT(*) FROM information_schema.TABLE_CONSTRAINTS
         WHERE CONSTRAINT_SCHEMA=DATABASE()
           AND TABLE_NAME='inpatient_encounters'
           AND CONSTRAINT_NAME='chk_correction_encounter_status'
           AND CONSTRAINT_TYPE='CHECK') = 0,
        'ALTER TABLE inpatient_encounters ADD CONSTRAINT chk_inpatient_encounter_status CHECK (status IN (''PRE_ADMISSION'',''ADMITTED'',''IN_HOSPITAL'',''DISCHARGE_PENDING'',''DISCHARGED'',''ARCHIVED'',''DECEASED'',''TRANSFERRED'',''LEFT_AGAINST_ADVICE''))',
        'SELECT 1'
    )
    FROM DUAL
);
PREPARE add_terminal_encounter_status_check FROM @add_terminal_encounter_status_check;
EXECUTE add_terminal_encounter_status_check;
DEALLOCATE PREPARE add_terminal_encounter_status_check;

SET @drop_old_record_type_check = (
    SELECT IF(
        COUNT(*) > 0,
        'ALTER TABLE inpatient_records DROP CHECK inpatient_records_chk_1',
        'SELECT 1'
    )
    FROM information_schema.TABLE_CONSTRAINTS
    WHERE CONSTRAINT_SCHEMA=DATABASE()
      AND TABLE_NAME='inpatient_records'
      AND CONSTRAINT_NAME='inpatient_records_chk_1'
      AND CONSTRAINT_TYPE='CHECK'
);
PREPARE drop_old_record_type_check FROM @drop_old_record_type_check;
EXECUTE drop_old_record_type_check;
DEALLOCATE PREPARE drop_old_record_type_check;

SET @add_terminal_record_type_check = (
    SELECT IF(
        COUNT(*) = 0,
        'ALTER TABLE inpatient_records ADD CONSTRAINT chk_inpatient_record_type CHECK (resource_type IN (''ORDER'',''ORDER_GROUP'',''ORDER_SET'',''MEDICATION_ORDER'',''MEDICATION_ADMINISTRATION'',''MEDICATION_DISPENSE'',''SURGERY_SAFETY_CHECK'',''BLOOD_PRODUCT_CHECK'',''CLINICAL_REQUEST'',''SPECIMEN'',''CRITICAL_VALUE'',''SAFETY_EVENT'',''ISOLATION'',''OCCUPATIONAL_EXPOSURE'',''ADVERSE_EVENT'',''CONSUMABLE_USAGE'',''IMPLANT_USAGE'',''PRICE_ITEM'',''CHARGE'',''SETTLEMENT'',''PAYMENT'',''REFUND'',''DISCHARGE_APPLICATION'',''PATIENT_SERVICE'',''PATIENT_CONFIRMATION'',''FOLLOW_UP'',''COMPLAINT'',''RESCUE'',''TRANSFER'',''DEATH_RECORD'',''CORRECTION''))',
        'SELECT 1'
    )
    FROM information_schema.TABLE_CONSTRAINTS
    WHERE CONSTRAINT_SCHEMA=DATABASE()
      AND TABLE_NAME='inpatient_records'
      AND CONSTRAINT_NAME='chk_inpatient_record_type'
      AND CONSTRAINT_TYPE='CHECK'
);
PREPARE add_terminal_record_type_check FROM @add_terminal_record_type_check;
EXECUTE add_terminal_record_type_check;
DEALLOCATE PREPARE add_terminal_record_type_check;
