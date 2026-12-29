-- The billing service owns only the master ledger for inpatient payments.
-- Pricing, charge details, adjustments, approvals and settlement snapshots live in medicalrecordassistant.

SET @ddl = IF(
  (SELECT COUNT(*) FROM information_schema.COLUMNS
   WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'pay_orders'
     AND COLUMN_NAME = 'inpatient_ref') = 0,
  'ALTER TABLE pay_orders ADD COLUMN inpatient_ref VARCHAR(64) NULL AFTER exam_name',
  'DO 0'
);
PREPARE billing_stmt FROM @ddl;
EXECUTE billing_stmt;
DEALLOCATE PREPARE billing_stmt;

SET @ddl = IF(
  (SELECT COUNT(*) FROM information_schema.STATISTICS
   WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'pay_orders'
     AND INDEX_NAME = 'uniq_pay_orders_inpatient_ref' AND NON_UNIQUE = 0) = 0,
  'ALTER TABLE pay_orders ADD UNIQUE INDEX uniq_pay_orders_inpatient_ref (inpatient_ref)',
  'DO 0'
);
PREPARE billing_stmt FROM @ddl;
EXECUTE billing_stmt;
DEALLOCATE PREPARE billing_stmt;

SET @ddl = IF(
  (SELECT COUNT(*) FROM information_schema.TABLE_CONSTRAINTS
   WHERE CONSTRAINT_SCHEMA = DATABASE() AND TABLE_NAME = 'pay_orders'
     AND CONSTRAINT_NAME = 'chk_pay_orders_order_type' AND CONSTRAINT_TYPE = 'CHECK') > 0,
  'ALTER TABLE pay_orders DROP CHECK chk_pay_orders_order_type',
  'DO 0'
);
PREPARE billing_stmt FROM @ddl;
EXECUTE billing_stmt;
DEALLOCATE PREPARE billing_stmt;

ALTER TABLE pay_orders ADD CONSTRAINT chk_pay_orders_order_type
  CHECK (order_type IN ('MEDICATION','EXAMINATION','INPATIENT','REGISTRATION'));

SET @ddl = IF(
  (SELECT COUNT(*) FROM information_schema.TABLE_CONSTRAINTS
   WHERE CONSTRAINT_SCHEMA = DATABASE() AND TABLE_NAME = 'pay_orders'
     AND CONSTRAINT_NAME = 'chk_pay_orders_inpatient_shape' AND CONSTRAINT_TYPE = 'CHECK') > 0,
  'ALTER TABLE pay_orders DROP CHECK chk_pay_orders_inpatient_shape',
  'DO 0'
);
PREPARE billing_stmt FROM @ddl;
EXECUTE billing_stmt;
DEALLOCATE PREPARE billing_stmt;

ALTER TABLE pay_orders ADD CONSTRAINT chk_pay_orders_inpatient_shape CHECK (
  order_type <> 'INPATIENT'
  OR (prescription_id IS NULL AND exam_id IS NULL
      AND inpatient_ref IS NOT NULL AND inpatient_ref <> '')
);
