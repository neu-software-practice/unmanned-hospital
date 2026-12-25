DELETE FROM inpatient_records WHERE resource_type IN ('DEATH_RECORD','CORRECTION');
UPDATE inpatient_encounters SET status='DISCHARGED'
WHERE status IN ('DECEASED','TRANSFERRED','LEFT_AGAINST_ADVICE');

SET @drop_new_record_type_check = (
    SELECT IF(
        COUNT(*) > 0,
        'ALTER TABLE inpatient_records DROP CHECK chk_inpatient_record_type',
        'SELECT 1'
    )
    FROM information_schema.TABLE_CONSTRAINTS
    WHERE CONSTRAINT_SCHEMA=DATABASE()
      AND TABLE_NAME='inpatient_records'
      AND CONSTRAINT_NAME='chk_inpatient_record_type'
      AND CONSTRAINT_TYPE='CHECK'
);
PREPARE drop_new_record_type_check FROM @drop_new_record_type_check;
EXECUTE drop_new_record_type_check;
DEALLOCATE PREPARE drop_new_record_type_check;

SET @restore_old_record_type_check = (
    SELECT IF(
        COUNT(*) = 0,
        'ALTER TABLE inpatient_records ADD CONSTRAINT inpatient_records_chk_1 CHECK (resource_type IN (''ORDER'',''ORDER_GROUP'',''ORDER_SET'',''MEDICATION_ORDER'',''MEDICATION_ADMINISTRATION'',''MEDICATION_DISPENSE'',''SURGERY_SAFETY_CHECK'',''BLOOD_PRODUCT_CHECK'',''CLINICAL_REQUEST'',''SPECIMEN'',''CRITICAL_VALUE'',''SAFETY_EVENT'',''ISOLATION'',''OCCUPATIONAL_EXPOSURE'',''ADVERSE_EVENT'',''CONSUMABLE_USAGE'',''IMPLANT_USAGE'',''PRICE_ITEM'',''CHARGE'',''SETTLEMENT'',''PAYMENT'',''REFUND'',''DISCHARGE_APPLICATION'',''PATIENT_SERVICE'',''PATIENT_CONFIRMATION'',''FOLLOW_UP'',''COMPLAINT'',''RESCUE'',''TRANSFER''))',
        'SELECT 1'
    )
    FROM information_schema.TABLE_CONSTRAINTS
    WHERE CONSTRAINT_SCHEMA=DATABASE()
      AND TABLE_NAME='inpatient_records'
      AND CONSTRAINT_NAME='inpatient_records_chk_1'
      AND CONSTRAINT_TYPE='CHECK'
);
PREPARE restore_old_record_type_check FROM @restore_old_record_type_check;
EXECUTE restore_old_record_type_check;
DEALLOCATE PREPARE restore_old_record_type_check;

SET @drop_terminal_encounter_status_check = (
    SELECT IF(
        COUNT(*) > 0,
        'ALTER TABLE inpatient_encounters DROP CHECK chk_inpatient_encounter_status',
        'SELECT 1'
    )
    FROM information_schema.TABLE_CONSTRAINTS
    WHERE CONSTRAINT_SCHEMA=DATABASE()
      AND TABLE_NAME='inpatient_encounters'
      AND CONSTRAINT_NAME='chk_inpatient_encounter_status'
      AND CONSTRAINT_TYPE='CHECK'
);
PREPARE drop_terminal_encounter_status_check FROM @drop_terminal_encounter_status_check;
EXECUTE drop_terminal_encounter_status_check;
DEALLOCATE PREPARE drop_terminal_encounter_status_check;

SET @restore_old_encounter_status_check = (
    SELECT IF(
        COUNT(*) = 0,
        'ALTER TABLE inpatient_encounters ADD CONSTRAINT inpatient_encounters_chk_1 CHECK (status IN (''PRE_ADMISSION'',''ADMITTED'',''IN_HOSPITAL'',''DISCHARGE_PENDING'',''DISCHARGED'',''ARCHIVED''))',
        'SELECT 1'
    )
    FROM information_schema.TABLE_CONSTRAINTS
    WHERE CONSTRAINT_SCHEMA=DATABASE()
      AND TABLE_NAME='inpatient_encounters'
      AND CONSTRAINT_NAME='inpatient_encounters_chk_1'
      AND CONSTRAINT_TYPE='CHECK'
);
PREPARE restore_old_encounter_status_check FROM @restore_old_encounter_status_check;
EXECUTE restore_old_encounter_status_check;
DEALLOCATE PREPARE restore_old_encounter_status_check;
