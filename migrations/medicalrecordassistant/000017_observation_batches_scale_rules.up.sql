CREATE TABLE IF NOT EXISTS inpatient_observation_batches (
    batch_id VARCHAR(64) PRIMARY KEY,
    encounter_no VARCHAR(64) NOT NULL,
    patient_id VARCHAR(64) NOT NULL,
    ward_id VARCHAR(64) NOT NULL,
    item_count INT NOT NULL,
    payload_hash CHAR(64) NOT NULL,
    observation_ids_json JSON NOT NULL,
    request_id VARCHAR(128) NOT NULL,
    created_by VARCHAR(64) NOT NULL,
    created_at_ms BIGINT NOT NULL,
    UNIQUE KEY uk_observation_batch_request (request_id),
    INDEX idx_observation_batch_encounter (encounter_no, created_at_ms DESC),
    CHECK (item_count > 0),
    CHECK (created_at_ms > 0)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS inpatient_scale_rules (
    rule_id VARCHAR(64) PRIMARY KEY,
    scale_type VARCHAR(64) NOT NULL,
    version VARCHAR(64) NOT NULL,
    status VARCHAR(24) NOT NULL,
    config_json JSON NOT NULL,
    config_hash CHAR(64) NOT NULL,
    created_by VARCHAR(64) NOT NULL,
    created_at_ms BIGINT NOT NULL,
    retired_by VARCHAR(64) NOT NULL DEFAULT '',
    retired_at_ms BIGINT NOT NULL DEFAULT 0,
    request_id VARCHAR(128) NOT NULL,
    UNIQUE KEY uk_scale_rule_version (scale_type, version),
    UNIQUE KEY uk_scale_rule_request (request_id),
    INDEX idx_scale_rule_active (scale_type, status, created_at_ms DESC),
    CHECK (status IN ('PUBLISHED','RETIRED')),
    CHECK (created_at_ms > 0)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

SET @drop_old_record_type_check = (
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
PREPARE drop_old_record_type_check FROM @drop_old_record_type_check;
EXECUTE drop_old_record_type_check;
DEALLOCATE PREPARE drop_old_record_type_check;

SET @add_mdt_record_type_check = (
    SELECT IF(
        COUNT(*) = 0,
        'ALTER TABLE inpatient_records ADD CONSTRAINT chk_inpatient_record_type CHECK (resource_type IN (''ORDER'',''ORDER_GROUP'',''ORDER_SET'',''MEDICATION_ORDER'',''MEDICATION_ADMINISTRATION'',''MEDICATION_DISPENSE'',''SURGERY_SAFETY_CHECK'',''BLOOD_PRODUCT_CHECK'',''CLINICAL_REQUEST'',''SPECIMEN'',''CRITICAL_VALUE'',''SAFETY_EVENT'',''ISOLATION'',''OCCUPATIONAL_EXPOSURE'',''ADVERSE_EVENT'',''CONSUMABLE_USAGE'',''IMPLANT_USAGE'',''PRICE_ITEM'',''CHARGE'',''SETTLEMENT'',''PAYMENT'',''REFUND'',''DISCHARGE_APPLICATION'',''PATIENT_SERVICE'',''PATIENT_CONFIRMATION'',''FOLLOW_UP'',''COMPLAINT'',''RESCUE'',''TRANSFER'',''DEATH_RECORD'',''CORRECTION'',''MDT''))',
        'SELECT 1'
    )
    FROM information_schema.TABLE_CONSTRAINTS
    WHERE CONSTRAINT_SCHEMA=DATABASE()
      AND TABLE_NAME='inpatient_records'
      AND CONSTRAINT_NAME='chk_inpatient_record_type'
      AND CONSTRAINT_TYPE='CHECK'
);
PREPARE add_mdt_record_type_check FROM @add_mdt_record_type_check;
EXECUTE add_mdt_record_type_check;
DEALLOCATE PREPARE add_mdt_record_type_check;
