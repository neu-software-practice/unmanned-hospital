-- Do not delete registration orders on downgrade. The order-type constraint
-- intentionally prevents rollback while registration billing history exists.
SET @ddl = IF(
  (SELECT COUNT(*) FROM information_schema.TABLE_CONSTRAINTS
   WHERE CONSTRAINT_SCHEMA = DATABASE() AND TABLE_NAME = 'pay_orders'
     AND CONSTRAINT_NAME = 'chk_pay_orders_registration_shape' AND CONSTRAINT_TYPE = 'CHECK') > 0,
  'ALTER TABLE pay_orders DROP CHECK chk_pay_orders_registration_shape',
  'DO 0'
);
PREPARE billing_stmt FROM @ddl;
EXECUTE billing_stmt;
DEALLOCATE PREPARE billing_stmt;

ALTER TABLE pay_orders DROP CHECK chk_pay_orders_order_type;
ALTER TABLE pay_orders ADD CONSTRAINT chk_pay_orders_order_type
  CHECK (order_type IN ('MEDICATION','EXAMINATION','INPATIENT'));
