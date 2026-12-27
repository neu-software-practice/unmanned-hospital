DROP TABLE IF EXISTS inpatient_scale_rules;
DROP TABLE IF EXISTS inpatient_observation_batches;

SET @drop_mdt_record_type_check = (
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
PREPARE drop_mdt_record_type_check FROM @drop_mdt_record_type_check;
EXECUTE drop_mdt_record_type_check;
DEALLOCATE PREPARE drop_mdt_record_type_check;

DELETE FROM inpatient_records WHERE resource_type='MDT';

SET @restore_record_type_check = (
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
PREPARE restore_record_type_check FROM @restore_record_type_check;
EXECUTE restore_record_type_check;
DEALLOCATE PREPARE restore_record_type_check;
