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
 'PRICE_ITEM','CHARGE','SETTLEMENT','PAYMENT','REFUND','DISCHARGE_APPLICATION',
 'PATIENT_SERVICE','PATIENT_CONFIRMATION','FOLLOW_UP','COMPLAINT','RESCUE',
 'TRANSFER','DEATH_RECORD','CORRECTION','MDT','MEDICATION_RECONCILIATION',
 'PHARMACIST_REVIEW','MEDICATION_RETURN','INFORMED_CONSENT'
 )
);

INSERT IGNORE INTO inpatient_records
 (record_id,resource_type,business_no,encounter_no,patient_id,ward_id,status,row_version,
  priority,source_type,source_id,effective_at_ms,amount_cents,data_json,request_id,
  dedupe_key,created_by,created_at_ms,updated_at_ms)
SELECT
 a.resource_id,r.resource_type,r.business_no,r.encounter_no,r.patient_id,
 r.ward_id,r.status,r.row_version,r.priority,r.source_type,r.source_id,
 r.effective_at_ms,r.amount_cents,r.data_json,r.request_id,r.dedupe_key,
 r.created_by,r.created_at_ms,r.updated_at_ms
FROM audit_events a
JOIN JSON_TABLE(
    a.details_json,
    '$' COLUMNS (
        resource_type VARCHAR(40) PATH '$.resource_type',
        business_no VARCHAR(64) PATH '$.business_no',
        encounter_no VARCHAR(64) PATH '$.encounter_no',
        patient_id VARCHAR(64) PATH '$.patient_id',
        ward_id VARCHAR(64) PATH '$.ward_id',
        status VARCHAR(40) PATH '$.status',
        row_version BIGINT PATH '$.row_version',
        priority VARCHAR(16) PATH '$.priority',
        source_type VARCHAR(40) PATH '$.source_type',
        source_id VARCHAR(64) PATH '$.source_id',
        effective_at_ms BIGINT PATH '$.effective_at_ms',
        amount_cents BIGINT PATH '$.amount_cents',
        data_json TEXT PATH '$.data_json',
        request_id VARCHAR(128) PATH '$.request_id',
        dedupe_key VARCHAR(192) PATH '$.dedupe_key',
        created_by VARCHAR(64) PATH '$.created_by',
        created_at_ms BIGINT PATH '$.created_at_ms',
        updated_at_ms BIGINT PATH '$.updated_at_ms'
    )
) r
WHERE a.action='LEGACY_INPATIENT_FINANCE_IMPORT';

DELETE FROM audit_events WHERE action='LEGACY_INPATIENT_FINANCE_IMPORT';
