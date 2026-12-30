INSERT IGNORE INTO audit_events
 (audit_id,actor_id,action,resource_type,resource_id,request_id,details_json,created_at_ms)
SELECT
 CONCAT('AUD_LEGACY_FIN_',LEFT(SHA2(record_id,256),32)),
 created_by,
 'LEGACY_INPATIENT_FINANCE_IMPORT',
 CONCAT('inpatient_record:',LOWER(resource_type)),
 record_id,
 CONCAT('MIGRATION_LEGACY_FINANCE:',LEFT(SHA2(record_id,256),64)),
 JSON_OBJECT(
     'resource_type',resource_type,
     'business_no',business_no,
     'encounter_no',encounter_no,
     'patient_id',patient_id,
     'ward_id',ward_id,
     'status',status,
     'row_version',row_version,
     'priority',priority,
     'source_type',source_type,
     'source_id',source_id,
     'effective_at_ms',effective_at_ms,
     'amount_cents',amount_cents,
     'data_json',CAST(data_json AS CHAR),
     'request_id',request_id,
     'dedupe_key',dedupe_key,
     'created_by',created_by,
     'created_at_ms',created_at_ms,
     'updated_at_ms',updated_at_ms
 ),
 created_at_ms
FROM inpatient_records
WHERE resource_type IN ('PRICE_ITEM','CHARGE','SETTLEMENT','PAYMENT','REFUND');

DELETE FROM inpatient_records
WHERE resource_type IN ('PRICE_ITEM','CHARGE','SETTLEMENT','PAYMENT','REFUND');

SET @drop_generic_finance_check = (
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
PREPARE drop_generic_finance_check FROM @drop_generic_finance_check;
EXECUTE drop_generic_finance_check;
DEALLOCATE PREPARE drop_generic_finance_check;

ALTER TABLE inpatient_records ADD CONSTRAINT chk_inpatient_record_type CHECK (
 resource_type IN (
 'ORDER','ORDER_GROUP','ORDER_SET','MEDICATION_ORDER','MEDICATION_ADMINISTRATION',
 'MEDICATION_DISPENSE','SURGERY_SAFETY_CHECK','BLOOD_PRODUCT_CHECK',
 'CLINICAL_REQUEST','SPECIMEN','CRITICAL_VALUE','SAFETY_EVENT','ISOLATION',
 'OCCUPATIONAL_EXPOSURE','ADVERSE_EVENT','CONSUMABLE_USAGE','IMPLANT_USAGE',
 'DISCHARGE_APPLICATION','PATIENT_SERVICE','PATIENT_CONFIRMATION','FOLLOW_UP',
 'COMPLAINT','RESCUE','TRANSFER','DEATH_RECORD','CORRECTION','MDT',
 'MEDICATION_RECONCILIATION','PHARMACIST_REVIEW','MEDICATION_RETURN','INFORMED_CONSENT'
 )
);
