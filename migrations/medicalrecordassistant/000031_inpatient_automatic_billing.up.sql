DROP PROCEDURE IF EXISTS migrate_medicalrecordassistant_000031;
DELIMITER $$
CREATE PROCEDURE migrate_medicalrecordassistant_000031()
BEGIN
  IF (SELECT COUNT(*) FROM information_schema.COLUMNS
      WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'inpatient_price_rules'
        AND COLUMN_NAME = 'admission_day_charge') = 0 THEN
    ALTER TABLE inpatient_price_rules
      ADD COLUMN admission_day_charge TINYINT NOT NULL DEFAULT 1 AFTER included_item_codes_json,
      ADD COLUMN discharge_day_charge TINYINT NOT NULL DEFAULT 1 AFTER admission_day_charge,
      ADD COLUMN transfer_day_charge TINYINT NOT NULL DEFAULT 1 AFTER discharge_day_charge,
      ADD COLUMN partial_day_mode VARCHAR(24) NOT NULL DEFAULT 'FULL_DAY' AFTER transfer_day_charge,
      ADD COLUMN auto_bill TINYINT NOT NULL DEFAULT 1 AFTER partial_day_mode;
  END IF;
END$$
DELIMITER ;
CALL migrate_medicalrecordassistant_000031();
DROP PROCEDURE migrate_medicalrecordassistant_000031;

SET @ddl = IF(
  (SELECT COUNT(*) FROM information_schema.TABLE_CONSTRAINTS
   WHERE CONSTRAINT_SCHEMA = DATABASE() AND TABLE_NAME = 'inpatient_price_rules'
     AND CONSTRAINT_NAME = 'chk_inpatient_partial_day_mode'
     AND CONSTRAINT_TYPE = 'CHECK') > 0,
  'ALTER TABLE inpatient_price_rules DROP CHECK chk_inpatient_partial_day_mode',
  'DO 0'
);
PREPARE billing_stmt FROM @ddl;
EXECUTE billing_stmt;
DEALLOCATE PREPARE billing_stmt;

ALTER TABLE inpatient_price_rules ADD CONSTRAINT chk_inpatient_partial_day_mode
  CHECK (partial_day_mode IN ('FULL_DAY','NO_CHARGE'));
