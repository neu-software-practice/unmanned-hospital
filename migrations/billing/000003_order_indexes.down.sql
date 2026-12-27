SET @ddl = IF(
  (SELECT COUNT(*) FROM information_schema.STATISTICS
   WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'pay_orders'
     AND INDEX_NAME = 'idx_pay_orders_session_type') > 0,
  'ALTER TABLE pay_orders DROP INDEX idx_pay_orders_session_type',
  'DO 0'
);
PREPARE billing_stmt FROM @ddl;
EXECUTE billing_stmt;
DEALLOCATE PREPARE billing_stmt;

SET @ddl = IF(
  (SELECT COUNT(*) FROM information_schema.STATISTICS
   WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'pay_orders'
     AND INDEX_NAME = 'idx_pay_orders_patient_created') > 0,
  'ALTER TABLE pay_orders DROP INDEX idx_pay_orders_patient_created',
  'DO 0'
);
PREPARE billing_stmt FROM @ddl;
EXECUTE billing_stmt;
DEALLOCATE PREPARE billing_stmt;
