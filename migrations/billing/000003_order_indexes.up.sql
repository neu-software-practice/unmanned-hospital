-- Add composite indexes on pay_orders to keep master-ledger reads/idempotency O(log N) without filesorts.

SET @ddl = IF(
  (SELECT COUNT(*) FROM information_schema.STATISTICS
   WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'pay_orders'
     AND INDEX_NAME = 'idx_pay_orders_patient_created') = 0,
  'ALTER TABLE pay_orders ADD INDEX idx_pay_orders_patient_created (patient_id, created_at_ms, order_no)',
  'DO 0'
);
PREPARE billing_stmt FROM @ddl;
EXECUTE billing_stmt;
DEALLOCATE PREPARE billing_stmt;

SET @ddl = IF(
  (SELECT COUNT(*) FROM information_schema.STATISTICS
   WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'pay_orders'
     AND INDEX_NAME = 'idx_pay_orders_session_type') = 0,
  'ALTER TABLE pay_orders ADD INDEX idx_pay_orders_session_type (session_id, order_type, status)',
  'DO 0'
);
PREPARE billing_stmt FROM @ddl;
EXECUTE billing_stmt;
DEALLOCATE PREPARE billing_stmt;
