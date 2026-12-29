-- Keep pay_orders in place. Each DDL is guarded so `make migrate` can be rerun.

SET @ddl = IF(
  (SELECT COUNT(*) FROM information_schema.COLUMNS
   WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'pay_orders' AND COLUMN_NAME = 'order_type') = 0,
  'ALTER TABLE pay_orders ADD COLUMN order_type VARCHAR(32) NOT NULL DEFAULT ''MEDICATION'' AFTER updated_at_ms',
  'DO 0'
);
PREPARE billing_stmt FROM @ddl;
EXECUTE billing_stmt;
DEALLOCATE PREPARE billing_stmt;

SET @ddl = IF(
  (SELECT COUNT(*) FROM information_schema.COLUMNS
   WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'pay_orders' AND COLUMN_NAME = 'exam_id') = 0,
  'ALTER TABLE pay_orders ADD COLUMN exam_id VARCHAR(64) NULL AFTER order_type',
  'DO 0'
);
PREPARE billing_stmt FROM @ddl;
EXECUTE billing_stmt;
DEALLOCATE PREPARE billing_stmt;

SET @ddl = IF(
  (SELECT COUNT(*) FROM information_schema.COLUMNS
   WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'pay_orders' AND COLUMN_NAME = 'exam_name') = 0,
  'ALTER TABLE pay_orders ADD COLUMN exam_name VARCHAR(255) NOT NULL DEFAULT '''' AFTER exam_id',
  'DO 0'
);
PREPARE billing_stmt FROM @ddl;
EXECUTE billing_stmt;
DEALLOCATE PREPARE billing_stmt;

SET @ddl = IF(
  (SELECT COUNT(*) FROM information_schema.COLUMNS
   WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'pay_orders'
     AND COLUMN_NAME = 'prescription_id' AND IS_NULLABLE = 'NO') > 0,
  'ALTER TABLE pay_orders MODIFY COLUMN prescription_id VARCHAR(64) NULL',
  'DO 0'
);
PREPARE billing_stmt FROM @ddl;
EXECUTE billing_stmt;
DEALLOCATE PREPARE billing_stmt;

SET @ddl = IF(
  (SELECT COUNT(*) FROM information_schema.STATISTICS
   WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'pay_orders'
     AND INDEX_NAME = 'uniq_pay_orders_exam_id' AND NON_UNIQUE = 0) = 0,
  'ALTER TABLE pay_orders ADD UNIQUE INDEX uniq_pay_orders_exam_id (exam_id)',
  'DO 0'
);
PREPARE billing_stmt FROM @ddl;
EXECUTE billing_stmt;
DEALLOCATE PREPARE billing_stmt;

SET @ddl = IF(
  (SELECT COUNT(*) FROM information_schema.TABLE_CONSTRAINTS
   WHERE CONSTRAINT_SCHEMA = DATABASE() AND TABLE_NAME = 'pay_orders'
     AND CONSTRAINT_NAME = 'chk_pay_orders_order_type' AND CONSTRAINT_TYPE = 'CHECK') = 0,
  'ALTER TABLE pay_orders ADD CONSTRAINT chk_pay_orders_order_type CHECK (order_type IN (''MEDICATION'', ''EXAMINATION'', ''INPATIENT'', ''REGISTRATION''))',
  'DO 0'
);
PREPARE billing_stmt FROM @ddl;
EXECUTE billing_stmt;
DEALLOCATE PREPARE billing_stmt;

SET @ddl = IF(
  (SELECT COUNT(*) FROM information_schema.TABLE_CONSTRAINTS
   WHERE CONSTRAINT_SCHEMA = DATABASE() AND TABLE_NAME = 'pay_orders'
     AND CONSTRAINT_NAME = 'chk_pay_orders_exam_shape' AND CONSTRAINT_TYPE = 'CHECK') = 0,
  'ALTER TABLE pay_orders ADD CONSTRAINT chk_pay_orders_exam_shape CHECK (order_type <> ''EXAMINATION'' OR (prescription_id IS NULL AND exam_id IS NOT NULL AND exam_name <> ''''))',
  'DO 0'
);
PREPARE billing_stmt FROM @ddl;
EXECUTE billing_stmt;
DEALLOCATE PREPARE billing_stmt;
