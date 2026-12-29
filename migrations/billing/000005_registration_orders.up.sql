-- Outpatient registration fees use the billing master ledger and wallet.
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
     AND CONSTRAINT_NAME = 'chk_pay_orders_registration_shape' AND CONSTRAINT_TYPE = 'CHECK') = 0,
  'ALTER TABLE pay_orders ADD CONSTRAINT chk_pay_orders_registration_shape CHECK (
     order_type <> ''REGISTRATION'' OR
     (prescription_id IS NULL AND (exam_id IS NULL OR exam_id = '''') AND exam_name = ''''
      AND LEFT(session_id,5) = ''APPT_''))',
  'DO 0'
);
PREPARE billing_stmt FROM @ddl;
EXECUTE billing_stmt;
DEALLOCATE PREPARE billing_stmt;
