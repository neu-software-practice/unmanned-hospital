-- Restore pay_orders in place. The temporary CHECK rejects the migration when
-- examination rows (or rows that would lose exam data) are present.

SET @down_guard = 'prescription_id IS NOT NULL';
SET @down_guard = IF(
  (SELECT COUNT(*) FROM information_schema.COLUMNS
   WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'pay_orders' AND COLUMN_NAME = 'order_type') > 0,
  CONCAT(@down_guard, ' AND order_type = ''MEDICATION'''),
  @down_guard
);
SET @down_guard = IF(
  (SELECT COUNT(*) FROM information_schema.COLUMNS
   WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'pay_orders' AND COLUMN_NAME = 'exam_id') > 0,
  CONCAT(@down_guard, ' AND exam_id IS NULL'),
  @down_guard
);
SET @ddl = IF(
  (SELECT COUNT(*) FROM information_schema.TABLE_CONSTRAINTS
   WHERE CONSTRAINT_SCHEMA = DATABASE() AND TABLE_NAME = 'pay_orders'
     AND CONSTRAINT_NAME = 'chk_pay_orders_down_guard' AND CONSTRAINT_TYPE = 'CHECK') = 0,
  CONCAT('ALTER TABLE pay_orders ADD CONSTRAINT chk_pay_orders_down_guard CHECK (', @down_guard, ')'),
  'DO 0'
);
PREPARE billing_stmt FROM @ddl;
EXECUTE billing_stmt;
DEALLOCATE PREPARE billing_stmt;

SET @ddl = IF(
  (SELECT COUNT(*) FROM information_schema.COLUMNS
   WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'pay_orders'
     AND COLUMN_NAME = 'prescription_id' AND IS_NULLABLE = 'YES') > 0,
  'ALTER TABLE pay_orders MODIFY COLUMN prescription_id VARCHAR(64) NOT NULL',
  'DO 0'
);
PREPARE billing_stmt FROM @ddl;
EXECUTE billing_stmt;
DEALLOCATE PREPARE billing_stmt;

SET @ddl = 'ALTER TABLE pay_orders ENGINE=InnoDB';
SET @ddl = CONCAT(@ddl, IF(
  (SELECT COUNT(*) FROM information_schema.TABLE_CONSTRAINTS
   WHERE CONSTRAINT_SCHEMA = DATABASE() AND TABLE_NAME = 'pay_orders'
     AND CONSTRAINT_NAME = 'chk_pay_orders_down_guard' AND CONSTRAINT_TYPE = 'CHECK') > 0,
  ', DROP CHECK chk_pay_orders_down_guard', ''
));
SET @ddl = CONCAT(@ddl, IF(
  (SELECT COUNT(*) FROM information_schema.TABLE_CONSTRAINTS
   WHERE CONSTRAINT_SCHEMA = DATABASE() AND TABLE_NAME = 'pay_orders'
     AND CONSTRAINT_NAME = 'chk_pay_orders_exam_shape' AND CONSTRAINT_TYPE = 'CHECK') > 0,
  ', DROP CHECK chk_pay_orders_exam_shape', ''
));
SET @ddl = CONCAT(@ddl, IF(
  (SELECT COUNT(*) FROM information_schema.TABLE_CONSTRAINTS
   WHERE CONSTRAINT_SCHEMA = DATABASE() AND TABLE_NAME = 'pay_orders'
     AND CONSTRAINT_NAME = 'chk_pay_orders_order_type' AND CONSTRAINT_TYPE = 'CHECK') > 0,
  ', DROP CHECK chk_pay_orders_order_type', ''
));
SET @ddl = CONCAT(@ddl, IF(
  (SELECT COUNT(*) FROM information_schema.STATISTICS
   WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'pay_orders'
     AND INDEX_NAME = 'uniq_pay_orders_exam_id') > 0,
  ', DROP INDEX uniq_pay_orders_exam_id', ''
));
SET @ddl = CONCAT(@ddl, IF(
  (SELECT COUNT(*) FROM information_schema.COLUMNS
   WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'pay_orders' AND COLUMN_NAME = 'exam_name') > 0,
  ', DROP COLUMN exam_name', ''
));
SET @ddl = CONCAT(@ddl, IF(
  (SELECT COUNT(*) FROM information_schema.COLUMNS
   WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'pay_orders' AND COLUMN_NAME = 'exam_id') > 0,
  ', DROP COLUMN exam_id', ''
));
SET @ddl = CONCAT(@ddl, IF(
  (SELECT COUNT(*) FROM information_schema.COLUMNS
   WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'pay_orders' AND COLUMN_NAME = 'order_type') > 0,
  ', DROP COLUMN order_type', ''
));
PREPARE billing_stmt FROM @ddl;
EXECUTE billing_stmt;
DEALLOCATE PREPARE billing_stmt;
